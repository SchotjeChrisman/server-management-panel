package mail

import (
	"testing"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
)

// Rule: each of the three choices is stored and written as the root service takes it: empty for
// "Fail", ":blackhole:" for "Ignore", the address for an address.
func TestSetCatchAll(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	domain := fixture.domain(aliceDomain)
	for _, test := range []struct {
		typed   CatchAll
		stored  CatchAll
		written string
	}{
		{CatchAll{Kind: CatchAllIgnore, Address: "ignored@example.net"}, CatchAll{Kind: CatchAllIgnore}, mailrules.DestinationBlackhole},
		{CatchAll{Kind: CatchAllAddress, Address: "All@Example.NET"}, CatchAll{Kind: CatchAllAddress, Address: "All@example.net"}, "All@example.net"},
		{CatchAll{Kind: CatchAllFail}, CatchAll{Kind: CatchAllFail}, ""},
	} {
		watcher := newWatcher()
		if err := fixture.service.SetCatchAll(ctx, domain, test.typed, watcher); err != nil {
			t.Fatalf("%+v: %v", test.typed, err)
		}
		stored, err := fixture.service.CatchAll(ctx, domain)
		if err != nil || stored != test.stored {
			t.Errorf("%+v is stored as %+v, %v, want %+v", test.typed, stored, err, test.stored)
		}
		if written := fixture.rootService.lastWritten(t).CatchAll; written != test.written {
			t.Errorf("%+v is written as %q, want %q", test.typed, written, test.written)
		}
		if want := aliceDomain + ": Write mail of " + aliceDomain; watcher.jobs() != want {
			t.Errorf("the job is %q, want %q", watcher.jobs(), want)
		}
	}
}

// Rule: an address at the domain itself or at one of its pointers must be a mailbox or forwarder
// of the domain, the account's own mailbox among them; its part before "@" is made small.
func TestCatchAllAtTheDomain(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addForwarder(aliceDomain, "sales", "a@example.net")
	fixture.addPointer(aliceDomain, "alice.example.com")
	domain := fixture.domain(aliceDomain)
	for typed, stored := range map[string]string{
		"INFO@" + aliceDomain:     "info@" + aliceDomain,
		"sales@alice.example.com": "sales@alice.example.com",
		"alice@" + aliceDomain:    "alice@" + aliceDomain,
	} {
		if err := fixture.service.SetCatchAll(ctx, domain, CatchAll{Kind: CatchAllAddress, Address: typed}, newWatcher()); err != nil {
			t.Fatalf("%s: %v", typed, err)
		}
		if got, _ := fixture.service.CatchAll(ctx, domain); got.Address != stored {
			t.Errorf("%s is stored as %q, want %q", typed, got.Address, stored)
		}
	}
	fixture.forgetAsked()
	for _, address := range []string{"nobody@" + aliceDomain, "nobody@alice.example.com"} {
		err := fixture.service.SetCatchAll(ctx, domain, CatchAll{Kind: CatchAllAddress, Address: address}, newWatcher())
		wantRefusedAt(t, err, FieldAddress, "An address at this domain must be one of its mail accounts or forwarders.")
	}
	fixture.wantAsked()
}

// Rule: a choice that is no kind and an address that breaks the outside address rule are refused
// at their fields, and nothing changes.
func TestSetCatchAllRefused(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	domain := fixture.domain(aliceDomain)
	wantRefusedAt(t, fixture.service.SetCatchAll(ctx, domain, CatchAll{Kind: "forward"}, newWatcher()), FieldCatchAll, "Choose Fail, Ignore or an address.")
	for _, address := range []string{"", "a|b@example.net", "a@example.net,b@example.net", ":blackhole:"} {
		err := fixture.service.SetCatchAll(ctx, domain, CatchAll{Kind: CatchAllAddress, Address: address}, newWatcher())
		if refusal := fieldErrorOf(err); refusal == nil || refusal.Field != FieldAddress {
			t.Errorf("%q answers %v, want a refusal at the address", address, err)
		}
	}
	if stored, _ := fixture.service.CatchAll(ctx, domain); stored != (CatchAll{Kind: CatchAllFail}) {
		t.Errorf("a refused catch-all stored %+v", stored)
	}
	fixture.wantAsked()
}

// Rule: when the root service does not write the catch-all, the old one is stored again.
func TestSetCatchAllThatIsNotWritten(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.setCatchAll(aliceDomain, CatchAllIgnore, "")
	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeFailed)
	domain := fixture.domain(aliceDomain)
	err := fixture.service.SetCatchAll(ctx, domain, CatchAll{Kind: CatchAllAddress, Address: "all@example.net"}, newWatcher())
	wantFailedWith(t, err, "The mail server did not finish the change; see Activity.")
	if stored, _ := fixture.service.CatchAll(ctx, domain); stored != (CatchAll{Kind: CatchAllIgnore}) {
		t.Errorf("a catch-all that was not written left %+v", stored)
	}
}

// Rule: without a hostname the catch-all, forwarders, autoresponders, vacation messages and spam
// filters change nothing.
func TestMailSettingsNeedHostname(t *testing.T) {
	t.Parallel()
	fixture := newFixtureWithHostname(t, "")
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addForwarder(aliceDomain, "sales", "a@example.net")
	fixture.addAutoresponder(aliceDomain, "sales", "")
	fixture.addVacation(aliceDomain, "info")
	fixture.exec("INSERT INTO mail_blocks (domain, kind, value) VALUES (?, 'word', 'lottery')", aliceDomain)
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)
	_, forwarderErr := fixture.service.CreateForwarder(ctx, alice, domain, TypedForwarder{Name: "jobs", Destination: "a@example.net"}, newWatcher())
	_, autoresponderErr := fixture.service.CreateAutoresponder(ctx, alice, domain, TypedAutoresponder{Name: "jobs", Text: "Hi."}, newWatcher())
	_, vacationErr := fixture.service.CreateVacation(ctx, domain, typedVacationOf("alice", "Away."), newWatcher())
	for _, err := range []error{
		fixture.service.SetCatchAll(ctx, domain, CatchAll{Kind: CatchAllIgnore}, newWatcher()),
		forwarderErr,
		fixture.service.ChangeForwarder(ctx, domain, "sales", TypedForwarder{Destination: ":fail:"}, newWatcher()),
		fixture.service.DeleteForwarders(ctx, domain, []string{"sales"}, newWatcher()),
		autoresponderErr,
		fixture.service.ChangeAutoresponder(ctx, domain, "sales", TypedAutoresponder{Text: "Hi."}, newWatcher()),
		fixture.service.DeleteAutoresponders(ctx, domain, []string{"sales"}, newWatcher()),
		vacationErr,
		fixture.service.ChangeVacation(ctx, domain, "info", typedVacationOf("", "Hi."), newWatcher()),
		fixture.service.DeleteVacations(ctx, domain, []string{"info"}, newWatcher()),
		fixture.service.AddBlock(ctx, domain, "word", "casino", newWatcher()),
		fixture.service.DeleteBlocks(ctx, domain, []string{"1"}, newWatcher()),
		fixture.service.SetAdultFilter(ctx, domain, true, newWatcher()),
	} {
		wantRefusedAt(t, err, "", NoHostnameText)
	}
	fixture.wantAsked()
}
