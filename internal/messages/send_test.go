package messages

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
)

// Rule: at Admin level an admin writes to any finished account but itself, at Reseller level an
// admin or reseller to users it created. One name outside that refuses the whole request.
func TestWhoMaySendToWhom(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	tests := []struct {
		sender     string
		level      accounts.Level
		recipients []string
		isAllowed  bool
	}{
		{"boss", accounts.LevelAdmin, []string{"second", "hostco", "webhaus", "alice", "bobby", "carol"}, true},
		{"boss", accounts.LevelAdmin, []string{"boss"}, false},
		{"boss", accounts.LevelAdmin, []string{"hostco", "boss"}, false},
		{"boss", accounts.LevelAdmin, []string{"half"}, false},
		{"boss", accounts.LevelAdmin, []string{"hostco", "nosuch"}, false},
		{"boss", accounts.LevelReseller, []string{"carol"}, true},
		{"boss", accounts.LevelReseller, []string{"alice"}, false},
		{"boss", accounts.LevelReseller, []string{"hostco"}, false},
		{"boss", accounts.LevelUser, []string{"carol"}, false},
		{"hostco", accounts.LevelReseller, []string{"alice"}, true},
		{"hostco", accounts.LevelReseller, []string{"alice", "bobby"}, false},
		{"hostco", accounts.LevelReseller, []string{"half"}, false},
		{"hostco", accounts.LevelReseller, []string{"webhaus"}, false},
		{"hostco", accounts.LevelReseller, []string{"boss"}, false},
		{"hostco", accounts.LevelAdmin, []string{"alice"}, false},
		{"alice", accounts.LevelUser, []string{"bobby"}, false},
		{"alice", accounts.LevelReseller, []string{"bobby"}, false},
		{"alice", accounts.LevelAdmin, []string{"hostco"}, false},
	}
	for _, test := range tests {
		before := fixture.stored()
		err := fixture.service.Send(ctx, fixture.account(test.sender), test.level, test.recipients, draft)
		what := test.sender + " at " + string(test.level) + " level to " + strings.Join(test.recipients, ", ")
		if test.isAllowed {
			if err != nil {
				t.Errorf("%s: %v", what, err)
			}
			continue
		}
		wantNotAllowed(t, what, err)
		if fixture.stored() != before {
			t.Errorf("%s was refused, but something was stored", what)
		}
	}
}

// Rule: a message is stored once, with one copy per recipient, who sees its number, subject,
// sender and moment. The sender's name is stored as text.
func TestMessageIsStoredOnceWithACopyEach(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	// A name ticked twice gets one copy.
	fixture.send("boss", accounts.LevelAdmin, "hostco", "alice", "hostco")
	if got, want := fixture.stored(), [3]int{1, 1, 2}; got != want {
		t.Fatalf("stored %v, want %v: one message, one text, two copies", got, want)
	}
	for _, recipient := range []string{"hostco", "alice"} {
		received, err := fixture.service.Received(ctx, fixture.account(recipient))
		if err != nil {
			t.Fatal(err)
		}
		want := Received{Number: 1, Subject: draft.Subject, Sender: "boss", Sent: time.Unix(fixture.clock.Now().Unix(), 0)}
		if len(received) != 1 || received[0] != want {
			t.Errorf("%s has %+v, want %+v", recipient, received, want)
		}
	}
	if received, _ := fixture.service.Received(ctx, fixture.account("webhaus")); len(received) != 0 {
		t.Errorf("webhaus, to whom nothing was sent, has %+v", received)
	}
	if sent, _ := fixture.service.Received(ctx, fixture.account("boss")); len(sent) != 0 {
		t.Errorf("the sender keeps a list of what it sent: %+v", sent)
	}
}

func TestMessagesAreListedNewestFirst(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	for range 3 {
		fixture.send("hostco", accounts.LevelReseller, "alice")
	}
	received, err := fixture.service.Received(context.Background(), fixture.account("alice"))
	if err != nil || len(received) != 3 {
		t.Fatalf("alice has %+v, %v", received, err)
	}
	if received[0].Number != 3 || received[2].Number != 1 {
		t.Errorf("the numbers come as %d, %d, %d, want 3, 2, 1", received[0].Number, received[1].Number, received[2].Number)
	}
}

func TestSendingToNobodyIsRefused(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	err := fixture.service.Send(context.Background(), fixture.account("webhaus"), accounts.LevelReseller, nil, draft)
	wantFieldError(t, "a message to nobody", err, "")
	if fixture.rows("messages") != 0 {
		t.Error("a message to nobody was stored")
	}
}

// Rule: a subject is 1 to 200 characters on one line, a message 1 to 5000 on several, and the
// priority low, medium or high and nothing else, not given included. A refused draft stores nothing.
func TestDraftRules(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	boss := fixture.account("boss")
	tests := []struct {
		why   string
		draft Draft
		// field is the field the refusal belongs under; "ok" means the draft is taken.
		field string
	}{
		{"a subject and a text", Draft{Priority: "medium", Subject: "s", Text: "t"}, "ok"},
		{"no subject", Draft{Priority: "medium", Text: "t"}, FieldSubject},
		{"a subject of spaces", Draft{Priority: "medium", Subject: "  ", Text: "t"}, FieldSubject},
		{"a subject of 200 characters", Draft{Priority: "medium", Subject: strings.Repeat("é", 200), Text: "t"}, "ok"},
		{"a subject of 201 characters", Draft{Priority: "medium", Subject: strings.Repeat("é", 201), Text: "t"}, FieldSubject},
		{"a subject of two lines", Draft{Priority: "medium", Subject: "one\ntwo", Text: "t"}, FieldSubject},
		{"no text", Draft{Priority: "medium", Subject: "s"}, FieldMessage},
		{"a text of 5000 characters", Draft{Priority: "medium", Subject: "s", Text: strings.Repeat("é", 5000)}, "ok"},
		{"a text of 5001 characters", Draft{Priority: "medium", Subject: "s", Text: strings.Repeat("é", 5001)}, FieldMessage},
		{"a text with a tab", Draft{Priority: "medium", Subject: "s", Text: "one\ttwo"}, FieldMessage},
		{"a text of several lines", Draft{Priority: "medium", Subject: "s", Text: "one\r\ntwo\nthree"}, "ok"},
		{"the priority low", Draft{Priority: "low", Subject: "s", Text: "t"}, "ok"},
		{"the priority high", Draft{Priority: "high", Subject: "s", Text: "t"}, "ok"},
		{"a priority the panel does not have", Draft{Priority: "urgent", Subject: "s", Text: "t"}, FieldPriority},
		{"a priority in capitals", Draft{Priority: "High", Subject: "s", Text: "t"}, FieldPriority},
		{"an empty priority", Draft{Priority: "", Subject: "s", Text: "t"}, FieldPriority},
	}
	for _, test := range tests {
		before := fixture.stored()
		err := fixture.service.Send(ctx, boss, accounts.LevelAdmin, []string{"hostco"}, test.draft)
		if test.field == "ok" {
			if err != nil {
				t.Errorf("%s: %v", test.why, err)
			}
			continue
		}
		wantFieldError(t, test.why, err, test.field)
		if fixture.stored() != before {
			t.Errorf("%s was refused, but something was stored", test.why)
		}
	}

	var priority, text string
	fixture.database.QueryRow("SELECT priority FROM messages WHERE number = 1").Scan(&priority)
	if priority != string(PriorityMedium) {
		t.Errorf("a draft of medium priority was stored with %q", priority)
	}
	fixture.database.QueryRow("SELECT text FROM message_entries WHERE text LIKE 'one%'").Scan(&text)
	if text != "one\ntwo\nthree" {
		t.Errorf("the text of several lines was stored as %q, want line feeds", text)
	}
}

// Rule: a sender has at most 100 messages of the last 24 hours in the database, whatever the
// number of recipients; the next one is refused and stores nothing. Welcome messages and
// tickets are not counted.
func TestHundredMessagesADay(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	hostco, alice := fixture.account("hostco"), fixture.account("alice")
	if err := fixture.service.SendWelcome(ctx, hostco, alice, "Welcome", "Your account is ready."); err != nil {
		t.Fatal(err)
	}
	fixture.createTicket("hostco")
	for range MaxMessagesADay - 1 {
		fixture.send("hostco", accounts.LevelReseller, "alice")
	}
	fixture.clock.advance(23 * time.Hour)
	fixture.send("hostco", accounts.LevelReseller, "alice")

	before := fixture.stored()
	err := fixture.service.Send(ctx, hostco, accounts.LevelReseller, []string{"alice"}, draft)
	if !errors.Is(err, ErrTooMany) {
		t.Fatalf("message 101 of one day: %v, want ErrTooMany", err)
	}
	if fixture.stored() != before {
		t.Error("message 101 was refused, but something was stored")
	}
	if err := fixture.service.SendWelcome(ctx, hostco, alice, "Welcome", "Your account is ready."); err != nil {
		t.Errorf("a welcome message after 100 messages: %v", err)
	}
	// Another sender has a count of its own.
	fixture.send("boss", accounts.LevelAdmin, "alice")

	// An hour later the first 99 are older than a day.
	fixture.clock.advance(2 * time.Hour)
	fixture.send("hostco", accounts.LevelReseller, "alice")
}

// Fifty requests at once from a sender that has 90 messages: exactly ten more are stored.
func TestTheDailyLimitHoldsForRequestsAtOnce(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	const already, atOnce = 90, 50
	for range already {
		fixture.send("hostco", accounts.LevelReseller, "alice")
	}
	hostco := fixture.account("hostco")
	results := make(chan error, atOnce)
	for range atOnce {
		go func() {
			results <- fixture.service.Send(context.Background(), hostco, accounts.LevelReseller, []string{"alice"}, draft)
		}()
	}
	var taken int
	for range atOnce {
		switch err := <-results; {
		case err == nil:
			taken++
		case !errors.Is(err, ErrTooMany):
			t.Errorf("a message was refused with %v, want ErrTooMany", err)
		}
	}
	if taken != MaxMessagesADay-already || fixture.rows("messages") != MaxMessagesADay {
		t.Errorf("%d of %d were taken and %d are stored, want %d and %d", taken, atOnce, fixture.rows("messages"), MaxMessagesADay-already, MaxMessagesADay)
	}
}

// Rule: messages and tickets share one counter that never gives a number twice.
func TestNumbersAreNeverGivenTwice(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	ctx := context.Background()
	fixture.send("hostco", accounts.LevelReseller, "alice")
	if number := fixture.createTicket("alice"); number != 2 {
		t.Fatalf("the ticket after message 1 got number %d, want 2", number)
	}
	if err := fixture.service.DeleteReceived(ctx, fixture.account("alice"), []int64{1}); err != nil {
		t.Fatal(err)
	}
	fixture.deleteAccount("alice")
	if fixture.rows("messages") != 0 {
		t.Fatal("the message and the ticket are still stored")
	}
	fixture.send("webhaus", accounts.LevelReseller, "bobby")
	if number := fixture.newestNumber(); number != 3 {
		t.Errorf("the message after two deleted numbers got number %d, want 3", number)
	}
}
