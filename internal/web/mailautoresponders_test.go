package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

const (
	autorespondersList       = "/user/domains/alice.example.org/mail/autoresponders"
	createAutoresponderRoute = autorespondersList + "/create"
)

func autoresponderFields(name, text string) url.Values {
	return url.Values{"name": {name}, "text": {text}}
}

// Autoresponders as drawn on 120, and Create new autoresponder and Modify autoresponder as drawn
// on 121 with its last sentence as the plan says: a created autoresponder has its text written and
// then the domain's mail; the CC counts only while it is ticked.
func TestAutoresponderPages(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantInOrder(t, alice.get(createAutoresponderRoute).Body.String(),
		`<a href="/user/domains/alice.example.org/mail/autoresponders" class="pf-v6-c-breadcrumb__link">Autoresponders</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create new autoresponder</h1>`,
		"Give it a mail account with the same name to keep the incoming mail, or a forwarder to :blackhole: to throw it away. "+
			"Without either, the catch-all decides: while it is &#34;Fail&#34;, mail from other servers is refused and gets no reply.",
		"Responder address", `name="name" value=""`, "<span>@alice.example.org</span>",
		"Responder message", `name="text"`, "Plain text, no HTML.",
		`name="has_cc"`, "Send a CC to", `name="cc" value="" placeholder="name@example.com"`,
		"Create", "Cancel",
	)

	asked := panel.rootService.requests()
	fields := autoresponderFields("Support", "Thanks.\r\nWe answer soon.")
	fields.Set("cc", "info@example.net")
	wantRedirect(t, alice.post(createAutoresponderRoute, fields), autorespondersList+"?notice=autoresponder-saved")
	fields.Set("has_cc", "on")
	wantRedirect(t, alice.post(createAutoresponderRoute, with(fields, "name", "pricelist")), autorespondersList+"?notice=autoresponder-saved")
	want := "write the autoresponder text of support of alice.example.org, write mail of alice.example.org [], " +
		"write the autoresponder text of pricelist of alice.example.org, write mail of alice.example.org []"
	if got := panel.askedSince(asked); got != want {
		t.Errorf("creating asked the root service %q, want %q", got, want)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "creating an autoresponder", did("Create autoresponder pricelist@alice.example.org", "alice", "alice"))
	list := alice.get(autorespondersList + "?notice=autoresponder-saved").Body.String()
	wantAll(t, list, "Autoresponder saved")
	wantInOrder(t, list,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Autoresponders</h1>`,
		`href="/user/domains/alice.example.org/mail/autoresponders/create"`, "Create new autoresponder",
		`commandfor="confirm-delete"`, "Delete selected", "1 - 2 of 2",
		rowOf("pricelist"), cellOf("Address", "pricelist@alice.example.org"), cellOf("Also sends a copy to", "info@example.net"),
		cellOf("Change", `<a href="/user/domains/alice.example.org/mail/autoresponders/pricelist">modify</a>`),
		rowOf("support"), cellOf("Also sends a copy to", ""),
		"An autoresponder answers every message with the same text. The text cannot contain HTML.",
		"Delete the ticked autoresponders?",
	)

	const modify = autorespondersList + "/pricelist"
	wantInOrder(t, alice.get(modify).Body.String(),
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Modify autoresponder</h1>`,
		`value="pricelist@alice.example.org"`, "disabled",
		"Thanks.\nWe answer soon.</textarea>", `name="has_cc" checked`, `name="cc" value="info@example.net"`, "Update",
	)
	wantRedirect(t, alice.post(modify, autoresponderFields("", "Back on Monday.")), autorespondersList+"?notice=autoresponder-saved")
	if rows := panel.rowsOf("mail_autoresponders"); !strings.Contains(rows, "alice.example.org pricelist Back on Monday. \n") {
		t.Errorf("the rows after the change are %q", rows)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "modifying an autoresponder", did("Modify autoresponder pricelist@alice.example.org", "alice", "alice"))

	wantRedirect(t, alice.post(autorespondersList+"/delete", url.Values{"ticked": {"support"}}), autorespondersList+"?notice=autoresponders-deleted")
	wantLoggedNext(t, panel, len(panel.logged())-1, "deleting autoresponders", did("Delete autoresponders of alice.example.org", "alice", "alice"))
	if rows := panel.rowsOf("mail_autoresponders"); strings.Contains(rows, "support") {
		t.Errorf("a deleted autoresponder is still stored: %q", rows)
	}
}

// Rule: a refused form comes back with the reason at its field and the text as typed, and changes
// nothing; a text the mail server does not take leaves no row.
func TestAutoresponderFormsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.exec("INSERT INTO mail_autoresponders (domain, name, text, cc) VALUES ('alice.example.org', 'sales', 'Hi.', '')")
	before, asked := panel.state(), panel.rootService.requests()
	for _, refused := range []struct {
		fields       url.Values
		field, error string
	}{
		{autoresponderFields("sales", "Hi."), "name", "This domain has an autoresponder of that name already."},
		{autoresponderFields("jobs", ""), "text", ""},
		{with(with(autoresponderFields("jobs", "<b>Hi</b>"), "has_cc", "on"), "cc", "a b"), "cc", ""},
	} {
		answer := alice.post(createAutoresponderRoute, refused.fields)
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), fieldErrorMark(refused.field), refused.error)
	}
	wantAll(t, alice.post(createAutoresponderRoute, with(with(autoresponderFields("jobs", "<b>Hi</b>"), "has_cc", "on"), "cc", "a b")).Body.String(),
		"&lt;b&gt;Hi&lt;/b&gt;</textarea>", `name="has_cc" checked`, `name="cc" value="a b"`)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused autoresponder changed what is stored or asked %q", panel.askedSince(asked))
	}

	panel.rootService.failMailText = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	failed := alice.post(createAutoresponderRoute, autoresponderFields("jobs", "Hi."))
	wantStatus(t, failed, http.StatusInternalServerError)
	if rows := panel.rowsOf("mail_autoresponders"); strings.Contains(rows, "jobs") {
		t.Errorf("an autoresponder whose text was not written is stored: %q", rows)
	}
}
