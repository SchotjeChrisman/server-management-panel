package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/messages"
)

// Rule: "Send a message" of a list opens the form for the ticked rows, and the form sends one
// message to each of them.
func TestSendAMessageToTickedRows(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asWebhaus := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("webhaus")

	wantAll(t, asBoss.get("/admin/resellers").Body.String(), `form="ticked-rows" formaction="/admin/resellers/message"`, "Send a message")

	form := asBoss.post("/admin/resellers/message", url.Values{"ticked": {"hostco", "webhaus"}})
	wantStatus(t, form, http.StatusOK)
	wantAll(t, form.Body.String(), `<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Send a message</h1>`,
		`method="post" action="/admin/resellers/message/send"`,
		`<input type="hidden" name="ticked" value="hostco"><input type="hidden" name="ticked" value="webhaus">`,
		`name="to" value="Multiple resellers (the 2 ticked)" disabled`,
		`<option value="low">Low</option><option value="medium" selected>Medium</option><option value="high">High</option>`,
		`name="subject"`, `name="message" rows="8" required`, `href="/admin/resellers"`)
	// A row's menu ticks its one row, and a name ticked twice is written to once.
	one := asBoss.post("/admin/resellers/message", url.Values{"ticked": {"hostco", "hostco"}}).Body.String()
	wantAll(t, one, `name="to" value="hostco" disabled`)
	if strings.Count(one, `name="ticked"`) != 1 {
		t.Error("a name ticked twice is in the form twice")
	}

	nothingTicked := asBoss.post("/admin/resellers/message", nil)
	wantStatus(t, nothingTicked, statusRefusedForm)
	wantAll(t, nothingTicked.Body.String(), failureMessageMark, "Tick the accounts to write to first.", `popovertarget="row-menu-webhaus"`)
	// The form is not shown for somebody the session may not write to.
	wantStatus(t, asBoss.post("/admin/resellers/message", url.Values{"ticked": {"hostco", "boss"}}), http.StatusForbidden)
	wantStatus(t, asHostco.post("/reseller/users/message", url.Values{"ticked": {"bobby"}}), http.StatusForbidden)

	sent := messageTo("Maintenance on 14 December", "hostco", "webhaus")
	sent.Set("priority", "high")
	wantRedirect(t, asBoss.post("/admin/resellers/message/send", sent), "/admin/resellers?notice=message-sent")
	for _, visitor := range []*visitor{asHostco, asWebhaus} {
		list := visitor.get("/reseller/messages").Body.String()
		wantAll(t, list, `<a href="/reseller/messages/1">Maintenance on 14 December</a>`, `data-label="From">boss</td>`, `data-label="Message">000000001</td>`)
		message := visitor.get("/reseller/messages/1").Body.String()
		wantAll(t, message, `id="page-title">Maintenance on 14 December</h1>`, entryBy("boss"), "The server restarts at 02:00.")
		// A message is not a ticket: there is nothing to reply to.
		wantNone(t, message, "Reply to ticket", "/reply", "<textarea")
	}
	wantWaiting(t, panel, "boss", 0)
}

// Rule: the subject is 1 to 200 characters on one line, the text 1 to 5000, and the priority
// one of three; a form that breaks this comes back with what was typed and sends nothing.
func TestMessageFormWithAFieldWrong(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asAlice := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("alice")
	good := messageTo("Maintenance", "hostco")
	withoutPriority := with(good, "priority", "")
	withoutPriority.Del("priority")
	wrong := []wrongField{
		{"no subject", with(good, "subject", ""), "subject"},
		{"a subject of blanks", with(good, "subject", "   "), "subject"},
		{"a subject of 201 characters", with(good, "subject", strings.Repeat("é", 201)), "subject"},
		{"a subject of two lines", with(good, "subject", "one\ntwo"), "subject"},
		{"no text", with(good, "message", ""), "message"},
		{"a text of 5001 characters", with(good, "message", strings.Repeat("é", 5001)), "message"},
		{"a text with a control character", with(good, "message", "a\x00b"), "message"},
		{"a priority that is none", with(good, "priority", "urgent"), "priority"},
		{"an empty priority", with(good, "priority", ""), "priority"},
		{"no priority", withoutPriority, "priority"},
	}
	wantEachRefused(t, panel, asBoss, "/admin/resellers/message/send", wrong)
	wantEachRefused(t, panel, asHostco, "/reseller/message-all-users", wrong)
	wantEachRefused(t, panel, asHostco, "/reseller/contact-admin", wrong)
	wantEachRefused(t, panel, asAlice, "/user/messages/create", wrong)

	again := asBoss.post("/admin/resellers/message/send", with(with(good, "subject", ""), "priority", "low")).Body.String()
	wantAll(t, again, `<input type="hidden" name="ticked" value="hostco">`, `<option value="low" selected>Low</option>`, "The server restarts at 02:00.", `name="to" value="hostco" disabled`)

	// The longest subject and text there may be are taken.
	longest := with(with(good, "subject", strings.Repeat("é", 200)), "message", strings.Repeat("é", 5000))
	wantRedirect(t, asBoss.post("/admin/resellers/message/send", longest), "/admin/resellers?notice=message-sent")
	// A form without its ticks has nobody to go to.
	wantStatus(t, asBoss.post("/admin/resellers/message/send", messageTo("Nobody")), statusRefusedForm)
}

// Rule: an account sends at most 100 messages in 24 hours; the next one is answered 429.
func TestTheHundredAndFirstMessageIsRefused(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	asBoss, asSecond := panel.visitorAs("boss"), panel.visitorAs("second")

	for range messages.MaxMessagesADay {
		wantRedirect(t, asBoss.post("/admin/resellers/message/send", messageTo("Maintenance", "hostco", "webhaus")), "/admin/resellers?notice=message-sent")
	}
	before := panel.state()
	refused := asBoss.post("/admin/resellers/message/send", messageTo("One more", "hostco"))
	wantStatus(t, refused, http.StatusTooManyRequests)
	wantAll(t, refused.Body.String(), formErrorMark, "You have sent 100 messages in the last 24 hours.", `value="One more"`)
	wantStatus(t, asBoss.post("/reseller/message-all-users", draftFields("One more", "To carol.")), http.StatusTooManyRequests)
	if panel.state() != before {
		t.Error("a message over the limit was stored")
	}
	// The limit is each account's own, and a day later the account sends again.
	wantRedirect(t, asSecond.post("/admin/resellers/message/send", messageTo("From second", "hostco")), "/admin/resellers?notice=message-sent")
	clock.advance(24*time.Hour + time.Second)
	wantRedirect(t, panel.visitorAs("boss").post("/admin/resellers/message/send", messageTo("A day later", "hostco")), "/admin/resellers?notice=message-sent")
}

// Rule: "Message all users" writes to every user the account created, and to nobody else.
func TestMessageAllUsers(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asHostco, asSecond := panel.visitorAs("hostco"), panel.visitorAs("second")
	wantStatus(t, asHostco.post("/reseller/users/create", accountFields("amber", userPackage)), http.StatusOK)

	form := asHostco.get("/reseller/message-all-users")
	wantStatus(t, form, http.StatusOK)
	wantAll(t, form.Body.String(), `id="page-title">Message all users</h1>`, `name="to" value="All users" disabled`, `method="post" action="/reseller/message-all-users"`)

	wantRedirect(t, asHostco.post("/reseller/message-all-users", draftFields("Maintenance", "At 02:00.")), "/reseller?notice=message-sent")
	// amber has its welcome message as well.
	wantWaiting(t, panel, "alice", 1)
	wantWaiting(t, panel, "amber", 2)
	for _, other := range []string{"bobby", "carol", "webhaus", "boss", "hostco"} {
		wantWaiting(t, panel, other, 0)
	}

	nobody := asSecond.post("/reseller/message-all-users", draftFields("Maintenance", "At 02:00."))
	wantStatus(t, nobody, statusRefusedForm)
	wantAll(t, nobody.Body.String(), formErrorMark, "There is nobody to send this to.")
}
