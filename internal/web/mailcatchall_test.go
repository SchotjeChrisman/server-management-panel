package web

import (
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

const catchAllRoute = "/user/domains/alice.example.org/mail/catch-all"

// Catch-all e-mail as drawn on 117: the three choices with the stored one chosen, the box for the
// address and Update; a choice is stored, written, and shown again.
func TestCatchAllPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	wantInOrder(t, alice.get(catchAllRoute).Body.String(),
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Catch-all e-mail</h1>`,
		`action="/user/domains/alice.example.org/mail/catch-all"`,
		"Mail to an address that does not exist",
		`value="fail" checked`, "Fail: tell the sender the address does not exist",
		`value="ignore"`, "Ignore: accept it and throw it away",
		`value="address"`, "Send it to this address",
		`name="address" value="" placeholder="name@example.com"`,
		"Update",
	)

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(catchAllRoute, url.Values{"catch_all": {"address"}, "address": {"Info@alice.example.org"}}), catchAllRoute+"?notice=catch-all-saved")
	if got := panel.askedSince(asked); got != "write mail of alice.example.org [info:0]" {
		t.Errorf("saving asked the root service %q", got)
	}
	if written := panel.rootService.lastMailWritten().CatchAll; written != "info@alice.example.org" {
		t.Errorf("the catch-all written is %q", written)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "setting the catch-all", did("Set catch-all of alice.example.org", "alice", "alice"))
	wantAll(t, alice.get(catchAllRoute+"?notice=catch-all-saved").Body.String(), "Catch-all saved", `value="address" checked`, `name="address" value="info@alice.example.org"`)
}

// Rule: an address that is no mailbox or forwarder of the domain, or that breaks the rule, is
// refused at the box as typed and escaped; a catch-all the mail server does not take leaves the
// old one.
func TestCatchAllRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	before, asked := panel.state(), panel.rootService.requests()
	for address, says := range map[string]string{
		"nobody@alice.example.org": "An address at this domain must be one of its mail accounts or forwarders.",
		"<script>x</script>":       "",
	} {
		answer := alice.post(catchAllRoute, url.Values{"catch_all": {"address"}, "address": {address}})
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), fieldErrorMark("address"), says, `value="address" checked`)
		wantNone(t, answer.Body.String(), "<script>x")
	}
	wantStatus(t, alice.post(catchAllRoute, url.Values{"catch_all": {"forward"}}), statusRefusedForm)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused catch-all changed what is stored or asked %q", panel.askedSince(asked))
	}

	panel.rootService.failWriteMail = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	failed := alice.post(catchAllRoute, url.Values{"catch_all": {"ignore"}})
	wantStatus(t, failed, 500)
	wantAll(t, failed.Body.String(), failureMessageMark, "The mail server did not finish the change; see Activity.")
	if rows := panel.rowsOf("mail_domains"); !strings.HasPrefix(rows, "alice.example.org fail ") {
		t.Errorf("a catch-all that was not written left %q", rows)
	}
}
