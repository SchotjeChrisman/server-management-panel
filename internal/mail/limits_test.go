package mail

import (
	"fmt"
	"testing"

	"serverpanel/internal/mailrules"
)

// Rule: an account's e-mail accounts are the rows of all its domains, not finished ones too, and
// its own mailbox once it has a domain; every domain shows the own mailbox.
func TestCountsOf(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addMailbox(aliceDomain, "info", 0, false)
	fixture.addMailbox(unfinished, "shop", 0, true)
	fixture.addMailbox(alanDomain, "other", 0, false)
	fixture.addForwarder(aliceDomain, "sales", "a@example.net")
	fixture.exec("INSERT INTO mail_autoresponders (domain, name, text, cc) VALUES (?, 'info', 'Hi.', '')", aliceDomain)

	counts, err := fixture.service.CountsOf(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	got := fmt.Sprintf("%d %d %d, %d %d %d", counts.Mailboxes.Whole(), counts.Mailboxes.OfDomain(aliceDomain), counts.Mailboxes.OfDomain(unfinished),
		counts.Forwarders.Whole(), counts.Forwarders.OfDomain(aliceDomain), counts.Autoresponders.Whole())
	if want := "3 2 2, 1 1 1"; got != want {
		t.Errorf("alice counts %q, want %q", got, want)
	}

	none, err := fixture.service.CountsOf(ctx, "hostco")
	if err != nil {
		t.Fatal(err)
	}
	if none.Mailboxes.Whole() != 0 {
		t.Errorf("an account without a domain counts %d e-mail accounts, want none", none.Mailboxes.Whole())
	}
}

// Rule: a mailbox is refused at the account's limit, counting its own mailbox; at its reseller's
// limit, counting the reseller's other users; and at 500 on one domain.
func TestMailboxLimits(t *testing.T) {
	t.Parallel()
	create := func(fixture *fixture, owner, domain, name string) error {
		_, err := fixture.service.CreateMailbox(ctx, fixture.account(owner), fixture.domain(domain), typedMailbox(name, "0"), newWatcher())
		return err
	}

	fixture := newFixture(t)
	fixture.setLimits("alice", 2, 0, 0)
	if err := create(fixture, "alice", aliceDomain, "info"); err != nil {
		t.Fatalf("the second e-mail account, the own one being the first, is refused: %v", err)
	}
	wantRefusedAt(t, create(fixture, "alice", aliceDomain, "shop"), FieldName, "This account has as many e-mail accounts as its limit allows.")

	fixture = newFixture(t)
	fixture.setLimits("hostco", 3, 0, 0)
	fixture.addMailbox(alanDomain, "other", 0, false)
	// alice's own, alan's own and alan's other make three.
	wantRefusedAt(t, create(fixture, "alice", aliceDomain, "info"), FieldName, "The reseller of this account has as many e-mail accounts as its limit allows.")
	fixture.wantRows(aliceDomain, "")

	fixture = newFixture(t)
	for number := range mailrules.MaxMailboxesPerDomain {
		fixture.addMailbox(aliceDomain, fmt.Sprintf("box%d", number), 0, false)
	}
	wantRefusedAt(t, create(fixture, "alice", aliceDomain, "info"), FieldName, "A domain has at most 500 e-mail accounts.")
	if err := create(fixture, "alice", unfinished, "info"); err == nil {
		t.Error("a mailbox of a domain that is not finished was created")
	}
	fixture.wantAsked()
}
