package sites

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/steps"
)

// rowsFixture is the fixture for the rows that hang on a domain, with limits that leave room
// for them and finished domains:
//
//	hostco    3 subdomains, 3 domain pointers, CGI       hostco.example.org
//	alice     2 subdomains, 2 domain pointers, no CGI    one.example.org, two.example.org
//	alan      no limit, CGI                              alan.example.org
func rowsFixture(t *testing.T) *fixture {
	t.Helper()
	fixture := newFixture(t)
	unlimited := accounts.Limit{Unlimited: true}
	three, two := accounts.Limit{Value: 3}, accounts.Limit{Value: 2}
	fixture.setLimits("hostco", accounts.Limits{Domains: unlimited, Subdomains: three, DomainPointers: three, CGI: true})
	fixture.setLimits("alice", accounts.Limits{Domains: unlimited, Subdomains: two, DomainPointers: two})
	fixture.setLimits("alan", accounts.Limits{Domains: unlimited, Subdomains: unlimited, DomainPointers: unlimited, CGI: true})
	fixture.add("hostco", "hostco.example.org")
	fixture.add("alice", "one.example.org", "two.example.org")
	fixture.add("alan", "alan.example.org")
	return fixture
}

func (fixture *fixture) setLimits(username string, limits accounts.Limits) {
	fixture.t.Helper()
	limitsText, err := json.Marshal(limits)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec("UPDATE accounts SET limits = ? WHERE username = ?", string(limitsText), username)
}

// hangingOn is what hangs on a domain as its site would be written, in the words of rowsOfSite.
func (fixture *fixture) hangingOn(domain string) string {
	fixture.t.Helper()
	named, err := domainsWhere(ctx, fixture.database, "name = ?", domain)
	if err != nil || len(named) != 1 {
		fixture.t.Fatalf("there is no domain %s: %v", domain, err)
	}
	fields, err := fixture.service.siteFields(ctx, named[0])
	if err != nil {
		fixture.t.Fatal(err)
	}
	return strings.Join(rowsOfSite(fields), " ")
}

func (fixture *fixture) wantHangingOn(domain, want string) {
	fixture.t.Helper()
	if got := fixture.hangingOn(domain); got != want {
		fixture.t.Errorf("on %s hangs %q, want %q", domain, got, want)
	}
}

// siteOfOne is how the stand-in root service notes a write of alice's site one.example.org.
const siteOfOne = "site one.example.org of alice on " + sharedAddress

// rowChange is one change of what hangs on alice's domain one.example.org, and the word the
// site is then written with.
type rowChange struct {
	name   string
	change func(fixture *fixture, watcher steps.Watcher) error
	site   string
	// changesZones says whether the change sends the domain's zones and reloads the name
	// server before the site is written.
	changesZones bool
}

// zonesOfOne is what the stand-in root service is asked before the site of one.example.org by
// a change of its zones.
var zonesOfOne = []string{"zones one.example.org", "reload-names"}

// zonesAsked is what a change asks of the name server before the site.
func (change rowChange) zonesAsked() []string {
	if change.changesZones {
		return zonesOfOne
	}
	return nil
}

const domainOne = "one.example.org"

// rowChanges adds a row of each kind but a subdomain, whose folder is a step of its own.
var rowChanges = []rowChange{
	{"pointer", func(fixture *fixture, watcher steps.Watcher) error {
		return fixture.service.AddPointer(ctx, fixture.account("alice"), domainOne, Pointer{Name: "one.example.net", Alias: true}, watcher)
	}, "pointers=one.example.net(alias)", true},
	{"redirect", func(fixture *fixture, watcher steps.Watcher) error {
		redirect := Redirect{Path: "/old", Destination: "https://example.net/", Code: 301}
		return fixture.service.AddRedirect(ctx, fixture.account("alice"), domainOne, redirect, watcher)
	}, "redirects=/old>https://example.net/(301)", false},
	{"mime type", func(fixture *fixture, watcher steps.Watcher) error {
		return fixture.service.AddMimeType(ctx, fixture.account("alice"), domainOne, "text/x-one", "abc xyz", watcher)
	}, "mime=text/x-one:abc,xyz", false},
	{"handler", func(fixture *fixture, watcher steps.Watcher) error {
		return fixture.service.AddHandler(ctx, fixture.account("alice"), domainOne, "server-parsed", "shtml", watcher)
	}, "handlers=server-parsed:shtml", false},
}

var createShop = rowChange{name: "subdomain", change: func(fixture *fixture, watcher steps.Watcher) error {
	return errorOf(fixture.service.CreateSubdomain(ctx, fixture.account("alice"), domainOne, "shop", watcher))
}}

// Rule: every change of a finished domain goes the same way: the row is written, the domain's
// whole description is sent to the root service, the web server is reloaded.
func TestAChangeWritesTheRowAndTheSite(t *testing.T) {
	for _, test := range rowChanges {
		fixture := rowsFixture(t)
		if err := test.change(fixture, nil); err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		fixture.wantAsked(slices.Concat(test.zonesAsked(), []string{siteOfOne + " " + test.site, "reload-web"})...)
		fixture.wantHangingOn("one.example.org", test.site)
		fixture.wantHangingOn("two.example.org", "")
	}
}

// Rule: when the root service refuses a field, the row change is undone and the page gets the
// root service's reason; when the reload's test fails it gets one fixed sentence, and the
// test's output, which can name files of another account, goes to the log alone; when no
// answer comes the row change is undone too. A change of the zones that the name server loaded
// before the web half failed puts the zone rows back and sends the zones once more.
func TestAChangeTheServerDoesNotTakeIsUndone(t *testing.T) {
	failures := []struct {
		failing string
		failure error
		says    string
	}{
		{writeSite, refusal, "The server refused: the root service says no. Nothing was changed."},
		{reloadWebServer, refusal, "The web server did not accept the change. Nothing was changed."},
		{writeSite, notAnswered, "The server gave no answer. Nothing was changed."},
		{reloadWebServer, notAnswered, "The server gave no answer. Nothing was changed."},
	}
	for _, test := range rowChanges {
		for _, failure := range failures {
			fixture := rowsFixture(t)
			fixture.rootService.failures[failure.failing] = failure.failure
			fixture.rootService.output = []string{outputOfTest}

			err := test.change(fixture, nil)
			wantFailed(t, err, failure.says)
			if err == nil || !strings.Contains(err.Error(), outputOfTest) {
				t.Errorf("%s: the error for the log is %q, want the root service's output in it", test.name, err)
			}
			fixture.wantHangingOn("one.example.org", "")
			if test.changesZones {
				wantZonesPutBackAndSentAgain(t, fixture)
			}
		}
	}
}

// wantZonesPutBackAndSentAgain wants the zone rows of one.example.org put back and its zones
// sent and loaded once more, after the web half of a change failed.
func wantZonesPutBackAndSentAgain(t *testing.T, fixture *fixture) {
	t.Helper()
	if told := fixture.zones.events(); !strings.HasSuffix(told, "put back one.example.org") {
		t.Errorf("the zones were told %q, want their rows put back", told)
	}
	if asked := fixture.asked(); !strings.HasSuffix(asked, strings.Join(zonesOfOne, ", ")) {
		t.Errorf("the root service was asked %q, want the zones sent again last", asked)
	}
}

// Rule: when the zone half of a change fails, the rows go back, the zone rows too, and the web
// server is not asked. The reload's test has the name server's fixed sentence.
func TestAChangeWhoseZonesTheServerDoesNotTakeIsUndone(t *testing.T) {
	failures := []struct {
		failing string
		failure error
		says    string
	}{
		{writeZones, refusal, "The server refused: the root service says no. Nothing was changed."},
		{reloadNameServer, refusal, "The name server did not accept the change. Nothing was changed."},
		{reloadNameServer, notAnswered, "The server gave no answer. Nothing was changed."},
	}
	for _, change := range []rowChange{rowChanges[0], createShop} {
		for _, failure := range failures {
			fixture := rowsFixture(t)
			fixture.rootService.failures[failure.failing] = failure.failure

			wantFailed(t, change.change(fixture, nil), failure.says)
			fixture.wantHangingOn("one.example.org", "")
			if asked := fixture.asked(); strings.Contains(asked, "site ") || strings.Count(asked, "zones one.example.org") != 1 {
				t.Errorf("%s with %s failing asked %q, want neither the web server nor the zones again", change.name, failure.failing, asked)
			}
			if told := fixture.zones.events(); !strings.HasSuffix(told, "put back one.example.org") {
				t.Errorf("%s: the zones were told %q, want their rows put back", change.name, told)
			}
		}
	}
}

// Rule: when the rows of a change cannot be written, the zone rows go back too and the root
// service is asked nothing.
func TestAChangeWhoseRowsCannotBeWrittenPutsTheZonesBack(t *testing.T) {
	fixture := rowsFixture(t)
	// The subdomain's row is there by the time the change writes it.
	fixture.zones.whileChanging = func() { fixture.exec("INSERT INTO subdomains (domain, label) VALUES (?, 'shop')", domainOne) }

	if err := createShop.change(fixture, nil); err == nil {
		t.Fatal("a change whose rows were not written went through")
	}
	if told := fixture.zones.events(); !strings.HasSuffix(told, "put back one.example.org") {
		t.Errorf("the zones were told %q, want their rows put back", told)
	}
	fixture.wantAsked()
}

// Rule: a change the zones refuse writes nothing and asks the root service nothing.
func TestAChangeTheZonesRefuseChangesNothing(t *testing.T) {
	for _, change := range []rowChange{rowChanges[0], createShop} {
		fixture := rowsFixture(t)
		fixture.zones.refusal = &accounts.FieldError{Field: FieldPointer, Message: "The zone says no."}

		wantRefusedAt(t, change.change(fixture, nil), FieldPointer, "The zone says no.")
		fixture.wantHangingOn("one.example.org", "")
		fixture.wantAsked()
	}
}

// Rule: a delete that the server does not take puts the rows back as they were.
func TestADeleteTheServerDoesNotTakeIsUndone(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	for _, pointer := range []Pointer{{Name: "one.example.net", Alias: true}, {Name: "two.example.net"}} {
		if err := fixture.service.AddPointer(ctx, alice, "one.example.org", pointer, nil); err != nil {
			t.Fatal(err)
		}
	}
	fixture.rootService.failures[reloadWebServer] = refusal

	err := fixture.service.DeletePointers(ctx, alice, "one.example.org", []string{"one.example.net", "two.example.net"}, nil)
	wantFailed(t, err, "The web server did not accept the change. Nothing was changed.")
	fixture.wantHangingOn("one.example.org", "pointers=one.example.net(alias)+two.example.net")
}

// Rule: Stop works between steps: a change that is stopped before the web server loaded it is
// undone like one that failed. The zones it had loaded are sent again, unwatched.
func TestAChangeStoppedBetweenStepsIsUndone(t *testing.T) {
	fixture := rowsFixture(t)
	watcher := &follower{stopBefore: "one.example.org 3"}

	err := rowChanges[0].change(fixture, watcher)
	wantFailed(t, err, stoppedSays+" Nothing was changed.")
	fixture.wantHangingOn("one.example.org", "")
	wantZonesPutBackAndSentAgain(t, fixture)
	watcher.want(t,
		"begin one.example.org: Write DNS zones of one.example.org, Reload name server, "+
			"Write web server configuration of one.example.org, Reload web server",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "step 2 ended, failed false: ",
		"end one.example.org, failed true",
	)
}

// Rule: a change stopped after its zones were written and before the name server's reload ends
// like one that failed: the rows go back, and the zones are sent and loaded again from them, so
// the files do not keep the change the page says was not made.
func TestAChangeStoppedBeforeTheNameServersReloadSendsTheZonesAgain(t *testing.T) {
	fixture := rowsFixture(t)
	watcher := &follower{stopBefore: "one.example.org 1"}

	err := rowChanges[0].change(fixture, watcher)
	wantFailed(t, err, stoppedSays+" Nothing was changed.")
	fixture.wantHangingOn("one.example.org", "")
	wantZonesPutBackAndSentAgain(t, fixture)
	fixture.wantAsked("zones one.example.org", "zones one.example.org", "reload-names")
}

// Rule: {domain} must be a domain of the session's account: a change of another account's
// domain, or of one nobody has, is not allowed and changes nothing. A domain that is not
// finished can only be deleted.
func TestAChangeOfAnotherAccountsDomainIsNotAllowed(t *testing.T) {
	fixture := rowsFixture(t)
	alan := fixture.account("alan")
	changes := map[string]func(domain string) error{
		"subdomain": func(domain string) error {
			return errorOf(fixture.service.CreateSubdomain(ctx, alan, domain, "shop", nil))
		},
		"pointer": func(domain string) error {
			return fixture.service.AddPointer(ctx, alan, domain, Pointer{Name: "alan.example.net"}, nil)
		},
		"redirect": func(domain string) error {
			return fixture.service.AddRedirect(ctx, alan, domain, Redirect{Path: "/old", Destination: "https://example.net/", Code: 302}, nil)
		},
		"mime type": func(domain string) error {
			return fixture.service.AddMimeType(ctx, alan, domain, "text/x-one", "abc", nil)
		},
		"handler": func(domain string) error {
			return fixture.service.AddHandler(ctx, alan, domain, "server-parsed", "shtml", nil)
		},
		"delete subdomains": func(domain string) error {
			return errorOf(fixture.service.DeleteSubdomains(ctx, alan, domain, []string{"shop"}, true, nil))
		},
		"delete pointers": func(domain string) error {
			return fixture.service.DeletePointers(ctx, alan, domain, []string{"x.example.net"}, nil)
		},
		"delete redirects": func(domain string) error {
			return fixture.service.DeleteRedirects(ctx, alan, domain, []string{"/old"}, nil)
		},
		"delete mime types": func(domain string) error {
			return fixture.service.DeleteMimeTypes(ctx, alan, domain, []string{"text/x-one"}, nil)
		},
		"delete handlers": func(domain string) error {
			return fixture.service.DeleteHandlers(ctx, alan, domain, []string{"server-parsed"}, nil)
		},
	}
	for name, change := range changes {
		for _, domain := range []string{"one.example.org", "nobody.example.org"} {
			if err := change(domain); !errors.Is(err, accounts.ErrNotAllowed) {
				t.Errorf("%s on %s as alan: %v, want not allowed", name, domain, err)
			}
		}
	}
	fixture.wantAsked()
	fixture.wantHangingOn("one.example.org", "")

	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'alan.example.org'")
	for name, change := range changes {
		var refused *accounts.FieldError
		if err := change("alan.example.org"); !errors.As(err, &refused) || refused.Message != "alan.example.org is not finished: it can only be deleted." {
			t.Errorf("%s on a domain that is not finished: %v, want a refusal", name, err)
		}
	}
	fixture.wantAsked()
}

// Rule: a delete route takes the ticked rows by their own name; each must exist where the
// request says, and one that does not refuses the whole request and changes nothing.
func TestARowThatIsNotThereRefusesTheWholeDelete(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	service := fixture.service
	for name, add := range map[string]func(domain string) error{
		"subdomain": func(domain string) error { return errorOf(service.CreateSubdomain(ctx, alice, domain, "shop", nil)) },
		"pointer": func(domain string) error {
			return service.AddPointer(ctx, alice, domain, Pointer{Name: strings.Replace(domain, ".org", ".net", 1)}, nil)
		},
		"redirect": func(domain string) error {
			return service.AddRedirect(ctx, alice, domain, Redirect{Path: "/old", Destination: "https://example.net/", Code: 302}, nil)
		},
		"mime type": func(domain string) error {
			return service.AddMimeType(ctx, alice, domain, "text/x-"+domain[:3], "abc", nil)
		},
		"handler": func(domain string) error {
			return service.AddHandler(ctx, alice, domain, "server-parsed", "shtml", nil)
		},
	} {
		for _, domain := range []string{"one.example.org", "two.example.org"} {
			if err := add(domain); err != nil {
				t.Fatalf("add a %s to %s: %v", name, domain, err)
			}
		}
	}
	const (
		onOne = "subdomains=shop pointers=one.example.net redirects=/old>https://example.net/(302) mime=text/x-one:abc handlers=server-parsed:shtml"
		onTwo = "subdomains=shop pointers=two.example.net redirects=/old>https://example.net/(302) mime=text/x-two:abc handlers=server-parsed:shtml"
	)
	fixture.wantHangingOn("one.example.org", onOne)
	fixture.wantHangingOn("two.example.org", onTwo)
	fixture.forgetAsked()

	// Each list names a row of one.example.org and one that is a row of two.example.org or of nothing.
	deletes := map[string]func(names ...string) error{
		"subdomains": func(names ...string) error {
			return errorOf(service.DeleteSubdomains(ctx, alice, "one.example.org", names, true, nil))
		},
		"pointers":   func(names ...string) error { return service.DeletePointers(ctx, alice, "one.example.org", names, nil) },
		"redirects":  func(names ...string) error { return service.DeleteRedirects(ctx, alice, "one.example.org", names, nil) },
		"mime types": func(names ...string) error { return service.DeleteMimeTypes(ctx, alice, "one.example.org", names, nil) },
		"handlers":   func(names ...string) error { return service.DeleteHandlers(ctx, alice, "one.example.org", names, nil) },
	}
	foreign := map[string][]string{
		"subdomains": {"shop", "blog"},
		"pointers":   {"one.example.net", "two.example.net"},
		"redirects":  {"/old", "/new"},
		"mime types": {"text/x-one", "text/x-two"},
		"handlers":   {"server-parsed", "cgi-script"},
	}
	for name, remove := range deletes {
		if err := remove(foreign[name]...); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("delete %s with a row that is not there: %v, want not allowed", name, err)
		}
	}
	fixture.wantAsked()
	fixture.wantHangingOn("one.example.org", onOne)
	fixture.wantHangingOn("two.example.org", onTwo)

	// Ticked twice is ticked once, and only the rows of the domain named go.
	for name, remove := range deletes {
		if err := remove(foreign[name][0], foreign[name][0]); err != nil {
			t.Errorf("delete %s: %v", name, err)
		}
	}
	fixture.wantHangingOn("one.example.org", "")
	fixture.wantHangingOn("two.example.org", onTwo)
}

// Rule: all of this runs under the one lock: a change that waited the whole wait for the
// running job gives up as busy and writes no row.
func TestAChangeBesideARunningJobIsBusy(t *testing.T) {
	fixture := rowsFixture(t)
	fixture.service.lockWait = shortWait
	entered, release := fixture.holdFirstOperation()
	first := make(chan error, 1)
	go func() {
		first <- fixture.service.Suspend(ctx, fixture.account("alan"), []string{"alan.example.org"}, nil)
	}()
	<-entered

	for _, test := range append([]rowChange{createShop}, rowChanges...) {
		started := time.Now()
		if err := test.change(fixture, nil); !errors.Is(err, ErrBusy) {
			t.Errorf("%s beside a running job: %v, want busy", test.name, err)
		}
		if waited := time.Since(started); waited < shortWait {
			t.Errorf("%s gave up after %s, before the wait of %s was over", test.name, waited, shortWait)
		}
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	fixture.wantHangingOn("one.example.org", "")
}

// Rule: everything that hangs on a domain goes with the domain's row, when the domain is
// deleted and when its account's sites are removed.
func TestRowsGoWithTheirDomain(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	for _, domain := range []string{"one.example.org", "two.example.org"} {
		if err := errorOf(fixture.service.CreateSubdomain(ctx, alice, domain, "shop", nil)); err != nil {
			t.Fatal(err)
		}
		if err := fixture.service.AddMimeType(ctx, alice, domain, "text/x-one", "abc", nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.Delete(ctx, alice, []string{"one.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.RemoveSitesOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"subdomains", "mime_types"} {
		var rows int
		if err := fixture.database.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows != 0 {
			t.Errorf("%d rows of %s outlived their domains", rows, table)
		}
	}
}
