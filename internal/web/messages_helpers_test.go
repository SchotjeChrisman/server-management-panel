package web

import (
	"context"
	"net/url"
	"testing"
)

// draftFields is the form of a message or a ticket, filled in so that the panel takes it.
func draftFields(subject, text string) url.Values {
	return url.Values{"priority": {"medium"}, "subject": {subject}, "message": {text}}
}

// messageTo is the form of "Send a message" to the ticked accounts.
func messageTo(subject string, usernames ...string) url.Values {
	fields := draftFields(subject, "The server restarts at 02:00.")
	fields["ticked"] = usernames
	return fields
}

// replyFields is the form under a ticket as its sender posts it.
func replyFields(text string) url.Values {
	return url.Values{"message": {text}}
}

// answerFields is the form under a ticket as the side that answers it posts it: the text, and
// the status the ticket is left in.
func answerFields(text, status string) url.Values {
	return url.Values{"message": {text}, "status": {status}}
}

// waiting is how many messages and tickets wait for an account.
func (panel *testPanel) waiting(username string) int {
	panel.t.Helper()
	waiting, err := panel.messages.Waiting(context.Background(), panel.account(username))
	if err != nil {
		panel.t.Fatal(err)
	}
	return waiting
}

// waitingLink is how the top bar writes its count, as a link to a Message system.
func waitingLink(messageSystem, text string) string {
	return `<a class="pf-v6-c-button pf-m-link" href="` + messageSystem + `">
                  <span class="pf-v6-c-button__text">` + text + `</span>`
}

// formErrorMark is how a form writes an error that is under none of its fields.
const formErrorMark = `<div class="pf-v6-c-alert pf-m-danger pf-m-inline">`

// entryBy is how a page heads one text of a ticket or a message with who wrote it.
func entryBy(author string) string {
	return `<strong>` + author + `</strong>`
}

// wantWaiting wants the count of an account to be this.
func wantWaiting(t *testing.T, panel *testPanel, username string, want int) {
	t.Helper()
	if got := panel.waiting(username); got != want {
		t.Errorf("%d messages wait for %s, want %d", got, username, want)
	}
}
