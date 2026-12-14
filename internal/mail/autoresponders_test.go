package mail

import (
	"errors"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// autorespondersText is the autoresponders of a domain as a text to compare: "name:text>cc ...".
func (fixture *fixture) autorespondersText(domain string) string {
	fixture.t.Helper()
	autoresponders, err := fixture.service.Autoresponders(ctx, fixture.domain(domain))
	if err != nil {
		fixture.t.Fatal(err)
	}
	text := ""
	for _, autoresponder := range autoresponders {
		text += " " + autoresponder.Name + ":" + autoresponder.Text + ">" + autoresponder.CC
	}
	return text
}

// Rule: a created autoresponder is stored, its text written and then the domain's mail; its name
// may be a mailbox's or the username; the CC counts only while it is ticked.
func TestCreateAutoresponder(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	alice, domain := fixture.account("alice"), fixture.domain(aliceDomain)
	watcher := newWatcher()
	address, err := fixture.service.CreateAutoresponder(ctx, alice, domain, TypedAutoresponder{Name: "Info", Text: "Thanks.\r\nWe answer soon.", HasCC: true, CC: "copy@Example.NET"}, watcher)
	if err != nil {
		t.Fatal(err)
	}
	if address != "info@"+aliceDomain {
		t.Errorf("the address is %q", address)
	}
	if _, err := fixture.service.CreateAutoresponder(ctx, alice, domain, TypedAutoresponder{Name: "alice", Text: "Away.", CC: "not@example.net"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.autorespondersText(aliceDomain); got != " alice:Away.> info:Thanks.\nWe answer soon.>copy@example.net" {
		t.Errorf("the autoresponders are %q", got)
	}
	fixture.wantAsked(
		"text alice "+aliceDomain+" autoresponder info text=Thanks.\nWe answer soon.", "write alice "+aliceDomain+" [info:0]",
		"text alice "+aliceDomain+" autoresponder alice text=Away.", "write alice "+aliceDomain+" [info:0]",
	)
	written := fixture.rootService.lastWritten(t).Autoresponders
	if len(written) != 2 || written[1] != (rootapi.Autoresponder{Name: "info", CC: "copy@example.net"}) {
		t.Errorf("the autoresponders written are %+v", written)
	}
	if want := "info@" + aliceDomain + ": Write text of info@" + aliceDomain + "; Write mail of " + aliceDomain; watcher.jobs() != want {
		t.Errorf("the job is %q, want %q", watcher.jobs(), want)
	}
}

// Rule: the name, the text and a ticked CC follow their rules, a name is not another
// autoresponder's, and the limit holds; each refusal changes nothing.
func TestCreateAutoresponderRefused(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAutoresponder(aliceDomain, "sales", "")
	fixture.forgetAsked()
	for _, test := range []struct {
		typed TypedAutoresponder
		field string
	}{
		{TypedAutoresponder{Name: "sales", Text: "Hi."}, FieldName},
		{TypedAutoresponder{Name: "create", Text: "Hi."}, FieldName},
		{TypedAutoresponder{Name: "-x", Text: "Hi."}, FieldName},
		{TypedAutoresponder{Name: "jobs", Text: ""}, FieldText},
		{TypedAutoresponder{Name: "jobs", Text: strings.Repeat("a", 4097)}, FieldText},
		{TypedAutoresponder{Name: "jobs", Text: "Hi.", HasCC: true, CC: ""}, FieldCC},
		{TypedAutoresponder{Name: "jobs", Text: "Hi.", HasCC: true, CC: "a@b@example.net"}, FieldCC},
	} {
		_, err := fixture.service.CreateAutoresponder(ctx, fixture.account("alice"), fixture.domain(aliceDomain), test.typed, newWatcher())
		if refusal := fieldErrorOf(err); refusal == nil || refusal.Field != test.field {
			t.Errorf("%q, %v answers %v, want a refusal at %q", test.typed.Name, test.typed.HasCC, err, test.field)
		}
	}
	fixture.setLimits("alice", 10, 10, 1)
	_, err := fixture.service.CreateAutoresponder(ctx, fixture.account("alice"), fixture.domain(aliceDomain), TypedAutoresponder{Name: "jobs", Text: "Hi."}, newWatcher())
	wantRefusedAt(t, err, FieldName, "This account has as many autoresponders as its limit allows.")
	if got := fixture.autorespondersText(aliceDomain); got != " sales:Thanks.>" {
		t.Errorf("a refused autoresponder left %q", got)
	}
	fixture.wantAsked()
}

// Rule: a change writes the new text and the domain's mail; when a step is refused the row is as
// it was, and a text that was refused is not followed by the domain's mail.
func TestChangeAutoresponder(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAutoresponder(aliceDomain, "sales", "copy@example.net")
	domain := fixture.domain(aliceDomain)
	if err := fixture.service.ChangeAutoresponder(ctx, domain, "sales", TypedAutoresponder{Text: "New.", CC: "kept@example.net"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.autorespondersText(aliceDomain); got != " sales:New.>" {
		t.Errorf("the changed autoresponder is %q", got)
	}
	fixture.forgetAsked()
	fixture.rootService.failures[setText] = refusedWith(rootapi.CodeMissing)
	err := fixture.service.ChangeAutoresponder(ctx, domain, "sales", TypedAutoresponder{Text: "Newer."}, newWatcher())
	wantFailedWith(t, err, "The mail server lacks a file this change needs.")
	fixture.wantAsked("text alice " + aliceDomain + " autoresponder sales text=Newer.")
	if got := fixture.autorespondersText(aliceDomain); got != " sales:New.>" {
		t.Errorf("a change that was not written left %q", got)
	}
	_, err = fixture.service.CreateAutoresponder(ctx, fixture.account("alice"), domain, TypedAutoresponder{Name: "jobs", Text: "Hi."}, newWatcher())
	wantFailedWith(t, err, "The mail server lacks a file this change needs.")
	if got := fixture.autorespondersText(aliceDomain); got != " sales:New.>" {
		t.Errorf("a create that was not written left %q", got)
	}
	if err := fixture.service.ChangeAutoresponder(ctx, domain, "nobody", TypedAutoresponder{Text: "Hi."}, newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("changing an autoresponder that is not there answers %v", err)
	}
}

// Rule: a delete takes ticked autoresponders of the domain only, and puts them back when the
// domain's mail is not written.
func TestDeleteAutoresponders(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAutoresponder(aliceDomain, "sales", "copy@example.net")
	fixture.addAutoresponder(aliceDomain, "jobs", "")
	domain := fixture.domain(aliceDomain)
	if err := fixture.service.DeleteAutoresponders(ctx, domain, []string{"sales", "nobody"}, newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a delete with a name that is not there answers %v", err)
	}
	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeFailed)
	wantFailedWith(t, fixture.service.DeleteAutoresponders(ctx, domain, []string{"sales"}, newWatcher()), "The mail server did not finish the change; see Activity.")
	if got := fixture.autorespondersText(aliceDomain); got != " jobs:Thanks.> sales:Thanks.>copy@example.net" {
		t.Errorf("a delete that was not written left %q", got)
	}
	delete(fixture.rootService.failures, writeDomain)
	if err := fixture.service.DeleteAutoresponders(ctx, domain, []string{"sales"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.autorespondersText(aliceDomain); got != " jobs:Thanks.>" {
		t.Errorf("the autoresponders after the delete are %q", got)
	}
}
