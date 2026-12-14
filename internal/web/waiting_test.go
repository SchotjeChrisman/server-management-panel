package web

import (
	"net/http"
	"testing"
)

func TestWaitingText(t *testing.T) {
	for count, want := range map[int]string{0: "0 messages waiting", 1: "1 message waiting", 2: "2 messages waiting", 120: "120 messages waiting"} {
		if got := waitingText(count); got != want {
			t.Errorf("waitingText(%d) = %q, want %q", count, got, want)
		}
	}
}

// Rule: the top bar of every page counts what waits for the account, as a link to the Message
// system of its highest level.
func TestTopBarCountsWhatWaits(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asAlice := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("alice")

	for _, path := range []string{"/user", "/user/password", "/user/messages"} {
		wantAll(t, asAlice.get(path).Body.String(), waitingLink("/user/messages", "0 messages waiting"))
	}
	// Whatever level the page is of, the link leads to the account's own Message system.
	for _, path := range []string{"/admin", "/reseller", "/user", "/admin/resellers"} {
		html := asBoss.get(path).Body.String()
		wantAll(t, html, waitingLink("/admin/messages", "0 messages waiting"))
		wantNone(t, html, `href="/reseller/messages"`, `href="/user/messages"`)
	}
	wantAll(t, asHostco.get("/user").Body.String(), waitingLink("/reseller/messages", "0 messages waiting"))

	wantRedirect(t, asHostco.post("/reseller/users/message/send", messageTo("Maintenance", "alice")), "/reseller/users?notice=message-sent")
	wantAll(t, asAlice.get("/user").Body.String(), waitingLink("/user/messages", "1 message waiting"))
	wantRedirect(t, asBoss.post("/admin/users/message/send", messageTo("New prices", "alice", "bobby")), "/admin/users?notice=message-sent")
	wantAll(t, asAlice.get("/user/messages").Body.String(), waitingLink("/user/messages", "2 messages waiting"))

	// The page that opens a message no longer counts it.
	opened := asAlice.get("/user/messages/1")
	wantStatus(t, opened, http.StatusOK)
	wantAll(t, opened.Body.String(), waitingLink("/user/messages", "1 message waiting"))
	wantWaiting(t, panel, "bobby", 1)

	// A ticket waits for whoever answers it until that side has seen it, and an answer waits
	// for the sender.
	wantRedirect(t, asAlice.post("/user/messages/create", draftFields("Mail is broken", "Nothing arrives.")), "/user/messages?notice=ticket-created")
	wantAll(t, asHostco.get("/reseller").Body.String(), waitingLink("/reseller/messages", "1 message waiting"))
	wantWaiting(t, panel, "boss", 0)
	wantStatus(t, asHostco.get("/reseller/support/3"), http.StatusOK)
	wantWaiting(t, panel, "hostco", 0)
	wantWaiting(t, panel, "alice", 1)
	wantRedirect(t, asHostco.post("/reseller/support/3/reply", answerFields("Try again now.", "open")), "/reseller/support/3?notice=reply-saved")
	wantWaiting(t, panel, "alice", 2)
	wantStatus(t, asAlice.get("/user/messages/3"), http.StatusOK)
	wantWaiting(t, panel, "alice", 1)
}

// Rule: somebody who works in another's session leaves its messages unread and its tickets unseen.
func TestWorkingInAnotherSessionLeavesMessagesWaiting(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asHostco, asAlice := panel.visitorAs("hostco"), panel.visitorAs("alice")

	wantRedirect(t, asHostco.post("/reseller/users/message/send", messageTo("Maintenance", "alice")), "/reseller/users?notice=message-sent")
	wantRedirect(t, asAlice.post("/user/messages/create", draftFields("Mail is broken", "Nothing arrives.")), "/user/messages?notice=ticket-created")
	wantRedirect(t, asHostco.post("/reseller/support/2/reply", answerFields("Try again now.", "open")), "/reseller/support/2?notice=reply-saved")
	wantRedirect(t, asAlice.post("/user/messages/create", draftFields("And the site is slow", "Since Monday.")), "/user/messages?notice=ticket-created")
	wantWaiting(t, panel, "alice", 2)
	wantWaiting(t, panel, "hostco", 1)

	inAlice := panel.visitorAs("hostco")
	wantRedirect(t, inAlice.post("/reseller/users/alice/sign-in-as", nil), "/")
	for _, path := range []string{"/user/messages/1", "/user/messages/2"} {
		opened := inAlice.get(path)
		wantStatus(t, opened, http.StatusOK)
		wantAll(t, opened.Body.String(), waitingLink("/user/messages", "2 messages waiting"))
	}
	wantWaiting(t, panel, "alice", 2)

	inHostco := panel.visitorAs("boss")
	wantRedirect(t, inHostco.post("/admin/resellers/hostco/sign-in-as", nil), "/")
	wantStatus(t, inHostco.get("/reseller/support/3"), http.StatusOK)
	wantWaiting(t, panel, "hostco", 1)

	// The accounts themselves do mark what they open.
	asAlice.get("/user/messages/1")
	asAlice.get("/user/messages/2")
	asHostco.get("/reseller/support/3")
	wantWaiting(t, panel, "alice", 0)
	wantWaiting(t, panel, "hostco", 0)
}
