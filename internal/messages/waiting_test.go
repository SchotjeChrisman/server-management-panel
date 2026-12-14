package messages

import (
	"context"
	"testing"

	"serverpanel/internal/accounts"
)

// Rule: what waits for an account is its unread message copies, its own tickets whose newest
// entry is not its own and not yet seen, and the open tickets it may answer whose newest entry
// it has not seen. Opening marks seen, except from a session somebody else works in.
func TestWhatWaits(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	alice, hostco := fixture.account("alice"), fixture.account("hostco")
	everyone := []string{"boss", "second", "hostco", "webhaus", "alice", "bobby", "carol"}
	// wantWaiting checks the count of every account; one that is not named has nothing waiting.
	wantWaiting := func(after string, want map[string]int) {
		t.Helper()
		for _, username := range everyone {
			if got := fixture.waiting(username); got != want[username] {
				t.Errorf("after %s, %d wait for %s, want %d", after, got, username, want[username])
			}
		}
	}

	wantWaiting("nothing", nil)
	fixture.send("boss", accounts.LevelAdmin, "hostco", "alice")
	wantWaiting("a message to hostco and alice", map[string]int{"hostco": 1, "alice": 1})

	number := fixture.createTicket("alice")
	wantWaiting("a ticket from alice", map[string]int{"hostco": 2, "alice": 1})

	const asSomebodyElse, asItself = false, true
	if _, err := fixture.service.TicketToAnswer(ctx, hostco, accounts.LevelReseller, number, asSomebodyElse); err != nil {
		t.Fatal(err)
	}
	wantWaiting("somebody who works as hostco opened the ticket", map[string]int{"hostco": 2, "alice": 1})
	if _, err := fixture.service.TicketToAnswer(ctx, hostco, accounts.LevelReseller, number, asItself); err != nil {
		t.Fatal(err)
	}
	wantWaiting("hostco opened the ticket", map[string]int{"hostco": 1, "alice": 1})

	if err := fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "Done.", StatusOpen); err != nil {
		t.Fatal(err)
	}
	wantWaiting("hostco answered", map[string]int{"hostco": 1, "alice": 2})
	if _, err := fixture.service.OwnTicket(ctx, alice, number, asSomebodyElse); err != nil {
		t.Fatal(err)
	}
	wantWaiting("somebody who works as alice opened the ticket", map[string]int{"hostco": 1, "alice": 2})
	if _, err := fixture.service.OwnTicket(ctx, alice, number, asItself); err != nil {
		t.Fatal(err)
	}
	wantWaiting("alice opened the ticket", map[string]int{"hostco": 1, "alice": 1})

	if err := fixture.service.Reply(ctx, alice, number, "Thanks."); err != nil {
		t.Fatal(err)
	}
	wantWaiting("alice replied", map[string]int{"hostco": 2, "alice": 1})
	// A closed ticket no longer waits for the side that answers.
	if err := fixture.service.SetStatus(ctx, hostco, accounts.LevelReseller, number, StatusClosed); err != nil {
		t.Fatal(err)
	}
	wantWaiting("hostco closed the ticket", map[string]int{"hostco": 1, "alice": 1})

	// An answer that closes the ticket still waits for its sender.
	if err := fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "Closed now.", StatusClosed); err != nil {
		t.Fatal(err)
	}
	wantWaiting("hostco answered and closed", map[string]int{"hostco": 1, "alice": 2})
}

// Rule: for tickets to the admins, seen by one admin is seen by all.
func TestATicketToTheAdminsWaitsForAllUntilOneSeesIt(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	ofHostco := fixture.createTicket("hostco")
	ofCarol := fixture.createTicket("carol")
	if boss, second := fixture.waiting("boss"), fixture.waiting("second"); boss != 2 || second != 1 {
		t.Errorf("%d wait for boss and %d for second, want 2 and 1: the user of boss is its own", boss, second)
	}
	if _, err := fixture.service.TicketToAnswer(ctx, fixture.account("second"), accounts.LevelAdmin, ofHostco, true); err != nil {
		t.Fatal(err)
	}
	if boss, second := fixture.waiting("boss"), fixture.waiting("second"); boss != 1 || second != 0 {
		t.Errorf("after second saw it, %d wait for boss and %d for second, want 1 and 0", boss, second)
	}
	if _, err := fixture.service.TicketToAnswer(ctx, fixture.account("boss"), accounts.LevelReseller, ofCarol, true); err != nil {
		t.Fatal(err)
	}
	if boss := fixture.waiting("boss"); boss != 0 {
		t.Errorf("after boss saw the ticket of its user, %d wait for it, want 0", boss)
	}
}
