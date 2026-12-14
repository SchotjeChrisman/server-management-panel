package mail

import (
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// runAll runs steps as a job would, one after the other, and returns the first error.
func runAll(list []steps.Step) error {
	for _, step := range list {
		if _, err := step.Run(ctx); err != nil {
			return err
		}
	}
	return nil
}

// Rule: when an account is kept out, or let in again, each of it and the users kept out with it
// has its own mailbox locked or opened and then every finished domain of it written again,
// suspended while it is kept out; the domain's own mark still suspends it.
func TestFollowAccountLocksThenWritesTheDomains(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")

	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"lock hostco locked=true",
		"lock alan locked=true", "write alan "+alanDomain+" []",
		"lock alice locked=true", "write alice "+aliceDomain+" []",
	)
	for _, written := range fixture.rootService.written {
		if !written.Suspended {
			t.Errorf("the mail of %s of a kept-out account was written unsuspended", written.Domain)
		}
	}

	fixture.exec("UPDATE accounts SET suspended = 0 WHERE username = 'hostco'")
	fixture.exec("UPDATE domains SET suspended = 1 WHERE name = ?", alanDomain)
	fixture.forgetAsked()
	fixture.rootService.written = nil
	if err := fixture.service.FollowAccount(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("lock alice locked=false", "write alice "+aliceDomain+" []")
	if fixture.rootService.lastWritten(t).Suspended {
		t.Error("the mail of a domain of an account let in again was written suspended")
	}
	if err := fixture.service.FollowAccount(ctx, "alan"); err != nil {
		t.Fatal(err)
	}
	if !fixture.rootService.lastWritten(t).Suspended {
		t.Error("the mail of a domain with its own suspended mark was written unsuspended")
	}
}

// Rule: the own mailbox of an account that is not finished is not locked or opened, by the follow
// of its creator or by the start-up run: it has no mailbox yet.
func TestAccountsNotFinishedAreNotAskedToLockTheirMailbox(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("UPDATE accounts SET not_finished = 1 WHERE username = 'alice'")

	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"lock hostco locked=false",
		"lock alan locked=false", "write alan "+alanDomain+" []",
		"write alice "+aliceDomain+" []",
	)

	fixture.forgetAsked()
	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	for _, asked := range fixture.rootService.asked {
		if strings.HasPrefix(asked, "lock alice ") {
			t.Errorf("the start-up run asked %q for an account that is not finished", asked)
		}
	}
}

// Rule: every step that follows an event elsewhere takes the answer that the mail server is not
// installed as done, so that a server without it suspends and deletes domains and accounts as
// before; any other refusal stays one.
func TestStepsOfEventsTakeNotInstalledAsDone(t *testing.T) {
	fixture := newFixture(t)
	domain := fixture.domain(aliceDomain)
	for _, test := range []struct {
		operation string
		list      []steps.Step
	}{
		{writeDomain, fixture.service.DomainChanged(domain)},
		{removeDomain, fixture.service.DomainRemoving(domain)},
	} {
		fixture.rootService.failures = map[string]error{test.operation: refusedWith(rootapi.CodeUnreachable)}
		if err := runAll(test.list); err != nil {
			t.Errorf("%s answered not installed and the step failed with %v, want it done", test.operation, err)
		}
		fixture.rootService.failures = map[string]error{test.operation: refusedWith(rootapi.CodeExists)}
		if err := runAll(test.list); refusalCode(err) != rootapi.CodeExists {
			t.Errorf("%s answered exists and the step gave %v, want that refusal", test.operation, err)
		}
	}
	fixture.wantAsked(
		"write alice "+aliceDomain+" []", "write alice "+aliceDomain+" []",
		"remove-domain alice "+aliceDomain, "remove-domain alice "+aliceDomain,
	)

	fixture.rootService.failures = map[string]error{writeDomain: refusedWith(rootapi.CodeUnreachable), lockMailbox: refusedWith(rootapi.CodeUnreachable)}
	if err := fixture.service.FollowAccount(ctx, "alice"); err != nil {
		t.Errorf("an account followed on a server without the mail server answered %v, want no error", err)
	}
}

// Rule: the step that takes a domain's mail off marks its mailboxes not finished before it asks,
// so a delete cut off after it, by a restart of the panel, leaves no finished mailbox without its
// line in the mailboxes file the root service removed.
func TestDomainRemovingMarksTheMailboxesNotFinishedFirst(t *testing.T) {
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(aliceDomain, "shop", 50, false)
	fixture.addMailbox(alanDomain, "info", 0, false)

	if err := runAll(fixture.service.DomainRemoving(fixture.domain(aliceDomain))); err != nil {
		t.Fatal(err)
	}

	fixture.wantAsked("remove-domain alice " + aliceDomain)
	fixture.wantRows(aliceDomain, "info:0* shop:50*")
	fixture.wantRows(alanDomain, "info:0")
}

// Rule: the steps a domain's event gets write the rows as they stand when the steps run, so a
// pointer stored after the step was made is in what is written.
func TestDomainChangedWritesTheRowsAsTheyAreWhenItRuns(t *testing.T) {
	fixture := newFixture(t)
	list := fixture.service.DomainChanged(fixture.domain(aliceDomain))
	fixture.addPointer(aliceDomain, "alice.example.com")
	fixture.addMailbox(aliceDomain, "info", 50, false)
	if err := runAll(list); err != nil {
		t.Fatal(err)
	}
	written := fixture.rootService.lastWritten(t)
	if len(written.Pointers) != 1 || written.Pointers[0] != "alice.example.com" || len(written.Mailboxes) != 1 {
		t.Errorf("the domain was written with the pointers %v and the mailboxes %v, want those stored before the step ran", written.Pointers, written.Mailboxes)
	}
}

// Rule: the start of the panel writes the two configuration files, then the mail of every
// finished domain, then locks or opens the own mailbox of every account by whether it is kept
// out, as one job about the whole server. Without a hostname the configuration files are left
// out; a server without the mail server is no failure. An account that is not finished, which
// may have no system user yet, is left out.
func TestBringInStep(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alan'")
	fixture.addAccount("carol", accounts.RoleUser, "hostco")
	fixture.exec("UPDATE accounts SET not_finished = 1 WHERE username = 'carol'")
	watcher := newWatcher()
	if err := fixture.service.BringInStep(ctx, watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"server "+hostname,
		"write alan "+alanDomain+" []", "write alice "+aliceDomain+" []",
		"lock alan locked=true", "lock alice locked=false", "lock boss locked=false", "lock hostco locked=false",
	)
	if jobs := watcher.jobs(); jobs != ": Write mail server configuration; Write mail of "+alanDomain+"; Write mail of "+aliceDomain+
		"; Lock the mailbox of alan; Unlock the mailbox of alice; Unlock the mailbox of boss; Unlock the mailbox of hostco" {
		t.Errorf("the watcher was told of %q, want one job with every step", jobs)
	}

	withoutHostname := newFixtureWithHostname(t, "")
	withoutHostname.rootService.failures = map[string]error{
		writeDomain: refusedWith(rootapi.CodeUnreachable), lockMailbox: refusedWith(rootapi.CodeUnreachable),
	}
	if err := withoutHostname.service.BringInStep(ctx, nil); err != nil {
		t.Errorf("the start on a server without hostname and mail server answered %v, want no error", err)
	}
	withoutHostname.wantAsked(
		"write alan "+alanDomain+" []", "write alice "+aliceDomain+" []",
		"lock alan locked=false", "lock alice locked=false", "lock boss locked=false", "lock hostco locked=false",
	)
}

// Rule: a change of a domain's records writes its mail again only when the answer to whose mail
// this server takes changed with it. The step reads the records as they are stored when it runs.
func TestRecordsChangedWritesWhenTheAnswerChanged(t *testing.T) {
	fixture := newFixture(t)
	domain := fixture.domain(aliceDomain)
	fixture.addMXRecords(aliceDomain, "mail."+aliceDomain)

	for _, before := range [][]string{nil, {"mail." + aliceDomain}, {"mx.elsewhere.example", aliceDomain}} {
		following, err := fixture.service.RecordsChanged(ctx, domain, before)
		if err != nil || len(following) != 0 {
			t.Errorf("records that named this server before (%q) and still do gave %d steps (%v), want none", before, len(following), err)
		}
	}
	following, err := fixture.service.RecordsChanged(ctx, domain, []string{"mx.elsewhere.example"})
	if err != nil || len(following) != 1 || following[0].RefusalMeans != sites.MailRefused {
		t.Fatalf("records that name this server again gave %+v (%v), want the step that writes the mail", following, err)
	}
	if _, err := following[0].Run(ctx); err != nil {
		t.Fatal(err)
	}
	if !fixture.rootService.lastWritten(t).Local {
		t.Error("a domain whose MX record names this server again was written as not local")
	}

	fixture.exec("UPDATE dns_records SET value = 'mx.elsewhere.example' WHERE domain = ?", aliceDomain)
	following, err = fixture.service.RecordsChanged(ctx, domain, []string{"mail." + aliceDomain})
	if err != nil || len(following) != 1 {
		t.Fatalf("records that name another server now gave %d steps (%v), want one", len(following), err)
	}
	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeUnreachable)
	if _, err := following[0].Run(ctx); err != nil {
		t.Errorf("the step on a server without the mail server answered %v, want it done", err)
	}
	if fixture.rootService.lastWritten(t).Local {
		t.Error("a domain whose MX record names another server was written as local")
	}
	fixture.wantAsked("write alice "+aliceDomain+" []", "write alice "+aliceDomain+" []")
}

// Rule: a new hostname sends write_mail_server with it as a job about the whole server; without
// a hostname nothing is asked.
func TestWriteServerFollowsTheHostname(t *testing.T) {
	fixture := newFixture(t)
	watcher := newWatcher()
	if err := fixture.service.WriteServer(ctx, watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("server " + hostname)
	if jobs := watcher.jobs(); jobs != ": Write mail server configuration" {
		t.Errorf("the watcher was told of %q, want one job about the whole server", jobs)
	}
	fixture.rootService.failures[writeServer] = refusedWith(rootapi.CodeFailed)
	if err := fixture.service.WriteServer(ctx, nil); refusalCode(err) != rootapi.CodeFailed {
		t.Errorf("a refused write_mail_server answered %v, want the refusal", err)
	}

	withoutHostname := newFixtureWithHostname(t, "")
	if err := withoutHostname.service.WriteServer(ctx, nil); err != nil {
		t.Fatal(err)
	}
	withoutHostname.wantAsked()
}
