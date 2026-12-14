package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/mail"
	"serverpanel/internal/rootapi"
)

const (
	forwardersList        = "/user/domains/alice.example.org/mail/forwarders"
	createForwarderRoute  = forwardersList + "/create"
	deleteForwardersRoute = forwardersList + "/delete"
)

func forwarderFields(name, destination string) url.Values {
	return url.Values{"name": {name}, "destination": {destination}}
}

// Forwarders as drawn on 118: each forwarder with where it sends to and "modify", the button that
// creates one, and "Delete selected" with its ordinary question.
func TestForwardersPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.exec("INSERT INTO mail_forwarders (domain, name, destination) VALUES ('alice.example.org', 'sales', 'info@alice.example.org'), ('alice.example.org', 'jobs', 'chris@alice.example.org,anna@example.org')")
	wantInOrder(t, alice.get(forwardersList).Body.String(),
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Forwarders</h1>`,
		`href="/user/domains/alice.example.org/mail/forwarders/create"`, "Create new forwarder",
		`commandfor="confirm-delete"`, "Delete selected", "1 - 2 of 2",
		rowOf("jobs"), cellOf("Forwarder", "jobs@alice.example.org"), cellOf("Sends to", "chris@alice.example.org, anna@example.org"),
		cellOf("Change", `<a href="/user/domains/alice.example.org/mail/forwarders/jobs">modify</a>`),
		rowOf("sales"), cellOf("Forwarder", "sales@alice.example.org"), cellOf("Sends to", "info@alice.example.org"),
		`<dialog class="pf-v6-c-modal-box pf-m-sm" id="confirm-delete"`, "Delete the ticked forwarders?",
		`formaction="/user/domains/alice.example.org/mail/forwarders/delete"`,
	)
}

// Create new forwarder and Modify forwarder as drawn on 119, without the drawn helper's script:
// a created forwarder is written with the domain's mail; Modify changes the destination alone.
func TestCreateAndModifyForwarder(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	form := alice.get(createForwarderRoute).Body.String()
	wantInOrder(t, form,
		`<a href="/user/domains/alice.example.org/mail/forwarders" class="pf-v6-c-breadcrumb__link">Forwarders</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create new forwarder</h1>`,
		"Modify changes where a forwarder sends to, not its name.",
		"Forwarder name", `name="name" value=""`, "<span>@alice.example.org</span>",
		"A name that a mail account or forwarder already has cannot be used.",
		"Destination e-mail", `name="destination" value=""`,
		"Several addresses with commas between them and no spaces. :fail: returns the message to the sender, :blackhole: throws it away.",
		"Create", `href="/user/domains/alice.example.org/mail/forwarders"`, "Cancel",
	)
	wantNone(t, form, "hands it to a script", "mailing list")

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(createForwarderRoute, forwarderFields("Sales", "a@example.net,b@example.net")), forwardersList+"?notice=forwarder-saved")
	if got := panel.askedSince(asked); got != "write mail of alice.example.org []" {
		t.Errorf("creating asked the root service %q", got)
	}
	if written := panel.rootService.lastMailWritten().Forwarders; len(written) != 1 || written[0] != (rootapi.Forwarder{Name: "sales", Destination: "a@example.net,b@example.net"}) {
		t.Errorf("the forwarders written are %+v", written)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "creating a forwarder", did("Create forwarder sales@alice.example.org", "alice", "alice"))
	wantAll(t, alice.get(forwardersList+"?notice=forwarder-saved").Body.String(), "Forwarder saved")

	const modify = forwardersList + "/sales"
	wantInOrder(t, alice.get(modify).Body.String(),
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Modify forwarder</h1>`,
		"Forwarder name", `value="sales@alice.example.org"`, "disabled",
		`name="destination" value="a@example.net,b@example.net"`, "Update", "Cancel",
	)
	wantRedirect(t, alice.post(modify, forwarderFields("other", ":blackhole:")), forwardersList+"?notice=forwarder-saved")
	if got := strings.TrimSpace(panel.rowsOf("mail_forwarders")); got != "alice.example.org sales :blackhole:" {
		t.Errorf("the rows after the change are %q", got)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "modifying a forwarder", did("Modify forwarder sales@alice.example.org", "alice", "alice"))
}

// Rule: a refused form comes back with the reason at its field, as typed and escaped, and changes
// nothing; a change the mail server does not take leaves the rows.
func TestForwarderFormsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	before, asked := panel.state(), panel.rootService.requests()
	for _, refused := range []struct {
		fields       url.Values
		field, error string
	}{
		{forwarderFields("info", "a@example.net"), "name", "This domain has a mail account or forwarder of that name already."},
		{forwarderFields("alice", "a@example.net"), "name", ""},
		{forwarderFields(`<script>x</script>`, "a@example.net"), "name", ""},
		{forwarderFields("jobs", `|/bin/sh <script>x</script>`), "destination", ""},
	} {
		answer := alice.post(createForwarderRoute, refused.fields)
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), fieldErrorMark(refused.field), refused.error, `id="page-title">Create new forwarder</h1>`)
		wantNone(t, answer.Body.String(), "<script>x")
	}
	wantAll(t, alice.post(createForwarderRoute, forwarderFields("jobs", "a b")).Body.String(), `name="name" value="jobs"`, `name="destination" value="a b"`)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused forwarder changed what is stored or asked the root service %q", panel.askedSince(asked))
	}

	panel.rootService.failWriteMail = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	answer := alice.post(createForwarderRoute, forwarderFields("jobs", "a@example.net"))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), mail.NotInstalledText)
	if got := panel.rowsOf("mail_forwarders"); got != "" {
		t.Errorf("a forwarder the mail server did not take is stored: %q", got)
	}
}

// Rule: "Delete selected" deletes the ticked forwarders and writes the domain's mail; a name that
// is not a forwarder of the domain refuses the whole request, and one the catch-all names is
// refused with the reason.
func TestDeleteForwarders(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.exec("INSERT INTO mail_forwarders (domain, name, destination) VALUES ('alice.example.org', 'sales', 'a@example.net'), ('alice.example.org', 'jobs', 'b@example.net')")
	panel.exec("INSERT INTO mail_domains (domain, catch_all_kind, catch_all_address, adult) VALUES ('alice.example.org', 'address', 'jobs@alice.example.org', 0)")
	before, asked := panel.state(), panel.rootService.requests()
	wantRedirect(t, alice.post(deleteForwardersRoute, nil), forwardersList)
	wantStatus(t, alice.post(deleteForwardersRoute, url.Values{"ticked": {"sales", "nobody"}}), http.StatusForbidden)
	refused := alice.post(deleteForwardersRoute, url.Values{"ticked": {"jobs"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "The catch-all sends to this address. Change the catch-all first.", rowOf("jobs")+` aria-label="Select jobs@alice.example.org" checked>`)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Fatalf("a refused delete changed what is stored or asked %q", panel.askedSince(asked))
	}

	count := len(panel.logged())
	wantRedirect(t, alice.post(deleteForwardersRoute, url.Values{"ticked": {"sales"}}), forwardersList+"?notice=forwarders-deleted")
	if got := panel.askedSince(asked); got != "write mail of alice.example.org []" {
		t.Errorf("deleting asked the root service %q", got)
	}
	wantLoggedNext(t, panel, count, "deleting forwarders", did("Delete forwarders of alice.example.org", "alice", "alice"))
	page := alice.get(forwardersList + "?notice=forwarders-deleted").Body.String()
	wantAll(t, page, "Forwarders deleted", rowOf("jobs"))
	wantNone(t, page, rowOf("sales"))
}
