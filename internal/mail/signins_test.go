package mail

import (
	"testing"
	"time"
)

// Rule: a mailbox's sign-in is written to its row and the account's own mailbox's beside the
// account, only when it is later than the one there; a name that is no mailbox is dropped; a
// mailbox that never signed in reads as never.
func TestMailboxSignIns(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(aliceDomain, "sales", 0, false)
	earlier, later := time.Unix(1765530000, 0), time.Unix(1765533600, 0)
	signIns := []MailboxSignIn{
		{Name: "info@" + aliceDomain, Moment: later},
		{Name: "info@" + aliceDomain, Moment: earlier},
		{Name: "alice", Moment: later},
		{Name: "alice", Moment: earlier},
		{Name: "nobody@" + aliceDomain, Moment: later},
		{Name: "nobody", Moment: later},
	}
	if err := fixture.service.NoteSignIns(ctx, signIns); err != nil {
		t.Fatal(err)
	}
	listing, err := fixture.service.Mailboxes(ctx, fixture.domain(aliceDomain))
	if err != nil {
		t.Fatal(err)
	}
	lastSignIns := map[string]time.Time{}
	for _, mailbox := range listing.Mailboxes {
		lastSignIns[mailbox.Name] = mailbox.LastSignIn
	}
	for name, want := range map[string]time.Time{"alice": later, "info": later, "sales": {}} {
		if got := lastSignIns[name]; !got.Equal(want) {
			t.Errorf("the last sign-in of %s is %s, want %s", name, got, want)
		}
	}
	var mainRows int
	if err := fixture.database.QueryRow("SELECT count(*) FROM main_mailbox_sign_ins").Scan(&mainRows); err != nil || mainRows != 1 {
		t.Errorf("%d rows of own mailboxes (%v), want the one of alice", mainRows, err)
	}
}

// Rule: a name is a mailbox's when its domain has a mailbox of that name; a username alone is
// not, since the accounts answer for it.
func TestIsMailboxName(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	for name, want := range map[string]bool{"info@" + aliceDomain: true, "sales@" + aliceDomain: false, "info@" + alanDomain: false, "alice": false} {
		got, err := fixture.service.IsMailboxName(ctx, name)
		if err != nil || got != want {
			t.Errorf("%s is a mailbox: %v (%v), want %v", name, got, err, want)
		}
	}
}
