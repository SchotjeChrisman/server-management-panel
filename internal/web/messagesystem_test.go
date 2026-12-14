package web

import (
	"net/http"
	"net/url"
	"testing"
)

// Rule: the Message system lists the messages the account received, newest first, and
// "Delete selected" removes the account's own copies only.
func TestMessagesAreListedAndDeleted(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asWebhaus := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("webhaus")

	empty := asHostco.get("/reseller/messages").Body.String()
	wantAll(t, empty, `id="page-title">Message system</h1>`, "The top of every page counts the messages still waiting.",
		">Your tickets</h2>", `href="/reseller/contact-admin"`, `href="/reseller/messages?closed=1"`, "View closed tickets",
		">Messages</h2>", `form="ticked-rows" formaction="/reseller/messages/delete"`, "Delete selected",
		`method="post" action="/reseller/messages/copy-address"`, "E-mail a copy of all messages to")
	// Nobody is above an admin, so its Message system has no tickets.
	wantNone(t, asBoss.get("/admin/messages").Body.String(), "Your tickets", "Create a ticket", "closed=1")

	for _, subject := range []string{"First", "Second", "Third"} {
		wantRedirect(t, asBoss.post("/admin/resellers/message/send", messageTo(subject, "hostco", "webhaus")), "/admin/resellers?notice=message-sent")
	}
	list := asHostco.get("/reseller/messages").Body.String()
	wantInOrder(t, list, `<a href="/reseller/messages/3">Third</a>`, `<a href="/reseller/messages/2">Second</a>`, `<a href="/reseller/messages/1">First</a>`)
	wantAll(t, list, `type="checkbox" form="ticked-rows" name="ticked" value="2"`)

	// 9 is no message, "x" no number and nothing is done for either; 2 goes.
	wantRedirect(t, asHostco.post("/reseller/messages/delete", url.Values{"ticked": {"2", "9", "x"}}), "/reseller/messages?notice=messages-deleted")
	wantNone(t, asHostco.get("/reseller/messages").Body.String(), "Second")
	wantStatus(t, asHostco.get("/reseller/messages/2"), http.StatusForbidden)
	// The copy of webhaus is its own and stays.
	wantAll(t, asWebhaus.get("/reseller/messages").Body.String(), "First", "Second", "Third")
	wantStatus(t, asWebhaus.get("/reseller/messages/2"), http.StatusOK)

	// The page of a message deletes it the same way.
	wantAll(t, asWebhaus.get("/reseller/messages/3").Body.String(), `<form method="post" action="/reseller/messages/delete">
      <input type="hidden" name="ticked" value="3">`)
	wantRedirect(t, asWebhaus.post("/reseller/messages/delete", url.Values{"ticked": {"3"}}), "/reseller/messages?notice=messages-deleted")
	wantNone(t, asWebhaus.get("/reseller/messages").Body.String(), "Third")
	wantAll(t, asHostco.get("/reseller/messages").Body.String(), "Third")

	// Nothing ticked: nothing happened, so there is nothing to tell.
	wantRedirect(t, asHostco.post("/reseller/messages/delete", nil), "/reseller/messages")

	// A message goes with its last copy.
	wantRedirect(t, asHostco.post("/reseller/messages/delete", url.Values{"ticked": {"1", "3"}}), "/reseller/messages?notice=messages-deleted")
	wantRedirect(t, asWebhaus.post("/reseller/messages/delete", url.Values{"ticked": {"1", "2"}}), "/reseller/messages?notice=messages-deleted")
	if rows := panel.rowsOf("messages") + panel.rowsOf("message_entries") + panel.rowsOf("message_copies"); rows != "" {
		t.Errorf("after every copy was deleted the panel still holds:\n%s", rows)
	}
}

// Rule: the copy address is the account's own, and an address is needed when the tick is set.
func TestCopyAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asHostco, asAlice := panel.visitorAs("hostco"), panel.visitorAs("alice")
	const ticked = `id="field-copy_enabled" name="copy_enabled" checked`

	wantRedirect(t, asHostco.post("/reseller/messages/copy-address", url.Values{"copy_enabled": {"on"}, "copy_address": {"copies@example.com"}}), "/reseller/messages?notice=copy-address-saved")
	saved := asHostco.get("/reseller/messages").Body.String()
	wantAll(t, saved, ticked, `name="copy_address" value="copies@example.com"`)
	// The Ticket options card shows the same address.
	wantAll(t, asHostco.get("/reseller/support").Body.String(), ticked, `name="copy_address" value="copies@example.com"`)
	wantNone(t, asAlice.get("/user/messages").Body.String(), ticked, "copies@example.com")

	before := panel.state()
	for _, address := range []string{"", "no address", "@example.com", "two@example.com, three@example.com"} {
		refused := asHostco.post("/reseller/messages/copy-address", url.Values{"copy_enabled": {"on"}, "copy_address": {address}})
		wantStatus(t, refused, statusRefusedForm)
		wantAll(t, refused.Body.String(), fieldErrorMark("copy_address"), ">Messages</h2>")
	}
	if panel.state() != before {
		t.Error("a copy address that was refused changed what is stored")
	}

	// Without the tick the address is kept and not used.
	wantRedirect(t, asHostco.post("/reseller/messages/copy-address", url.Values{"copy_address": {"copies@example.com"}}), "/reseller/messages?notice=copy-address-saved")
	off := asHostco.get("/reseller/messages").Body.String()
	wantAll(t, off, `name="copy_address" value="copies@example.com"`)
	wantNone(t, off, ticked)
}

// Rule: a home page leads to the Message system of the account's highest level only, to Contact
// server admin for a reseller only, and to Support requests wherever tickets are answered.
func TestHomePagesLeadToMessagesAndSupport(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asAlice := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("alice")
	link := func(path, name string) string {
		return `<li class="pf-v6-l-grid__item"><a href="` + path + `">` + name + `</a>`
	}

	adminHome := asBoss.get("/admin").Body.String()
	wantInOrder(t, adminHome, "Activity and automation", link("/admin/messages", "Message system"), link("/admin/support", "Support requests"))
	resellerHomeOfAnAdmin := asBoss.get("/reseller").Body.String()
	wantInOrder(t, resellerHomeOfAnAdmin, ">Messages<", link("/reseller/message-all-users", "Message all users"), link("/reseller/support", "Support requests"))
	wantNone(t, resellerHomeOfAnAdmin, link("/reseller/contact-admin", "Contact server admin"), link("/reseller/messages", "Message system"))

	resellerHome := asHostco.get("/reseller").Body.String()
	wantInOrder(t, resellerHome, ">Messages<", link("/reseller/message-all-users", "Message all users"), link("/reseller/contact-admin", "Contact server admin"),
		link("/reseller/messages", "Message system"), link("/reseller/support", "Support requests"))

	wantAll(t, asAlice.get("/user").Body.String(), link("/user/messages", "Message system"))
	for _, visitor := range []*visitor{asBoss, asHostco} {
		wantNone(t, visitor.get("/user").Body.String(), link("/user/messages", "Message system"))
	}
}

// Whatever is typed into a message, a ticket, a reply or the ticket options comes out escaped
// on every page that shows it.
func TestTypedMarkupInMessagesComesOutEscaped(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asAlice := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("alice")

	wantRedirect(t, asHostco.post("/reseller/users/message/send", url.Values{"ticked": {"alice"}, "priority": {"low"}, "subject": {markup}, "message": {markup}}), "/reseller/users?notice=message-sent")
	wantRedirect(t, asAlice.post("/user/messages/create", draftFields(markup, markup)), "/user/messages?notice=ticket-created")
	wantRedirect(t, asHostco.post("/reseller/support/2/reply", answerFields(markup, "open")), "/reseller/support/2?notice=reply-saved")
	wantRedirect(t, asAlice.post("/user/messages/2/reply", replyFields(markup)), "/user/messages/2?notice=reply-saved")
	wantRedirect(t, asHostco.post("/reseller/contact-admin", draftFields(markup, markup)), "/reseller/messages?notice=ticket-created")
	wantRedirect(t, asHostco.post("/reseller/support/options", url.Values{"text_when_off": {markup}}), "/reseller/support?notice=ticket-options-saved")
	wantRedirect(t, asHostco.post("/reseller/users/welcome-message", url.Values{"subject": {markup}, "message": {markup}}), "/reseller/users/welcome-message?notice=welcome-message-saved")
	wantStatus(t, asHostco.post("/reseller/users/create", accountFields("newacc", userPackage)), http.StatusOK)

	pages := []struct {
		visitor *visitor
		path    string
	}{
		{asAlice, "/user/messages"}, {asAlice, "/user/messages/1"}, {asAlice, "/user/messages/2"}, {asAlice, "/user/messages/create"},
		{asHostco, "/reseller/support"}, {asHostco, "/reseller/support/2"}, {asHostco, "/reseller/messages"}, {asHostco, "/reseller/messages/3"},
		{asHostco, "/reseller/users/welcome-message"}, {asBoss, "/admin/support"}, {asBoss, "/admin/support/3"},
		{panel.visitorAs("newacc"), "/user/messages"}, {panel.visitorAs("newacc"), "/user/messages/4"},
	}
	for _, page := range pages {
		answer := page.visitor.get(page.path)
		wantStatus(t, answer, http.StatusOK)
		wantAll(t, answer.Body.String(), markupEscaped)
		wantNone(t, answer.Body.String(), markup, "<script>alert")
	}
	// A form that is refused shows what was typed, escaped as well.
	refused := []struct {
		visitor *visitor
		path    string
		fields  url.Values
	}{
		{asBoss, "/admin/resellers/message/send", url.Values{"ticked": {"hostco"}, "priority": {markup}, "subject": {markup}, "message": {markup}}},
		{asHostco, "/reseller/message-all-users", url.Values{"priority": {markup}, "subject": {markup}, "message": {markup}}},
		{asAlice, "/user/messages/copy-address", url.Values{"copy_enabled": {markup}, "copy_address": {markup}}},
		{asHostco, "/reseller/support/2/reply", answerFields(markup, markup)},
		{asHostco, "/reseller/support/2/status", url.Values{"status": {markup}}},
		{asHostco, "/reseller/support/options", url.Values{"text_when_off": {markup}, "copy_enabled": {"on"}, "copy_address": {markup}}},
		{asHostco, "/reseller/users/welcome-message", url.Values{"subject": {""}, "message": {markup}}},
	}
	for _, form := range refused {
		answer := form.visitor.post(form.path, form.fields)
		wantStatus(t, answer, statusRefusedForm)
		wantNone(t, answer.Body.String(), markup, "<script>alert")
	}
	wantStatus(t, asBoss.post("/admin/resellers/message", url.Values{"ticked": {markup}}), http.StatusForbidden)
}
