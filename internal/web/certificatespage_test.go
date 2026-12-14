package web

import (
	"html/template"
	"net/http"
	"net/url"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/certificates"
	"serverpanel/internal/rootapi"
)

// putCertificate gives a domain a pair of its own as milestone 8 notes one, which it serves, from
// source and ending in so many days and an hour; hasTryFailed notes a failed try.
func (panel *testPanel) putCertificate(domain, source string, days int, hasTryFailed bool) {
	panel.t.Helper()
	ends := time.Now().Add(time.Duration(days)*24*time.Hour + time.Hour).Unix()
	statements := []struct {
		statement string
		values    []any
	}{
		{`INSERT INTO certificates (domain, source, fingerprint, issued_by, names, valid_from, valid_until, self_signed, authority_count,
			request_text, request_made, try_failed) VALUES (?, ?, 'print', 'Let''s Encrypt', ?, 0, ?, 0, 1, '', 0, ?)`,
			[]any{domain, source, domain + "\nwww." + domain, ends, hasTryFailed}},
		{"UPDATE domains SET certificate = 'own' WHERE name = ?", []any{domain}},
	}
	for _, each := range statements {
		if _, err := panel.database.Exec(each.statement, each.values...); err != nil {
			panel.t.Fatal(err)
		}
	}
}

// putServerPairs notes the hostname's two pairs from Let's Encrypt, ending in so many days.
func (panel *testPanel) putServerPairs(days int) {
	panel.t.Helper()
	ends := time.Now().Add(time.Duration(days)*24*time.Hour + time.Hour).Unix()
	for _, pair := range []string{"server", "panel"} {
		if _, err := panel.database.Exec(`INSERT INTO server_certificate (pair, fingerprint, issued_by, names, valid_from, valid_until, self_signed,
			authority_count) VALUES (?, ?, 'Let''s Encrypt', ?, 0, ?, 0, 1)`, pair, pair, panelHostname, ends); err != nil {
			panel.t.Fatal(err)
		}
	}
}

// Rule: Certificates lists every certificate the server serves, the first to expire on top, with
// the drawn columns: a domain's name leads to its owner's account, the panel's to Administrator
// settings; a pasted pair is "Pasted by the user" and does not renew by itself. The state filter
// and the search narrow the list, and a state outside the list is no page.
func TestCertificatesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org", "alice.example.net", "pasted.example.net", "plain.example.net")
	panel.giveAliceSSL()
	panel.putCertificate("alice.example.org", "lets_encrypt", 12, true)
	panel.putCertificate("alice.example.net", "lets_encrypt", 66, false)
	panel.putCertificate("pasted.example.net", "pasted", 83, false)
	panel.putServerPairs(54)
	boss := panel.visitorAs("boss")
	owner := template.HTMLEscapeString(accountPageAtAdmin(panel.account("alice")))

	page := boss.get(certificatesPage.Path).Body.String()
	wantInOrder(t, page, `id="page-title">Certificates</h1>`,
		"Every certificate on the server, the first to expire on top. A Let&#39;s Encrypt certificate is renewed 30 days before it expires.",
		`placeholder="Find a domain"`, "Every state", `formaction="`+renewCertificatesPath+`"`, "Renew selected", "1 - 4 of 4",
		`scope="col">Domain</th>`, `scope="col">Owner</th>`, `scope="col">Issued by</th>`, `scope="col">Expires</th>`,
		`scope="col">Renews by itself</th>`, `scope="col">State</th>`,
		`<a href="`+owner+`">alice.example.org</a>`, cellOf("Owner", "alice"), cellOf("Issued by", "Let&#39;s Encrypt"), "in 12 days",
		cellOf("Renews by itself", "Yes"), statusLabel("pf-m-red", "Renewal failed"),
		`<a href="`+adminSettingsPage.Path+`">`+panelHostname+`</a>`, cellOf("Owner", thisPanel), "in 54 days", statusLabel("pf-m-green", "Valid"),
		`<a href="`+owner+`">alice.example.net</a>`, "in 66 days",
		`<a href="`+owner+`">pasted.example.net</a>`, cellOf("Issued by", "Pasted by the user"), "in 83 days", cellOf("Renews by itself", "No"))
	wantNone(t, page, "plain.example.net")

	failed := boss.get(certificatesPage.Path + "?state=renewal-failed").Body.String()
	wantAll(t, failed, "alice.example.org</a>", "1 - 1 of 1")
	wantNone(t, failed, "alice.example.net</a>")
	wantAll(t, boss.get(certificatesPage.Path+"?q=pasted").Body.String(), "pasted.example.net</a>", "1 - 1 of 1")
	for _, address := range []string{"?state=gone", "?state=valid&state=expired"} {
		wantStatus(t, boss.get(certificatesPage.Path+address), http.StatusNotFound)
	}
	wantAll(t, boss.get("/admin").Body.String(), `<a href="`+certificatesPage.Path+`">Certificates</a>`)
	wantInOrder(t, boss.get(monitoringPage.Path).Body.String(), "Service uptime",
		`<a href="`+certificatesPage.Path+`">Certificates</a>`, "Look at it", "3 of 4 are fine. alice.example.org has 12 days left and its renewal failed.",
		"Disk usage")
}

// Rule: Renew selected refuses the whole request for one ticked row the hourly look would not take,
// with its reason and the rows still ticked, and a name that is no domain or more than 20 rows are
// not allowed; nothing is asked then. The rows it takes are renewed in the background as their
// owners' own tries, each an Activity entry for its account started by the admin.
func TestRenewSelected(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDomains("alice.example.org", "pasted.example.net")
	panel.giveAliceSSL()
	panel.putCertificate("alice.example.org", "lets_encrypt", 12, true)
	panel.putCertificate("pasted.example.net", "pasted", 83, false)
	boss := panel.visitorAs("boss")
	asked := panel.rootService.requests()

	refused := boss.post(renewCertificatesPath, url.Values{TickedField: {"alice.example.org", "pasted.example.net"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "pasted.example.net has a pasted certificate. Its owner replaces it on SSL certificates.",
		`value="alice.example.org" aria-label="Select alice.example.org" checked>`)
	many := make([]string, 21)
	for position := range many {
		many[position] = "alice.example.org"
	}
	for _, ticked := range [][]string{{"missing.example.net"}, many} {
		wantStatus(t, boss.post(renewCertificatesPath, url.Values{TickedField: ticked}), http.StatusForbidden)
	}
	wantStatus(t, panel.visitorAs("alice").post(renewCertificatesPath, url.Values{TickedField: {"alice.example.org"}}), http.StatusForbidden)
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("a refused renewal asked the root service %s", since)
	}

	soFar := len(panel.logged())
	wantRedirect(t, boss.post(renewCertificatesPath, url.Values{TickedField: {"alice.example.org"}}), certificatesPage.Path+"?notice=renewal-started")
	panel.serverCertificates.Wait()
	wantLoggedNext(t, panel, soFar, "the renewal", logged{What: "Renew certificate for alice.example.org", For: "alice", StartedBy: "boss", Result: activity.Done})
	wantAll(t, boss.get(certificatesPage.Path).Body.String(), statusLabel("pf-m-green", "Valid"), "in 89 days")
}

// Rule: the Certificates line of Monitoring is trouble when one has run out and asks for a look at
// one with less than 14 days or a failed renewal, naming the first to end.
func TestCertificatesLine(t *testing.T) {
	endingIn := func(name string, days int, hasRenewalFailed bool) certificates.Listed {
		ends := watchedNow.Add(time.Duration(days)*24*time.Hour + time.Hour)
		return certificates.Listed{Name: name, Facts: rootapi.CertificateFacts{ValidUntilUnix: ends.Unix()}, HasRenewalFailed: hasRenewalFailed}
	}
	tests := []struct {
		listed  []certificates.Listed
		want    string
		wantOwn concern
	}{
		{nil, "No certificate is served yet.", concernNone},
		{[]certificates.Listed{endingIn("a.example.org", 20, false), endingIn("b.example.org", 60, false)},
			"2 of 2 are fine. a.example.org has 20 days left.", concernNone},
		{[]certificates.Listed{endingIn("a.example.org", 13, false), endingIn("b.example.org", 60, true)},
			"0 of 2 are fine. a.example.org has 13 days left.", concernLook},
		{[]certificates.Listed{endingIn("a.example.org", -2, false), endingIn("b.example.org", 60, false)},
			"1 of 2 are fine. a.example.org has run out.", concernTrouble},
	}
	for _, test := range tests {
		if got, own := certificatesLine(test.listed, watchedNow); got != test.want || own != test.wantOwn {
			t.Errorf("got %q %v, want %q %v", got, own, test.want, test.wantOwn)
		}
	}
}
