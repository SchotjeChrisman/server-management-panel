package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/apitokens"
	"serverpanel/internal/messages"
)

func TestMessagesGoDownAndTicketsGoUp(t *testing.T) {
	fixture := newFixture(t)
	boss := bearer(fixture.writeToken)
	hostco := bearer(fixture.createToken("hostco", "Script", apitokens.CanEverything))

	sent := fixture.send("POST", "/api/v1/admin/resellers/messages", boss, `{"to":["hostco"],"priority":"high","subject":"Maintenance","message":"At 02:00."}`)
	if sent.Code != http.StatusNoContent {
		t.Fatalf("sending: %d %s", sent.Code, sent.Body)
	}
	// The list of resellers writes to resellers only.
	wantError(t, "an admin under resellers", fixture.send("POST", "/api/v1/admin/resellers/messages", boss, `{"to":["second"],"priority":"low","subject":"S","message":"T"}`), http.StatusForbidden)
	wantFieldError(t, fixture.send("POST", "/api/v1/admin/resellers/messages", boss, `{"to":["hostco"],"priority":"urgent","subject":"S","message":"T"}`), "priority")

	received := decode[MessageList](t, fixture.call("GET", "/api/v1/messages", hostco))
	if len(received.Messages) != 1 || received.Messages[0].Subject != "Maintenance" || received.Messages[0].Text != "" {
		t.Fatalf("hostco received %+v", received)
	}
	one := fmt.Sprintf("/api/v1/messages/%d", received.Messages[0].Number)
	// A read token and HEAD change nothing: the message still waits.
	hostcoReads := bearer(fixture.createToken("hostco", "Monitoring", apitokens.CanRead))
	fixture.call("GET", one, hostcoReads)
	fixture.call("HEAD", one, hostco)
	hostcoAccount, _, err := fixture.store.Account(context.Background(), "hostco")
	if err != nil {
		t.Fatal(err)
	}
	waitingFor := messages.New(fixture.database, fixture.store, func() time.Time { return testNow })
	if waiting, err := waitingFor.Waiting(context.Background(), hostcoAccount); err != nil || waiting != 1 {
		t.Errorf("after a read token and HEAD opened it, %d messages wait for hostco (%v), want 1", waiting, err)
	}
	if opened := decode[Message](t, fixture.call("GET", one, hostco)); opened.Text != "At 02:00." || opened.Sender != "boss" {
		t.Errorf("opened %+v", opened)
	}
	wantError(t, "a message of another", fixture.call("GET", one, boss), http.StatusForbidden)
	if answer := fixture.call("DELETE", one, hostco); answer.Code != http.StatusNoContent {
		t.Errorf("deleting: %d %s", answer.Code, answer.Body)
	}
	wantError(t, "a message deleted", fixture.call("DELETE", one, hostco), http.StatusForbidden)
	wantError(t, "no number", fixture.call("GET", "/api/v1/messages/x1", hostco), http.StatusForbidden)

	ticket := decodeAt[Ticket](t, fixture.send("POST", "/api/v1/tickets", hostco, `{"priority":"medium","subject":"Mail","message":"Mail is down."}`), http.StatusCreated)
	if !ticket.IsOpen || ticket.Sender != "hostco" || len(ticket.Entries) != 1 {
		t.Errorf("created %+v", ticket)
	}
	wantError(t, "an admin has nobody above", fixture.send("POST", "/api/v1/tickets", boss, `{"priority":"medium","subject":"S","message":"T"}`), http.StatusForbidden)
	toAnswer := fmt.Sprintf("/api/v1/admin/support/tickets/%d", ticket.Number)
	if listed := decode[TicketList](t, fixture.call("GET", "/api/v1/admin/support/tickets", boss)); len(listed.Tickets) != 1 || listed.Tickets[0].Entries != nil {
		t.Errorf("the tickets to answer are %+v", listed)
	}
	answered := decodeAt[Ticket](t, fixture.send("POST", toAnswer+"/replies", boss, `{"message":"Fixed.","status":"closed"}`), http.StatusCreated)
	if answered.IsOpen || answered.Replies != 1 {
		t.Errorf("answered %+v", answered)
	}
	if closed := decode[TicketList](t, fixture.call("GET", "/api/v1/tickets?closed=true", hostco)); len(closed.Tickets) != 1 {
		t.Errorf("the closed tickets of hostco are %+v", closed)
	}
	wantFieldError(t, fixture.send("POST", fmt.Sprintf("/api/v1/tickets/%d/replies", ticket.Number), hostco, `{"message":"Still down."}`), "message")
	if reopened := decode[Ticket](t, fixture.send("PATCH", toAnswer, boss, `{"status":"open"}`)); !reopened.IsOpen {
		t.Errorf("reopened %+v", reopened)
	}
	wantError(t, "the sender's ticket at Admin level", fixture.call("GET", toAnswer, hostco), http.StatusForbidden)

	var got []string
	for _, entry := range fixture.entries() {
		got = append(got, entry.What)
	}
	want := fmt.Sprintf("Set the status of ticket %[1]d|Answer ticket %[1]d|Create a ticket|Delete message %d|Send a message to resellers", ticket.Number, received.Messages[0].Number)
	if joined := strings.Join(got, "|"); joined != want {
		t.Errorf("Activity holds %s, want %s", joined, want)
	}
}

func TestMessageCopiesAndTicketOptions(t *testing.T) {
	fixture := newFixture(t)
	boss := bearer(fixture.writeToken)
	saved := decode[MessageCopies](t, fixture.send("PUT", "/api/v1/account/message-copies", boss, `{"copy_enabled":true,"copy_address":"copies@example.com"}`))
	if !saved.IsOn || saved.Address != "copies@example.com" {
		t.Errorf("saved %+v", saved)
	}
	wantFieldError(t, fixture.send("PUT", "/api/v1/account/message-copies", boss, `{"copy_enabled":true,"copy_address":""}`), "copy_address")
	options := decode[SupportOptions](t, fixture.send("PUT", "/api/v1/admin/support/options", boss, `{"tickets_enabled":false,"text_when_off":"Call us.","copy_enabled":false,"copy_address":"copies@example.com"}`))
	if options.TicketsEnabled || options.TextWhenOff != "Call us." || options.CopyEnabled {
		t.Errorf("the options are %+v", options)
	}
	hostco := bearer(fixture.createToken("hostco", "Script", apitokens.CanEverything))
	if above := decode[SupportAbove](t, fixture.call("GET", "/api/v1/support", hostco)); above.TicketsEnabled || above.TextWhenOff != "Call us." {
		t.Errorf("hostco sees %+v above it", above)
	}
	wantFieldError(t, fixture.send("POST", "/api/v1/tickets", hostco, `{"priority":"medium","subject":"S","message":"T"}`), "")
}
