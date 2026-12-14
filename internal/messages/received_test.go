package messages

import (
	"context"
	"testing"

	"serverpanel/internal/accounts"
)

// Rule: opening a message marks it read, except from a session somebody else works in.
func TestOpeningAMessageMarksItRead(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	fixture.send("hostco", accounts.LevelReseller, "alice")
	alice := fixture.account("alice")

	opened, err := fixture.service.Open(ctx, alice, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if opened.Subject != draft.Subject || opened.Text != draft.Text || opened.Sender != "hostco" {
		t.Errorf("the opened message is %+v", opened)
	}
	if waiting := fixture.waiting("alice"); waiting != 1 {
		t.Errorf("after it was opened without reading, %d wait for alice, want 1", waiting)
	}
	if _, err := fixture.service.Open(ctx, alice, 1, true); err != nil {
		t.Fatal(err)
	}
	if waiting := fixture.waiting("alice"); waiting != 0 {
		t.Errorf("after it was read, %d wait for alice, want 0", waiting)
	}
}

// Rule: a recipient opens and deletes its own copy only; with the last copy the message goes.
func TestOnlyTheRecipientOpensAndDeletesItsCopy(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	fixture.send("boss", accounts.LevelAdmin, "hostco", "alice")
	ticket := fixture.createTicket("alice")

	for _, other := range []string{"boss", "second", "webhaus", "bobby"} {
		_, err := fixture.service.Open(ctx, fixture.account(other), 1, true)
		wantNotAllowed(t, other+" opens a message that was not sent to it", err)
		if err := fixture.service.DeleteReceived(ctx, fixture.account(other), []int64{1, ticket, 999}); err != nil {
			t.Fatal(err)
		}
	}
	_, err := fixture.service.Open(ctx, fixture.account("alice"), ticket, true)
	wantNotAllowed(t, "a ticket opened as a message", err)
	_, err = fixture.service.Open(ctx, fixture.account("alice"), 999, true)
	wantNotAllowed(t, "a number that does not exist", err)
	if got, want := fixture.stored(), [3]int{2, 2, 2}; got != want {
		t.Fatalf("after others tried, %v is stored, want %v", got, want)
	}
	if waiting := fixture.waiting("hostco"); waiting != 2 {
		t.Errorf("%d wait for hostco, want its unread message and the ticket of alice", waiting)
	}

	if err := fixture.service.DeleteReceived(ctx, fixture.account("alice"), []int64{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.Open(ctx, fixture.account("hostco"), 1, true); err != nil {
		t.Errorf("after alice deleted her copy, hostco cannot open its own: %v", err)
	}
	if err := fixture.service.DeleteReceived(ctx, fixture.account("hostco"), []int64{1}); err != nil {
		t.Fatal(err)
	}
	if got, want := fixture.stored(), [3]int{1, 1, 0}; got != want {
		t.Errorf("after the last copy went, %v is stored, want %v: the ticket alone", got, want)
	}
}

// Rule: deleting an account takes its things with it, and the names kept for the record stay.
func TestDeletingAnAccountTakesItsThings(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	fixture.send("second", accounts.LevelAdmin, "hostco", "alice", "webhaus")
	fixture.createTicket("alice")
	hostcoTicket := fixture.createTicket("hostco")
	bobbyTicket := fixture.createTicket("bobby")
	if err := fixture.service.Answer(ctx, fixture.account("webhaus"), accounts.LevelReseller, bobbyTicket, "Looking into it.", StatusOpen); err != nil {
		t.Fatal(err)
	}
	copyTo := CopyAddress{IsOn: true, Address: "copies@example.com"}
	for _, username := range []string{"hostco", "alice", "webhaus"} {
		if err := fixture.service.SetCopyAddress(ctx, fixture.account(username), copyTo); err != nil {
			t.Fatal(err)
		}
	}
	off := OptionsForm{Options: Options{TextWhenOff: "Call us."}}
	for _, reseller := range []string{"hostco", "webhaus"} {
		if err := fixture.service.SetOptions(ctx, fixture.account(reseller), accounts.LevelReseller, off); err != nil {
			t.Fatal(err)
		}
	}

	// The sender of the message goes: the message stays, under the name it was sent with.
	fixture.deleteAccount("second")
	opened, err := fixture.service.Open(ctx, fixture.account("alice"), 1, true)
	if err != nil || opened.Sender != "second" {
		t.Errorf("after its sender was deleted the message is %+v, %v", opened, err)
	}

	// A reseller goes with its users, as the account service deletes them.
	fixture.deleteAccount("alice")
	fixture.deleteAccount("half")
	fixture.deleteAccount("hostco")
	_, err = fixture.service.TicketToAnswer(ctx, fixture.account("boss"), accounts.LevelAdmin, hostcoTicket, true)
	wantNotAllowed(t, "the ticket of a deleted reseller", err)
	// What is left: the message with the copy of webhaus, and the ticket of bobby with its answer.
	if got, want := fixture.stored(), [3]int{2, 3, 1}; got != want {
		t.Errorf("after hostco and alice were deleted, %v is stored, want %v", got, want)
	}
	if got := fixture.rows("message_copy_addresses"); got != 1 {
		t.Errorf("%d copy addresses are stored, want that of webhaus alone", got)
	}
	if got := fixture.rows("ticket_options"); got != 1 {
		t.Errorf("%d sets of ticket options are stored, want that of webhaus alone", got)
	}

	fixture.deleteAccount("bobby")
	fixture.deleteAccount("webhaus")
	if got, want := fixture.stored(), [3]int{0, 0, 0}; got != want {
		t.Errorf("after every recipient and sender was deleted, %v is stored, want nothing", got)
	}
}
