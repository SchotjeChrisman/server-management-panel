package sites

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/steps"
)

// Rule: "Suspend / unsuspend" turns the mark of each ticked domain around and writes its site
// again, suspended or not, and the web server loads it. Files, pool and settings stay.
func TestSuspendTurnsTheMarkAround(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org", "two.example.org")
	alice := fixture.account("alice")

	if err := fixture.service.Suspend(ctx, alice, []string{"one.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("site one.example.org of alice on "+sharedAddress+" suspended", "reload-web")
	fixture.wantRows("one.example.org of alice suspended; two.example.org of alice")

	// Ticked twice is ticked once, and each domain goes its own way.
	fixture.forgetAsked()
	if err := fixture.service.Suspend(ctx, alice, []string{"two.example.org", "one.example.org", "two.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"site one.example.org of alice on "+sharedAddress, "reload-web",
		"site two.example.org of alice on "+sharedAddress+" suspended", "reload-web",
	)
	fixture.wantRows("one.example.org of alice; two.example.org of alice suspended")
}

// Rule: when the server does not take the change of a finished domain, the row is undone and
// the page says that nothing was changed; the web server's words about its test stay out of it.
func TestAFailedSuspensionIsUndone(t *testing.T) {
	tests := []struct {
		failing string
		failure error
		says    string
	}{
		{writeSite, refusal, "The server refused: the root service says no. Nothing was changed."},
		{reloadWebServer, refusal, "The web server did not accept the change. Nothing was changed."},
		{writeSite, notAnswered, "The server gave no answer. Nothing was changed."},
		{reloadWebServer, notAnswered, "The server gave no answer. Nothing was changed."},
	}
	for _, test := range tests {
		fixture := newFixture(t)
		fixture.add("alice", "one.example.org", "two.example.org")
		fixture.rootService.failures[test.failing] = test.failure
		fixture.rootService.output = []string{outputOfTest}

		err := fixture.service.Suspend(ctx, fixture.account("alice"), []string{"one.example.org", "two.example.org"}, nil)
		wantFailed(t, err, test.says)
		if err == nil || !strings.Contains(err.Error(), outputOfTest) {
			t.Errorf("the error for the log is %q, want the root service's output in it", err)
		}
		fixture.wantRows("one.example.org of alice; two.example.org of alice")
		if asked := fixture.asked(); strings.Contains(asked, "two.example.org") {
			t.Errorf("the job went on after the step that failed: %s", asked)
		}
	}
}

// Rule: a domain of another account is refused as not allowed, whoever has it or nobody, and
// one such name refuses the whole request before anything is changed.
func TestADomainOfAnotherAccountIsNotAllowed(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	fixture.add("alan", "alan.example.org")
	changes := map[string]func(context.Context, accounts.Account, []string, steps.Watcher) error{
		"suspend": fixture.service.Suspend,
		"delete":  fixture.service.Delete,
	}
	for name, change := range changes {
		for _, ticked := range [][]string{
			{"alan.example.org"},
			{"alice.example.org", "alan.example.org"},
			{"alice.example.org", "nobody.example.org"},
			{"alice.example.org", "Alice.example.org"},
			{"alice.example.org", ""},
		} {
			if err := change(ctx, fixture.account("alice"), ticked, nil); !errors.Is(err, accounts.ErrNotAllowed) {
				t.Errorf("%s %q as alice: %v, want not allowed", name, ticked, err)
			}
		}
		// A reseller does not reach its user's domains from its own account either.
		if err := change(ctx, fixture.account("hostco"), []string{"alice.example.org"}, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("%s the domain of its user as hostco: %v, want not allowed", name, err)
		}
	}
	fixture.wantRows("alan.example.org of alan; alice.example.org of alice")
	fixture.wantAsked()
}

// Rule: a delete takes away the web server configuration and the pool, reloads both services,
// removes the folder and then the row. The domain is marked not finished from the start, so a
// delete that stops halfway leaves a domain that says so, and asking again finishes it.
func TestDelete(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org", "two.example.org")
	alice := fixture.account("alice")

	if err := fixture.service.Delete(ctx, alice, []string{"one.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-site one.example.org of alice", "reload-php", "reload-web",
		"remove-zones one.example.org", "reload-names", "remove-folders one.example.org of alice",
		"remove-certificates one.example.org of alice with request true")
	fixture.wantRows("two.example.org of alice")

	for _, failing := range []string{removeSite, reloadPHP, reloadWebServer, removeZones, reloadNameServer, removeFolders, removeCertificates} {
		fixture.rootService.failures = map[string]error{failing: notAnswered}
		wantFailed(t, fixture.service.Delete(ctx, alice, []string{"two.example.org"}, nil), "The server gave no answer.")
		fixture.wantRows("two.example.org of alice not finished")
	}
	fixture.rootService.failures = map[string]error{}
	if err := fixture.service.Delete(ctx, alice, []string{"two.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows("")
}

// Rule: the server runs one job at a time. A change that waited the whole wait for the running
// job gives up as busy without writing or asking anything, and the job that runs ends as if it
// were alone, also when its browser has gone.
func TestOneJobAtATime(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	fixture.service.lockWait = shortWait
	entered, release := fixture.holdFirstOperation()

	browser, leave := context.WithCancel(ctx)
	first := make(chan error, 1)
	go func() { first <- fixture.service.Add(browser, fixture.account("alan"), "alan.example.org", nil) }()
	<-entered
	leave()

	alice := fixture.account("alice")
	waiting := map[string]func() error{
		"add":             func() error { return fixture.service.Add(ctx, alice, "second.example.org", nil) },
		"suspend":         func() error { return fixture.service.Suspend(ctx, alice, []string{"alice.example.org"}, nil) },
		"delete":          func() error { return fixture.service.Delete(ctx, alice, []string{"alice.example.org"}, nil) },
		"remove sites of": func() error { return fixture.service.RemoveSitesOf(ctx, "alice") },
		"write sites of":  func() error { return fixture.service.WriteSitesOf(ctx, "alice") },
		"bring in step":   func() error { return fixture.service.BringInStep(ctx, nil) },
		"save PHP":        func() error { return fixture.service.SavePHP(ctx, alice, "alice.example.org", validPHPForm(), nil) },
		"reset PHP":       func() error { return fixture.service.ResetPHP(ctx, alice, "alice.example.org", nil) },
		"log rotation":    func() error { return fixture.service.WriteLogRotation(ctx) },
		"run alone":       func() error { return fixture.service.RunAlone(ctx, func(context.Context) error { return nil }) },
	}
	for name, change := range waiting {
		started := time.Now()
		if err := change(); !errors.Is(err, ErrBusy) {
			t.Errorf("%s beside a running job: %v, want busy", name, err)
		}
		if waited := time.Since(started); waited < shortWait {
			t.Errorf("%s gave up after %s, before the wait of %s was over", name, waited, shortWait)
		}
	}
	fixture.wantRows("alan.example.org of alan not finished; alice.example.org of alice")
	fixture.wantAsked("folders alan.example.org of alan")

	close(release)
	if err := <-first; err != nil {
		t.Errorf("the job that ran ended with %v", err)
	}
	fixture.wantRows("alan.example.org of alan; alice.example.org of alice")
	if asked := strings.Count(fixture.asked(), ",") + 1; asked != 7 {
		t.Errorf("the job that ran asked %d steps, want all 7: %s", asked, fixture.asked())
	}

	// The server is free again.
	if err := fixture.service.Suspend(ctx, alice, []string{"alice.example.org"}, nil); err != nil {
		t.Errorf("a change after the job ended: %v", err)
	}
}

// Rule: before an account is deleted its sites go off the server: the configuration of each,
// both services reloaded once, then the rows. The folders go with the home folder. A failure
// keeps the rows, so the account stays.
func TestRemoveSitesOf(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org", "two.example.org")
	fixture.add("alan", "alan.example.org")

	if err := fixture.service.RemoveSitesOf(ctx, "bobby"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked()

	fixture.rootService.failures[reloadWebServer] = refusal
	wantFailed(t, fixture.service.RemoveSitesOf(ctx, "alice"), "The web server did not accept the change.")
	fixture.wantRows("alan.example.org of alan; one.example.org of alice; two.example.org of alice")

	fixture.rootService.failures = map[string]error{}
	fixture.forgetAsked()
	if err := fixture.service.RemoveSitesOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-site one.example.org of alice", "remove-site two.example.org of alice", "reload-php", "reload-web",
		"remove-zones one.example.org", "remove-zones two.example.org", "reload-names",
		"remove-certificates one.example.org of alice with request true", "remove-certificates two.example.org of alice with request true")
	fixture.wantRows("alan.example.org of alan")
}

// Rule: after an account was suspended or unsuspended or its limits changed, its finished sites
// are written again, and those of the users it created, which are kept out with it; the web
// server loads them once. A domain's own suspension stays.
func TestWriteSitesOf(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("hostco", "hostco.example.org")
	fixture.add("alice", "one.example.org")
	fixture.add("alan", "alan.example.org")
	fixture.add("webhaus", "webhaus.example.org", "two.example.org")
	fixture.exec("UPDATE domains SET not_finished = 1, username = 'alice' WHERE name = 'two.example.org'")

	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")
	if err := fixture.service.WriteSitesOf(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"site hostco.example.org of hostco on "+serverAddress+" suspended cgi",
		"site alan.example.org of alan on "+sharedAddress+" suspended cgi",
		"site one.example.org of alice on "+sharedAddress+" suspended",
		"reload-web",
	)

	fixture.exec("UPDATE accounts SET suspended = 0 WHERE username = 'hostco'")
	fixture.exec("UPDATE domains SET suspended = 1 WHERE name = 'one.example.org'")
	fixture.forgetAsked()
	if err := fixture.service.WriteSitesOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("site one.example.org of alice on "+sharedAddress+" suspended", "reload-web")

	fixture.forgetAsked()
	if err := fixture.service.WriteSitesOf(ctx, "bobby"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked()

	fixture.rootService.failures[writeSite] = notAnswered
	wantFailed(t, fixture.service.WriteSitesOf(ctx, "alan"), "The server gave no answer.")
}

// Rule: when the panel starts, the root service gets the default sites of every address, the
// pool and the site of every finished domain and the log rotation again, and both services
// reload once. A pool is sent with the domain's extra php.ini lines.
func TestBringInStep(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "one.example.org", "two.example.org")
	fixture.add("alan", "alan.example.org")
	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'two.example.org'")
	fixture.exec("UPDATE domains SET suspended = 1, memory_mb = 512, show_errors = 1 WHERE name = 'one.example.org'")
	fixture.exec("INSERT INTO php_extra (domain, name, value) VALUES ('one.example.org', 'short_open_tag', 'On'), ('one.example.org', 'max_input_vars', '3000')")
	fixture.saveServerCard(panelHostname, "7")

	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"default-sites "+serverAddress+" "+sharedAddress,
		"pool alan.example.org of alan 256/64/60 opcache=true errors=false",
		"site alan.example.org of alan on "+sharedAddress+" cgi",
		"pool one.example.org of alice 512/64/60 opcache=true errors=true extra=short_open_tag:On+max_input_vars:3000",
		"site one.example.org of alice on "+sharedAddress+" suspended",
		"log-rotation 7",
		"reload-php",
		"reload-web",
	)

	fixture.rootService.failures[reloadWebServer] = refusal
	wantFailed(t, fixture.service.BringInStep(ctx, nil), "The web server did not accept the change.")
}

// Rule: the log rotation is written with the number of backups Administrator settings keeps,
// by itself when that setting was saved: nothing else is written and nothing is reloaded.
func TestWriteLogRotation(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	fixture.forgetAsked()

	if err := fixture.service.WriteLogRotation(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.saveServerCard(panelHostname, "12")
	if err := fixture.service.WriteLogRotation(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("log-rotation 3", "log-rotation 12")

	fixture.rootService.failures[logRotation] = notAnswered
	wantFailed(t, fixture.service.WriteLogRotation(ctx), "The server gave no answer.")
}

// Rule: the panel takes no hostname a site answers on, with or without www, and the IP manager
// learns whether the server has a domain at all.
func TestWhatTheOtherPackagesAsk(t *testing.T) {
	fixture := newFixture(t)
	if has, err := AnyExists(ctx, fixture.database); err != nil || has {
		t.Errorf("a server without domains has one: %t, %v", has, err)
	}
	fixture.add("alice", "alice.example.org")
	fixture.add("alan", "alan.example.org", "alan.example.com")
	if has, err := AnyExists(ctx, fixture.database); err != nil || !has {
		t.Errorf("a server with domains has none: %t, %v", has, err)
	}
	for name, want := range map[string]bool{
		"alice.example.org": true, "www.alice.example.org": true,
		"blog.alice.example.org": false, "example.org": false, "": false,
	} {
		if answers, err := fixture.service.Answers(ctx, name); err != nil || answers != want {
			t.Errorf("a site answers on %q: %t (%v), want %t", name, answers, err, want)
		}
	}
	counts, err := fixture.service.Counts(ctx)
	if err != nil || len(counts) != 2 || counts["alice"] != 1 || counts["alan"] != 2 {
		t.Errorf("the counts are %v (%v), want 1 of alice and 2 of alan", counts, err)
	}
	own, err := fixture.service.Of(ctx, "alan")
	if err != nil || len(own) != 2 || own[0].Name != "alan.example.com" || own[1].Name != "alan.example.org" {
		t.Errorf("the domains of alan are %v (%v), want its two by name", own, err)
	}
}

// Rule: a domain belongs to an account that exists, once.
func TestTheTableRefusesWhatCannotBe(t *testing.T) {
	fixture := newFixture(t)
	fixture.add("alice", "alice.example.org")
	insert := `INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES (?, ?, 0, 0, 256, 64, 60, 1, 0)`
	if _, err := fixture.database.Exec(insert, "nobody.example.org", "nobody"); err == nil {
		t.Error("a domain of an account that does not exist was stored")
	}
	if _, err := fixture.database.Exec(insert, "alice.example.org", "alan"); err == nil {
		t.Error("a domain was stored a second time")
	}
	if _, err := fixture.database.Exec("DELETE FROM accounts WHERE username = 'alice'"); err == nil {
		t.Error("an account was removed while it had a domain")
	}
}
