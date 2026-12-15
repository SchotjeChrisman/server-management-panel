package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	ticketsTicked = `id="field-tickets_enabled" name="tickets_enabled" checked`
	turnedOffText = "The ticket system is turned off."
)

// Rule: whoever answers tickets can turn them off and say why. The accounts below then see
// that text in place of the ticket form, as text with links and nothing else, and send none.
func TestTicketsTurnedOff(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asAlice, asBobby, asCarol := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("alice"), panel.visitorAs("bobby"), panel.visitorAs("carol")

	card := asHostco.get("/reseller/support").Body.String()
	wantAll(t, card, `<h2 class="pf-v6-c-card__title-text">Ticket options</h2>`, `method="post" action="/reseller/support/options"`, ticketsTicked,
		"Ticket system enabled", "If disabled, show this instead", `name="text_when_off" value=""`, "E-mail a copy of all messages to")

	const typed = `Call 555 0100 or read <a href="https://example.com/help?a=1&b=2">the help pages</a>. <b>No</b> <a href="javascript:alert(1)">tickets</a>.`
	wantRedirect(t, asHostco.post("/reseller/support/options", url.Values{"text_when_off": {typed}}), "/reseller/support?notice=ticket-options-saved")
	saved := asHostco.get("/reseller/support").Body.String()
	wantAll(t, saved, `name="text_when_off" value="Call 555 0100 or read &lt;a href=&#34;https://example.com/help?a=1&amp;b=2&#34;&gt;the help pages&lt;/a&gt;.`)
	wantNone(t, saved, ticketsTicked)

	off := asAlice.get("/user/messages/create")
	wantStatus(t, off, http.StatusOK)
	wantAll(t, off.Body.String(), `id="page-title">Create a ticket</h1>`,
		`<p class="panel-text">Call 555 0100 or read <a href="https://example.com/help?a=1&amp;b=2">the help pages</a>. &lt;b&gt;No&lt;/b&gt; &lt;a href=&#34;javascript:alert(1)&#34;&gt;tickets&lt;/a&gt;.</p>`)
	wantNone(t, off.Body.String(), "<b>No</b>", `href="javascript`, turnedOffText)
	wantNone(t, contentOf(t, off.Body.String()), "<form class", "<textarea")
	// People still see the link to the ticket form.
	wantAll(t, asAlice.get("/user/messages").Body.String(), `href="/user/messages/create"`)

	before := panel.state()
	refused := asAlice.post("/user/messages/create", draftFields("Mail is broken", "Nothing arrives."))
	wantStatus(t, refused, statusRefusedForm)
	wantNone(t, refused.Body.String(), "<textarea")
	if panel.state() != before {
		t.Error("a ticket was stored while tickets are turned off")
	}

	// The options are those of hostco: the users of others still send tickets.
	for _, other := range []*visitor{asBobby, asCarol} {
		wantAll(t, other.get("/user/messages/create").Body.String(), "<textarea", `name="to" value="Support" disabled`)
	}
	wantAll(t, asBoss.get("/reseller/support").Body.String(), ticketsTicked)

	// Without a text the page says only that tickets are off.
	wantRedirect(t, asHostco.post("/reseller/support/options", nil), "/reseller/support?notice=ticket-options-saved")
	wantAll(t, asAlice.get("/user/messages/create").Body.String(), `<p class="panel-text">`+turnedOffText+`</p>`)

	wantRedirect(t, asHostco.post("/reseller/support/options", url.Values{"tickets_enabled": {"on"}, "text_when_off": {typed}}), "/reseller/support?notice=ticket-options-saved")
	wantAll(t, asAlice.get("/user/messages/create").Body.String(), "<textarea")
	wantRedirect(t, asAlice.post("/user/messages/create", draftFields("Mail is broken", "Nothing arrives.")), "/user/messages?notice=ticket-created")
}

// Rule: the admins answer the resellers together, so their ticket options are one set; what an
// admin sets at Reseller level is its own.
func TestTicketOptionsOfTheAdmins(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asSecond, asHostco, asCarol := panel.visitorAs("boss"), panel.visitorAs("second"), panel.visitorAs("hostco"), panel.visitorAs("carol")

	wantRedirect(t, asSecond.post("/admin/support/options", url.Values{"text_when_off": {"Write to the office."}, "copy_enabled": {"on"}, "copy_address": {"second@example.com"}}), "/admin/support?notice=ticket-options-saved")
	card := asBoss.get("/admin/support").Body.String()
	wantAll(t, card, `name="text_when_off" value="Write to the office."`)
	// The copy address saved with the options is that of second alone.
	wantNone(t, card, ticketsTicked, "second@example.com")
	wantAll(t, asSecond.get("/admin/messages").Body.String(), `name="copy_address" value="second@example.com"`)
	wantAll(t, asHostco.get("/reseller/contact-admin").Body.String(), `<p class="panel-text">Write to the office.</p>`)
	wantStatus(t, asHostco.post("/reseller/contact-admin", draftFields("More disk", "Please.")), statusRefusedForm)

	// Neither the Reseller level of an admin nor a reseller's own users are touched by it.
	wantAll(t, asBoss.get("/reseller/support").Body.String(), ticketsTicked)
	wantAll(t, asCarol.get("/user/messages/create").Body.String(), "<textarea")
	wantRedirect(t, asBoss.post("/reseller/support/options", url.Values{"text_when_off": {"Closed for carol."}}), "/reseller/support?notice=ticket-options-saved")
	wantAll(t, asCarol.get("/user/messages/create").Body.String(), "Closed for carol.")
	wantAll(t, asSecond.get("/reseller/support").Body.String(), ticketsTicked)
}

// Rule: the text is at most 500 characters on one line, and the copy address an address; a form
// that breaks this comes back with what was typed, and stores neither part.
func TestTicketOptionsWithAFieldWrong(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asHostco := panel.visitorAs("hostco")
	good := url.Values{"tickets_enabled": {"on"}, "text_when_off": {"Call us."}, "copy_enabled": {"on"}, "copy_address": {"copies@example.com"}}
	wantEachRefused(t, panel, asHostco, "/reseller/support/options", []wrongField{
		{"a text of 501 characters", with(good, "text_when_off", strings.Repeat("é", 501)), "text_when_off"},
		{"a text of two lines", with(good, "text_when_off", "one\ntwo"), "text_when_off"},
		{"a copy address that is none", with(good, "copy_address", "nobody"), "copy_address"},
		{"the tick without an address", with(good, "copy_address", ""), "copy_address"},
	})
	again := asHostco.post("/reseller/support/options", with(good, "copy_address", "nobody")).Body.String()
	wantAll(t, again, ticketsTicked, `name="text_when_off" value="Call us."`, `name="copy_address" value="nobody"`, `id="page-title">Support requests</h1>`)

	wantRedirect(t, asHostco.post("/reseller/support/options", with(good, "text_when_off", strings.Repeat("é", 500))), "/reseller/support?notice=ticket-options-saved")
}
