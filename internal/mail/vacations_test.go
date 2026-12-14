package mail

import (
	"errors"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// typedVacationOf is a vacation message for a mailbox from the morning of 24 December 2026 to the
// evening of 4 January 2027; the fixture's clock stands at 12 December 2026.
func typedVacationOf(mailbox, text string) TypedVacation {
	return TypedVacation{Mailbox: mailbox, Text: text, StartPart: "Morning", StartDate: "2026-12-24", EndPart: "Evening", EndDate: "2027-01-04"}
}

// vacationsText is the vacation messages of a domain as a text to compare: "name:text ...".
func (fixture *fixture) vacationsText(domain string) string {
	fixture.t.Helper()
	vacations, err := fixture.service.Vacations(ctx, fixture.domain(domain))
	if err != nil {
		fixture.t.Fatal(err)
	}
	text := ""
	for _, vacation := range vacations {
		text += " " + vacation.Name + ":" + vacation.Text
	}
	return text
}

// Rule: Set new vacation message offers the account's own mailbox and the domain's finished
// mailboxes, each only while it has no vacation message.
func TestMailboxesWithoutVacation(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "sales", 0, false)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(aliceDomain, "shop", 0, true)
	fixture.addMailbox(aliceDomain, "away", 0, false)
	fixture.addVacation(aliceDomain, "away")
	offered := func() string {
		mailboxes, err := fixture.service.MailboxesWithoutVacation(ctx, fixture.domain(aliceDomain))
		if err != nil {
			t.Fatal(err)
		}
		text := ""
		for _, mailbox := range mailboxes {
			text += " " + mailbox.Address
		}
		return text
	}
	if got, want := offered(), " alice@"+aliceDomain+" info@"+aliceDomain+" sales@"+aliceDomain; got != want {
		t.Errorf("offered are %q, want %q", got, want)
	}
	fixture.addVacation(aliceDomain, "alice")
	if got, want := offered(), " info@"+aliceDomain+" sales@"+aliceDomain; got != want {
		t.Errorf("with a vacation message of its own, offered are %q, want %q", got, want)
	}
}

// Rule: a vacation message runs from the hour its start's part of the day begins to the hour its
// end's part begins, in the server's time zone; it is stored, its text written and then the
// domain's mail, for a mailbox or the account's own.
func TestCreateVacation(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	domain := fixture.domain(aliceDomain)
	watcher := newWatcher()
	address, err := fixture.service.CreateVacation(ctx, domain, typedVacationOf("info", "Away."), watcher)
	if err != nil {
		t.Fatal(err)
	}
	if address != "info@"+aliceDomain {
		t.Errorf("the address is %q", address)
	}
	start, end := time.Date(2026, time.December, 24, 6, 0, 0, 0, time.Local), time.Date(2027, time.January, 4, 18, 0, 0, 0, time.Local)
	vacation, err := fixture.service.Vacation(ctx, domain, "info")
	if err != nil || !vacation.Start.Equal(start) || !vacation.End.Equal(end) || vacation.Text != "Away." {
		t.Errorf("the vacation message is %+v, %v, want from %v to %v", vacation, err, start, end)
	}
	written := fixture.rootService.lastWritten(t).Vacations
	if len(written) != 1 || written[0] != (rootapi.Vacation{Name: "info", Start: start.Unix(), End: end.Unix()}) {
		t.Errorf("the vacation messages written are %+v", written)
	}
	if want := "info@" + aliceDomain + ": Write text of info@" + aliceDomain + "; Write mail of " + aliceDomain; watcher.jobs() != want {
		t.Errorf("the job is %q, want %q", watcher.jobs(), want)
	}
	if _, err := fixture.service.CreateVacation(ctx, domain, typedVacationOf("alice", "Gone."), newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.vacationsText(aliceDomain); got != " alice:Gone. info:Away." {
		t.Errorf("the vacation messages are %q", got)
	}
}

// Rule: the mailbox must be one Set new vacation message offers, the text follows its rule, each
// moment is a part of the day and a date, and the end lies after the start and after now; each
// refusal is at its field and changes nothing.
func TestCreateVacationRefused(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(aliceDomain, "shop", 0, true)
	fixture.addMailbox(aliceDomain, "away", 0, false)
	fixture.addMailbox(alanDomain, "other", 0, false)
	fixture.addVacation(aliceDomain, "away")
	fixture.forgetAsked()
	with := func(change func(typed *TypedVacation)) TypedVacation {
		typed := typedVacationOf("info", "Away.")
		change(&typed)
		return typed
	}
	for _, test := range []struct {
		typed TypedVacation
		field string
	}{
		{typedVacationOf("away", "Away."), FieldMailbox},
		{typedVacationOf("shop", "Away."), FieldMailbox},
		{typedVacationOf("other", "Away."), FieldMailbox},
		{typedVacationOf("../alan", "Away."), FieldMailbox},
		{typedVacationOf("info", ""), FieldText},
		{with(func(typed *TypedVacation) { typed.StartPart = "Night" }), FieldStartDate},
		{with(func(typed *TypedVacation) { typed.StartDate = "24 December 2026" }), FieldStartDate},
		{with(func(typed *TypedVacation) { typed.EndDate = "2027-02-30" }), FieldEndDate},
		{with(func(typed *TypedVacation) { typed.EndDate = "2026-12-24"; typed.EndPart = "Morning" }), FieldEndDate},
		{with(func(typed *TypedVacation) { typed.StartDate = "2026-12-01"; typed.EndDate = "2026-12-11" }), FieldEndDate},
		{with(func(typed *TypedVacation) { typed.EndDate = "2107-01-01" }), FieldEndDate},
	} {
		_, err := fixture.service.CreateVacation(ctx, fixture.domain(aliceDomain), test.typed, newWatcher())
		if refusal := fieldErrorOf(err); refusal == nil || refusal.Field != test.field {
			t.Errorf("%+v answers %v, want a refusal at %q", test.typed, err, test.field)
		}
	}
	if got := fixture.vacationsText(aliceDomain); got != " away:Away." {
		t.Errorf("a refused vacation message left %q", got)
	}
	fixture.wantAsked()
}

// Rule: a change writes the new text, start and end; when a step is refused, and for a delete
// that is not written, the rows are as they were; a delete takes ticked vacation messages of the
// domain only.
func TestChangeAndDeleteVacations(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addVacation(aliceDomain, "info")
	fixture.addVacation(aliceDomain, "alice")
	domain := fixture.domain(aliceDomain)
	if err := fixture.service.ChangeVacation(ctx, domain, "info", typedVacationOf("ignored", "Back soon."), newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.vacationsText(aliceDomain); got != " alice:Away. info:Back soon." {
		t.Errorf("the changed vacation messages are %q", got)
	}
	if err := fixture.service.ChangeVacation(ctx, domain, "nobody", typedVacationOf("", "Hi."), newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("changing a vacation message that is not there answers %v", err)
	}
	if err := fixture.service.DeleteVacations(ctx, domain, []string{"info", "nobody"}, newWatcher()); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a delete with a name that is not there answers %v", err)
	}

	fixture.rootService.failures[writeDomain] = refusedWith(rootapi.CodeInvalid)
	wantFailedWith(t, fixture.service.ChangeVacation(ctx, domain, "info", typedVacationOf("", "Never."), newWatcher()), "The mail server did not accept a name, a size or the password.")
	wantFailedWith(t, fixture.service.DeleteVacations(ctx, domain, []string{"info"}, newWatcher()), "The mail server did not accept a name, a size or the password.")
	if got := fixture.vacationsText(aliceDomain); got != " alice:Away. info:Back soon." {
		t.Errorf("changes that were not written left %q", got)
	}
	delete(fixture.rootService.failures, writeDomain)
	if err := fixture.service.DeleteVacations(ctx, domain, []string{"alice"}, newWatcher()); err != nil {
		t.Fatal(err)
	}
	if got := fixture.vacationsText(aliceDomain); got != " info:Back soon." {
		t.Errorf("the vacation messages after the delete are %q", got)
	}
}
