package messages

import (
	"context"
	"slices"
	"testing"

	"serverpanel/internal/accounts"
)

// numbersToAnswer lists the numbers of the open tickets an account answers at a level, or -1
// when it may not answer tickets there at all.
func (fixture *fixture) numbersToAnswer(username string, level accounts.Level) []int64 {
	fixture.t.Helper()
	tickets, err := fixture.service.TicketsToAnswer(context.Background(), fixture.account(username), level, false)
	if err != nil {
		wantNotAllowed(fixture.t, username+" lists tickets at "+string(level)+" level", err)
		return []int64{-1}
	}
	var numbers []int64
	for _, ticket := range tickets {
		numbers = append(numbers, ticket.Number)
	}
	return numbers
}

// Rule: a ticket goes from a user to the account that created it, which finds it at Reseller
// level and nobody else reads it, other admins included; from a reseller to the admins
// together. An admin has nobody above and no tickets of its own.
func TestATicketGoesToTheAccountAbove(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	ofAlice := fixture.createTicket("alice")
	ofHostco := fixture.createTicket("hostco")
	ofCarol := fixture.createTicket("carol")
	_, err := fixture.service.CreateTicket(ctx, fixture.account("boss"), draft)
	wantNotAllowed(t, "a ticket from an admin", err)

	notHere := []int64{-1}
	tests := []struct {
		username string
		level    accounts.Level
		want     []int64
	}{
		{"boss", accounts.LevelAdmin, []int64{ofHostco}},
		{"second", accounts.LevelAdmin, []int64{ofHostco}},
		{"boss", accounts.LevelReseller, []int64{ofCarol}},
		{"second", accounts.LevelReseller, nil},
		{"hostco", accounts.LevelReseller, []int64{ofAlice}},
		{"webhaus", accounts.LevelReseller, nil},
		{"hostco", accounts.LevelAdmin, notHere},
		{"alice", accounts.LevelReseller, notHere},
		{"boss", accounts.LevelUser, notHere},
		{"alice", accounts.LevelUser, notHere},
	}
	for _, test := range tests {
		if got := fixture.numbersToAnswer(test.username, test.level); !slices.Equal(got, test.want) {
			t.Errorf("%s at %s level answers the tickets %v, want %v", test.username, test.level, got, test.want)
		}
	}

	// Each ticket by its number, from every side that is not its own.
	strangers := []struct {
		username string
		level    accounts.Level
		number   int64
	}{
		{"webhaus", accounts.LevelReseller, ofAlice},
		{"boss", accounts.LevelReseller, ofAlice},
		{"boss", accounts.LevelAdmin, ofAlice},
		{"second", accounts.LevelReseller, ofCarol},
		{"second", accounts.LevelAdmin, ofCarol},
		{"hostco", accounts.LevelReseller, ofHostco},
		{"hostco", accounts.LevelReseller, ofCarol},
		{"hostco", accounts.LevelAdmin, ofHostco},
		{"alice", accounts.LevelReseller, ofAlice},
		{"hostco", accounts.LevelReseller, 999},
	}
	before := fixture.stored()
	for _, stranger := range strangers {
		actor := fixture.account(stranger.username)
		what := stranger.username + " at " + string(stranger.level) + " level"
		_, err := fixture.service.TicketToAnswer(ctx, actor, stranger.level, stranger.number, true)
		wantNotAllowed(t, what+" opens a ticket of another side", err)
		err = fixture.service.Answer(ctx, actor, stranger.level, stranger.number, "An answer.", StatusClosed)
		wantNotAllowed(t, what+" answers a ticket of another side", err)
		err = fixture.service.SetStatus(ctx, actor, stranger.level, stranger.number, StatusClosed)
		wantNotAllowed(t, what+" closes a ticket of another side", err)
	}
	for _, sender := range []string{"bobby", "hostco", "boss"} {
		_, err := fixture.service.OwnTicket(ctx, fixture.account(sender), ofAlice, true)
		wantNotAllowed(t, sender+" opens the ticket of alice as its own", err)
		wantNotAllowed(t, sender+" replies to the ticket of alice as its own", fixture.service.Reply(ctx, fixture.account(sender), ofAlice, "A reply."))
	}
	if fixture.stored() != before {
		t.Error("a refused request stored something")
	}
	if closed, _ := fixture.service.OwnTickets(ctx, fixture.account("alice"), true); len(closed) != 0 {
		t.Errorf("a refused request closed the ticket of alice: %+v", closed)
	}
}

// Rule: the sender replies while the ticket is open; the side above replies with the status to
// leave it in, or sets the status without a reply; a closed ticket takes replies from above only.
func TestATicketFromBothSides(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	alice, hostco := fixture.account("alice"), fixture.account("hostco")
	number := fixture.createTicket("alice")

	if err := fixture.service.Reply(ctx, alice, number, "One more thing."); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "Done.", StatusClosed); err != nil {
		t.Fatal(err)
	}
	wantFieldError(t, "a reply to a closed ticket", fixture.service.Reply(ctx, alice, number, "Thanks."), FieldMessage)

	open, _ := fixture.service.OwnTickets(ctx, alice, false)
	closed, _ := fixture.service.OwnTickets(ctx, alice, true)
	if len(open) != 0 || len(closed) != 1 || closed[0].Replies != 2 || closed[0].IsOpen {
		t.Errorf("alice has the open tickets %+v and the closed ones %+v, want one closed with 2 replies", open, closed)
	}
	if toAnswer, _ := fixture.service.TicketsToAnswer(ctx, hostco, accounts.LevelReseller, true); len(toAnswer) != 1 || toAnswer[0].Sender != "alice" {
		t.Errorf("the closed tickets hostco answers are %+v, want the one of alice", toAnswer)
	}

	// From above a closed ticket still takes a reply, and the reply says what the status becomes.
	if err := fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "One more question.", StatusOpen); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Reply(ctx, alice, number, "Thanks."); err != nil {
		t.Errorf("a reply after the ticket was opened again: %v", err)
	}
	if err := fixture.service.SetStatus(ctx, hostco, accounts.LevelReseller, number, StatusClosed); err != nil {
		t.Fatal(err)
	}
	ticket, err := fixture.service.OwnTicket(ctx, alice, number, true)
	if err != nil {
		t.Fatal(err)
	}
	var authors, texts []string
	for _, entry := range ticket.Entries {
		authors = append(authors, entry.Author)
		texts = append(texts, entry.Text)
	}
	wantAuthors := []string{"alice", "alice", "hostco", "hostco", "alice"}
	wantTexts := []string{draft.Text, "One more thing.", "Done.", "One more question.", "Thanks."}
	if ticket.IsOpen || !slices.Equal(authors, wantAuthors) || !slices.Equal(texts, wantTexts) {
		t.Errorf("the ticket is open: %v, by %v with %v", ticket.IsOpen, authors, texts)
	}
	if ticket.Subject != draft.Subject || ticket.Priority != PriorityMedium || ticket.Sender != "alice" {
		t.Errorf("the ticket is %+v", ticket)
	}

	before := fixture.stored()
	refused := []struct {
		why   string
		err   error
		field string
	}{
		{"a status the panel does not have", fixture.service.SetStatus(ctx, hostco, accounts.LevelReseller, number, "pending"), FieldStatus},
		{"an answer without a status", fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "An answer.", ""), FieldStatus},
		{"an answer without a text", fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "", StatusOpen), FieldMessage},
		{"an answer with a tab", fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "a\tb", StatusOpen), FieldMessage},
	}
	for _, test := range refused {
		wantFieldError(t, test.why, test.err, test.field)
	}
	if again, _ := fixture.service.OwnTicket(ctx, alice, number, true); fixture.stored() != before || again.IsOpen {
		t.Error("a refused answer changed the ticket")
	}
}

// Any admin answers the ticket of a reseller, and each sees what the other wrote.
func TestTheAdminsAnswerTogether(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	number := fixture.createTicket("webhaus")
	if err := fixture.service.Answer(ctx, fixture.account("boss"), accounts.LevelAdmin, number, "From boss.", StatusOpen); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Answer(ctx, fixture.account("second"), accounts.LevelAdmin, number, "From second.", StatusClosed); err != nil {
		t.Fatal(err)
	}
	ticket, err := fixture.service.TicketToAnswer(ctx, fixture.account("boss"), accounts.LevelAdmin, number, true)
	if err != nil || len(ticket.Entries) != 3 || ticket.Entries[2].Author != "second" || ticket.IsOpen {
		t.Errorf("boss sees the ticket as %+v, %v", ticket, err)
	}
}

// Rule: a sender has at most 20 open tickets.
func TestTwentyOpenTickets(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	alice := fixture.account("alice")
	const atOnce = 30
	results := make(chan error, atOnce)
	for range atOnce {
		go func() {
			_, err := fixture.service.CreateTicket(ctx, alice, draft)
			results <- err
		}()
	}
	var taken int
	for range atOnce {
		if err := <-results; err == nil {
			taken++
		} else {
			wantFieldError(t, "a ticket over the limit", err, "")
		}
	}
	if taken != MaxOpenTickets || fixture.rows("messages") != MaxOpenTickets {
		t.Fatalf("%d tickets were taken and %d are stored, want %d", taken, fixture.rows("messages"), MaxOpenTickets)
	}
	// Another sender has a count of its own, and a closed ticket makes room.
	fixture.createTicket("bobby")
	if err := fixture.service.SetStatus(ctx, fixture.account("hostco"), accounts.LevelReseller, 1, StatusClosed); err != nil {
		t.Fatal(err)
	}
	fixture.createTicket("alice")
}

// Rule: a ticket has at most 200 entries.
func TestTwoHundredEntries(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	alice, hostco := fixture.account("alice"), fixture.account("hostco")
	number := fixture.createTicket("alice")
	for range MaxEntries - 1 {
		if err := fixture.service.Reply(ctx, alice, number, "One more."); err != nil {
			t.Fatal(err)
		}
	}
	before := fixture.stored()
	wantFieldError(t, "entry 201 from the sender", fixture.service.Reply(ctx, alice, number, "One too many."), FieldMessage)
	err := fixture.service.Answer(ctx, hostco, accounts.LevelReseller, number, "One too many.", StatusClosed)
	wantFieldError(t, "entry 201 from above", err, FieldMessage)
	if fixture.stored() != before || fixture.rows("message_entries") != MaxEntries {
		t.Errorf("%d entries are stored, want %d", fixture.rows("message_entries"), MaxEntries)
	}
	// A full ticket can still be closed.
	if err := fixture.service.SetStatus(ctx, hostco, accounts.LevelReseller, number, StatusClosed); err != nil {
		t.Errorf("closing a full ticket: %v", err)
	}
}
