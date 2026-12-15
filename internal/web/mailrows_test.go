package web

import (
	"net/http"
	"net/url"
	"testing"
)

// mailSettingsPages are the pages of 117 to 123 and 128 of a domain, each with a POST it takes:
// the address of the page and of the POST, and the fields that POST would be done with.
func mailSettingsPages(domain string) []struct {
	page, post string
	fields     url.Values
} {
	mail := "/user/domains/" + domain + "/mail"
	return []struct {
		page, post string
		fields     url.Values
	}{
		{mail + "/catch-all", mail + "/catch-all", url.Values{"catch_all": {"ignore"}}},
		{mail + "/forwarders", mail + "/forwarders/delete", url.Values{"ticked": {"sales"}}},
		{mail + "/forwarders/create", mail + "/forwarders/create", forwarderFields("jobs", "a@example.net")},
		{mail + "/forwarders/sales", mail + "/forwarders/sales", forwarderFields("", ":fail:")},
		{mail + "/autoresponders", mail + "/autoresponders/delete", url.Values{"ticked": {"sales"}}},
		{mail + "/autoresponders/create", mail + "/autoresponders/create", autoresponderFields("jobs", "Hi.")},
		{mail + "/autoresponders/sales", mail + "/autoresponders/sales", autoresponderFields("", "Hi.")},
		{mail + "/vacations", mail + "/vacations/delete", url.Values{"ticked": {"info"}}},
		{mail + "/vacations/create", mail + "/vacations/create", vacationFields("alice", "Away.")},
		{mail + "/vacations/info", mail + "/vacations/info", vacationFields("", "Away.")},
		{mail + "/spam", mail + "/spam/blocks/create", url.Values{"kind": {"word"}, "value": {"casino"}}},
		{mail + "/spam", mail + "/spam/blocks/delete", url.Values{"ticked": {"1"}}},
		{mail + "/spam", mail + "/spam/adult", url.Values{"adult": {"on"}}},
	}
}

// aliceWithMailSettings is alice with the domain alice.example.org, its mailbox info, a forwarder
// and an autoresponder named sales, a vacation message for info and a block numbered 1.
func (panel *testPanel) aliceWithMailSettings() *visitor {
	panel.t.Helper()
	alice := panel.aliceWithMailboxes("info")
	panel.exec("INSERT INTO mail_forwarders (domain, name, destination) VALUES ('alice.example.org', 'sales', 'a@example.net')")
	panel.exec("INSERT INTO mail_autoresponders (domain, name, text, cc) VALUES ('alice.example.org', 'sales', 'Hi.', '')")
	panel.exec("INSERT INTO mail_vacations (domain, name, text, start, end) VALUES ('alice.example.org', 'info', 'Away.', 100, 200)")
	panel.exec("INSERT INTO mail_blocks (domain, kind, value) VALUES ('alice.example.org', 'word', 'lottery')")
	return alice
}

// Rule: every page of 117 to 123 and 128 needs a session, a finished domain of the session's
// account, and a name that is a row of its kind in that domain; anything else is refused and
// changes nothing.
func TestMailSettingsOfAnotherAccountOrNoAccountAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailSettings()
	before, asked := panel.state(), panel.rootService.requests()
	panel.exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'")
	hostco, signedOut := panel.visitorAs("hostco"), panel.newVisitor()
	for _, visitor := range []*visitor{hostco, alice} {
		for _, domain := range []string{"alice.example.org", "nobody.example.org"} {
			for _, each := range mailSettingsPages(domain) {
				wantStatus(t, visitor.get(each.page), http.StatusForbidden)
				wantStatus(t, visitor.post(each.post, each.fields), http.StatusForbidden)
			}
		}
	}
	panel.exec("UPDATE domains SET not_finished = 0 WHERE name = 'alice.example.org'")
	const mail = "/user/domains/alice.example.org/mail"
	for _, kind := range []string{"/forwarders/", "/autoresponders/", "/vacations/"} {
		for _, name := range []string{"nobody", "alice", "%3Cb%3E"} {
			wantStatus(t, alice.get(mail+kind+name), http.StatusForbidden)
			wantStatus(t, alice.post(mail+kind+name, url.Values{"destination": {":fail:"}, "text": {"Hi."}}), http.StatusForbidden)
		}
	}
	for _, each := range mailSettingsPages("alice.example.org") {
		wantRedirect(t, signedOut.get(each.page), "/sign-in")
		wantRedirect(t, signedOut.post(each.post, each.fields), "/sign-in")
	}
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}

// Rule: every page of 117 to 123 and 128 says above everything when the domain's MX records name
// another server.
func TestMailSettingsNotes(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailSettings()
	elsewhere := "Mail for alice.example.org goes to another server: its MX records do not name this one."
	wantNone(t, alice.get("/user/domains/alice.example.org/mail/spam").Body.String(), elsewhere)
	panel.exec("DELETE FROM dns_records WHERE domain = 'alice.example.org' AND type = 'MX'")
	panel.exec("INSERT INTO dns_records (domain, name, type, value, priority, subdomain) VALUES ('alice.example.org', '', 'MX', 'mx.other.example', 10, 0)")
	for _, each := range mailSettingsPages("alice.example.org") {
		wantInOrder(t, alice.get(each.page).Body.String(), `id="page-title"`, "pf-v6-c-alert pf-m-warning", elsewhere, "What is set here works for mail that still arrives here.")
	}
}

// Rule: the home page leads to the pages of the chosen domain's mail, in the drawn order, while
// the domain is finished.
func TestHomeMailLinks(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	const homePage = "/user?domain=alice.example.org"
	links := []string{
		sidebarLink("/user/domains/alice.example.org/mail/accounts", "E-mail accounts"),
		sidebarLink("/user/domains/alice.example.org/mail/catch-all", "Catch-all e-mail"),
		sidebarLink("/user/domains/alice.example.org/mail/forwarders", "Forwarders"),
		sidebarLink("/user/domains/alice.example.org/mail/autoresponders", "Autoresponders"),
		sidebarLink("/user/domains/alice.example.org/mail/vacations", "Vacation messages"),
		sidebarLink("/user/domains/alice.example.org/mail/spam", "Spam filters"),
	}
	wantInOrder(t, alice.get(homePage).Body.String(), links...)
	panel.exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'")
	wantNone(t, alice.get(homePage).Body.String(), links...)
}
