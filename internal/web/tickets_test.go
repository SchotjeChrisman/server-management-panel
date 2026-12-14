package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	openLabel   = `<span class="pf-v6-c-label__text">Open</span>`
	closedLabel = `<span class="pf-v6-c-label__text">Closed</span>`
	replyBox    = `<textarea id="field-message" name="message" rows="6" required>`
)

// Rule: a user's ticket goes to the account that created it, which answers it on Support
// requests of Reseller level; both sides read every entry, and nobody else any.
func TestTicketOfAUserIsAnsweredByItsCreator(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asWebhaus, asAlice := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("webhaus"), panel.visitorAs("alice")

	form := asAlice.get("/user/messages/create").Body.String()
	wantAll(t, form, `id="page-title">Create a ticket</h1>`, `name="to" value="Support" disabled`, `method="post" action="/user/messages/create"`, `href="/user/messages"`)
	ticket := draftFields("Mail is broken", "Nothing arrives.\nSince Monday.")
	ticket.Set("priority", "high")
	wantRedirect(t, asAlice.post("/user/messages/create", ticket), "/user/messages?notice=ticket-created")
	wantAll(t, asAlice.get("/user/messages").Body.String(), `data-label="Ticket">000000001</td>`, `<a href="/user/messages/1">Mail is broken</a>`, `data-label="Replies">0</td>`, openLabel)

	list := asHostco.get("/reseller/support").Body.String()
	wantAll(t, list, `id="page-title">Support requests</h1>`, `data-label="Ticket">000000001</td>`, `<a href="/reseller/support/1">Mail is broken</a>`,
		`data-label="User">alice</td>`, `data-label="Replies">0</td>`, openLabel, `<span class="pf-v6-c-label__text">High</span>`)
	for _, other := range []*visitor{asWebhaus, asBoss} {
		wantNone(t, other.get("/reseller/support").Body.String(), "Mail is broken")
	}
	wantNone(t, asBoss.get("/admin/support").Body.String(), "Mail is broken")

	page := asHostco.get("/reseller/support/1").Body.String()
	wantAll(t, page, `id="page-title">Mail is broken</h1>`, openLabel, "Ticket 000000001 · priority High", entryBy("alice"), "Nothing arrives.\nSince Monday.",
		`method="post" action="/reseller/support/1/status"`, "Set current message to", "without adding a reply.",
		">Reply to ticket</h2>", `method="post" action="/reseller/support/1/reply"`, replyBox,
		// As drawn, an answer closes the ticket unless its writer chooses otherwise.
		`<select id="field-status" name="status">
        <option value="open">Open</option><option value="closed" selected>Closed</option>`)

	wantRedirect(t, asHostco.post("/reseller/support/1/reply", answerFields("Try again now.", "open")), "/reseller/support/1?notice=reply-saved")
	answered := asAlice.get("/user/messages/1").Body.String()
	wantInOrder(t, answered, entryBy("You"), "Nothing arrives.", entryBy("hostco"), "Try again now.", ">Reply to ticket</h2>", `method="post" action="/user/messages/1/reply"`, replyBox)
	// Its sender replies to a ticket and does not set its status.
	wantNone(t, answered, "/status", "Set current message to", `name="status"`, entryBy("alice"))
	wantAll(t, asAlice.get("/user/messages").Body.String(), `data-label="Replies">1</td>`)

	wantRedirect(t, asAlice.post("/user/messages/1/reply", replyFields("Works. Thank you.")), "/user/messages/1?notice=reply-saved")
	wantInOrder(t, asHostco.get("/reseller/support/1").Body.String(), entryBy("alice"), entryBy("You"), "Try again now.", entryBy("alice"), "Works. Thank you.")
	wantAll(t, asHostco.get("/reseller/support").Body.String(), `data-label="Replies">2</td>`)

	// A reply that is empty or too long is shown again with what was wrong.
	before := panel.state()
	for _, text := range []string{"", "  ", strings.Repeat("é", 5001)} {
		for _, refused := range []struct {
			visitor *visitor
			path    string
			fields  url.Values
		}{{asAlice, "/user/messages/1/reply", replyFields(text)}, {asHostco, "/reseller/support/1/reply", answerFields(text, "open")}} {
			again := refused.visitor.post(refused.path, refused.fields)
			wantStatus(t, again, statusRefusedForm)
			wantAll(t, again.Body.String(), fieldErrorMark("message"), "Works. Thank you.")
		}
	}
	wrongStatus := asHostco.post("/reseller/support/1/reply", answerFields("An answer.", "solved"))
	wantStatus(t, wrongStatus, statusRefusedForm)
	wantAll(t, wrongStatus.Body.String(), fieldErrorMark("status"), "An answer.")
	wantStatus(t, asHostco.post("/reseller/support/1/status", url.Values{"status": {"solved"}}), statusRefusedForm)
	if panel.state() != before {
		t.Error("a reply that was refused changed what is stored")
	}
}

// Rule: a closed ticket takes no reply from its sender; the side that answers it can still
// answer it and open it again. The lists show the open tickets, or with closed=1 the closed ones.
func TestClosedTicket(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asHostco, asAlice := panel.visitorAs("hostco"), panel.visitorAs("alice")
	wantRedirect(t, asAlice.post("/user/messages/create", draftFields("Mail is broken", "Nothing arrives.")), "/user/messages?notice=ticket-created")
	wantRedirect(t, asAlice.post("/user/messages/create", draftFields("Site is slow", "Since Monday.")), "/user/messages?notice=ticket-created")

	wantRedirect(t, asHostco.post("/reseller/support/1/status", url.Values{"status": {"closed"}}), "/reseller/support/1?notice=ticket-status-saved")
	closed := asAlice.get("/user/messages/1").Body.String()
	wantAll(t, closed, closedLabel, "This ticket is closed. It takes no more replies from you.")
	wantNone(t, closed, "<textarea", "/reply", ">Reply to ticket</h2>")
	before := panel.state()
	refused := asAlice.post("/user/messages/1/reply", replyFields("One more thing."))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("message"), "This ticket is closed.", "One more thing.")
	if panel.state() != before {
		t.Error("a reply to a closed ticket was stored")
	}

	for _, lists := range []struct {
		visitor *visitor
		path    string
	}{{asAlice, "/user/messages"}, {asHostco, "/reseller/support"}} {
		open := lists.visitor.get(lists.path).Body.String()
		wantAll(t, open, "Site is slow", "View closed tickets", `href="`+lists.path+`?closed=1"`)
		wantNone(t, open, "Mail is broken", "View open tickets")
		closed := lists.visitor.get(lists.path + "?closed=1").Body.String()
		wantAll(t, closed, "Mail is broken", closedLabel, "View open tickets", `href="`+lists.path+`"`)
		wantNone(t, closed, "Site is slow", "View closed tickets")
		// Anything but closed=1 asks for the open tickets.
		wantNone(t, lists.visitor.get(lists.path+"?closed=true").Body.String(), "Mail is broken")
	}

	// The line above the entries offers the status the ticket does not have.
	wantAll(t, asHostco.get("/reseller/support/1").Body.String(), closedLabel, `<option value="open" selected>Open</option><option value="closed">Closed</option>`)
	wantRedirect(t, asHostco.post("/reseller/support/1/reply", answerFields("It is fixed now.", "closed")), "/reseller/support/1?notice=reply-saved")
	wantAll(t, asAlice.get("/user/messages/1").Body.String(), closedLabel, entryBy("hostco"), "It is fixed now.")
	wantRedirect(t, asHostco.post("/reseller/support/1/status", url.Values{"status": {"open"}}), "/reseller/support/1?notice=ticket-status-saved")
	wantAll(t, asAlice.get("/user/messages/1").Body.String(), openLabel, replyBox)
	wantRedirect(t, asAlice.post("/user/messages/1/reply", replyFields("One more thing.")), "/user/messages/1?notice=reply-saved")
	// An answer leaves the ticket in the status its writer chose.
	wantRedirect(t, asHostco.post("/reseller/support/1/reply", answerFields("Done.", "closed")), "/reseller/support/1?notice=reply-saved")
	wantAll(t, asAlice.get("/user/messages?closed=1").Body.String(), "Mail is broken", `data-label="Replies">3</td>`)
}

// Rule: a reseller's ticket goes to the admins together, at Admin level; the ticket of a user
// an admin created goes to that admin alone, at Reseller level.
func TestTicketsToTheAdmins(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asSecond, asHostco, asWebhaus, asCarol := panel.visitorAs("boss"), panel.visitorAs("second"), panel.visitorAs("hostco"), panel.visitorAs("webhaus"), panel.visitorAs("carol")

	form := asHostco.get("/reseller/contact-admin").Body.String()
	wantAll(t, form, `id="page-title">Contact server admin</h1>`, `name="to" value="Admin support" disabled`, `method="post" action="/reseller/contact-admin"`)
	wantRedirect(t, asHostco.post("/reseller/contact-admin", draftFields("More disk", "Please.")), "/reseller/messages?notice=ticket-created")
	wantRedirect(t, asCarol.post("/user/messages/create", draftFields("Carol asks", "A question.")), "/user/messages?notice=ticket-created")

	for _, admin := range []*visitor{asBoss, asSecond} {
		list := admin.get("/admin/support").Body.String()
		wantAll(t, list, `<a href="/admin/support/1">More disk</a>`, `data-label="Reseller">hostco</td>`)
		wantNone(t, list, "Carol asks")
	}
	wantAll(t, asBoss.get("/reseller/support").Body.String(), `<a href="/reseller/support/2">Carol asks</a>`, `data-label="User">carol</td>`)
	wantNone(t, asBoss.get("/reseller/support").Body.String(), "More disk")
	wantNone(t, asSecond.get("/reseller/support").Body.String(), "Carol asks")
	wantStatus(t, asSecond.get("/reseller/support/2"), http.StatusForbidden)
	wantNone(t, asWebhaus.get("/reseller/messages").Body.String(), "More disk")

	// Each admin answers under its own name, and the reseller reads both.
	wantRedirect(t, asBoss.post("/admin/support/1/reply", answerFields("How much?", "open")), "/admin/support/1?notice=reply-saved")
	wantRedirect(t, asSecond.post("/admin/support/1/reply", answerFields("You have 10 GB more.", "closed")), "/admin/support/1?notice=reply-saved")
	wantWaiting(t, panel, "hostco", 1)
	wantInOrder(t, asHostco.get("/reseller/messages/1").Body.String(), closedLabel, entryBy("You"), entryBy("boss"), "How much?", entryBy("second"), "You have 10 GB more.")
	wantInOrder(t, asBoss.get("/admin/support/1").Body.String(), entryBy("hostco"), entryBy("You"), entryBy("second"))
}

// Rule: Support requests is a list like the others: search in the subject, sorting and paging,
// and the list of closed tickets keeps closed=1 in every address of its own.
func TestSupportRequestsIsAListView(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asHostco, asAlice := panel.visitorAs("hostco"), panel.visitorAs("alice")
	for number := 1; number <= 12; number++ {
		ticket := draftFields(fmt.Sprintf("Question %02d", number), "A question.")
		if number == 5 {
			ticket.Set("priority", "low")
		}
		wantRedirect(t, asAlice.post("/user/messages/create", ticket), "/user/messages?notice=ticket-created")
	}

	// Newest first until a column is asked for.
	wantInOrder(t, asHostco.get("/reseller/support").Body.String(), "Question 12", "Question 11", "Question 01")
	found := asHostco.get("/reseller/support?q=question+1").Body.String()
	wantAll(t, found, "Question 10", "Question 11", "Question 12", `name="q" value="question 1"`)
	wantNone(t, found, "Question 09", "Question 01")
	wantInOrder(t, asHostco.get("/reseller/support?sort=priority").Body.String(), "Question 05", "Question 12")
	secondPage := asHostco.get("/reseller/support?per=10&page=2").Body.String()
	wantAll(t, secondPage, "Question 02", "Question 01", "11 - 12 of 12")
	wantNone(t, secondPage, "Question 03")

	for number := 1; number <= 12; number++ {
		path := fmt.Sprintf("/reseller/support/%d/status", number)
		wantRedirect(t, asHostco.post(path, url.Values{"status": {"closed"}}), fmt.Sprintf("/reseller/support/%d?notice=ticket-status-saved", number))
	}
	closed := asHostco.get("/reseller/support?closed=1&per=10&sort=subject").Body.String()
	wantAll(t, closed, "Question 01", "Question 10", "1 - 10 of 12",
		`<input type="hidden" name="closed" value="1">`,
		`href="/reseller/support?closed=1&amp;page=2&amp;per=10&amp;sort=subject"`,
		`href="/reseller/support?closed=1&amp;per=10&amp;sort=ticket"`,
		`href="/reseller/support?closed=1&amp;per=50&amp;sort=subject"`)
	wantNone(t, closed, "Question 11")
	wantNone(t, asHostco.get("/reseller/support").Body.String(), "Question", `name="closed"`)
}
