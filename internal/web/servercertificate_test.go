package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

// pointingHostname is a hostname that points at the server in the test DNS.
const pointingHostname = "web-01.example.net"

// noteServerPair writes the row of one of the hostname's pairs as the root service kept it: from
// Let's Encrypt, or signed by the server itself, ending at the moment given.
func (panel *testPanel) noteServerPair(pair, hostname string, isSelfSigned bool, ends time.Time) {
	panel.t.Helper()
	panel.exec("DELETE FROM server_certificate WHERE pair = ?", pair)
	panel.exec(`INSERT INTO server_certificate (pair, fingerprint, issued_by, names, valid_from, valid_until, self_signed, authority_count)
		VALUES (?, ?, 'R11', ?, ?, ?, ?, 0)`, pair, pair+" pair", hostname, time.Now().Add(-time.Hour).Unix(), ends.Unix(), isSelfSigned)
}

// saveHostname saves the hostname as an admin does, so that the panel still answers under the
// one before.
func (panel *testPanel) saveHostname(boss *visitor, hostname string) {
	panel.t.Helper()
	wantRedirect(panel.t, boss.post("/admin/settings/server", serverCardFields(hostname)), "/admin/settings?notice=settings-saved")
}

// Rule: under "Server's hostname" the server card says what the panel's pair is, adds a line for
// the server's pair of mail, FTP and the default site when that says something else, and after a
// failed try when it was; the button "Request a certificate now" posts a form of its own, so that
// Enter in a field of the card still saves the card.
func TestSettingsSayWhatTheServersCertificateIs(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	html := boss.get("/admin/settings").Body.String()
	wantInOrder(t, html, `name="ns2"`, `form="certificate-form"`, "Request a certificate now", `name="timeout_seconds"`,
		"Save</span>", "</form>", `<form id="certificate-form" method="post" action="/admin/settings/certificate"></form>`)
	wantNone(t, html, "Certificate: ")

	panel.noteServerPair(rootapi.PairPanel, panelHostname, false, time.Now().Add(66*24*time.Hour+time.Hour))
	panel.noteServerPair(rootapi.PairServer, panelHostname, true, time.Now().Add(365*24*time.Hour))
	panel.exec("UPDATE server_certificate SET tried = ?, try_failed = 1 WHERE pair = 'server'", time.Date(2026, time.December, 11, 9, 30, 0, 0, time.Local).Unix())

	html = boss.get("/admin/settings").Body.String()

	ends := time.Now().Add(66*24*time.Hour + time.Hour).In(time.Local).Format("2 January 2006")
	wantInOrder(t, html, `name="ns2"`,
		"Certificate: Let&#39;s Encrypt, ends "+ends+", in 66 days.",
		"Mail, FTP and the default site: signed by this server, so browsers and mail programs warn. Let&#39;s Encrypt is asked once example.com points at this server.",
		"Last try, 11 December 09:30: Let&#39;s Encrypt did not issue the certificate; see Activity.",
		"Request a certificate now", `name="timeout_seconds"`)
}

// Rule: "Request a certificate now" is refused with its reason beside the button while the
// hostname does not point at this server, and while neither pair is due; it then sends nothing.
func TestRequestACertificateNowIsRefusedBesideTheButton(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	asked := panel.rootService.requests()

	refused := boss.post(requestCertificatePath, nil)

	wantStatus(t, refused, statusRefusedForm)
	wantInOrder(t, refused.Body.String(), "Request a certificate now", "pf-m-error", "example.com does not point at this server.")

	panel.saveHostname(boss, pointingHostname)
	asked = panel.rootService.requests()
	panel.noteServerPair(rootapi.PairPanel, pointingHostname, false, time.Now().Add(60*24*time.Hour))
	panel.noteServerPair(rootapi.PairServer, pointingHostname, false, time.Now().Add(60*24*time.Hour))
	notDue := boss.post(requestCertificatePath, nil)
	wantStatus(t, notDue, statusRefusedForm)
	wantInOrder(t, notDue.Body.String(), "Request a certificate now", "The certificate is from Let&#39;s Encrypt and not due for renewal yet.")
	if got := panel.askedSince(asked); got != "" {
		t.Errorf("the refused requests asked the root service %q", got)
	}
}

// Rule: "Request a certificate now" asks for each pair that is due, the server's first, then
// reloads the web server, as the entry "Request certificate for <hostname>" for the server, and
// says the certificate was issued.
func TestRequestACertificateNowAsksForThePairsThatAreDue(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	panel.saveHostname(boss, pointingHostname)
	panel.noteServerPair(rootapi.PairPanel, pointingHostname, true, time.Now().Add(365*24*time.Hour))
	panel.noteServerPair(rootapi.PairServer, pointingHostname, true, time.Now().Add(365*24*time.Hour))
	asked, count := panel.rootService.requests(), len(panel.logged())

	wantRedirect(t, boss.post(requestCertificatePath, url.Values{}), "/admin/settings?notice=server-certificate-issued")

	want := "request certificate for web-01.example.net as the server's pair, request certificate for web-01.example.net as the panel's pair, reload the web server"
	if got := panel.askedSince(asked); got != want {
		t.Errorf("asked the root service\n%q, want\n%q", got, want)
	}
	wantLoggedNext(t, panel, count, "requesting the certificate", did("Request certificate for web-01.example.net", activity.ForServer, "boss"))
	html := boss.get("/admin/settings?notice=server-certificate-issued").Body.String()
	wantAll(t, html, "Certificate issued", "Certificate: Let&#39;s Encrypt, ends ")
	wantNone(t, html, "Mail, FTP and the default site:")

	panel.rootService.failServerRequest = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	panel.exec("UPDATE server_certificate SET self_signed = 1")
	failed := boss.post(requestCertificatePath, nil)
	wantStatus(t, failed, statusRefusedForm)
	wantInOrder(t, failed.Body.String(), "Last try, ", "Request a certificate now", "Let&#39;s Encrypt did not issue the certificate.")
}

// Rule: right after the save of a new hostname that points at this server, Let's Encrypt is
// asked for the pairs keep_server_certificate made for it; a new hostname that does not point
// here is not asked for.
func TestSavingAHostnameThatPointsHereAsksLetsEncrypt(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	asked := panel.rootService.requests()

	wantRedirect(t, boss.post("/admin/settings/server", serverCardFields(pointingHostname)), "/admin/settings?notice=settings-saved")

	got := panel.askedSince(asked)
	want := "server certificate web-01.example.net, request certificate for web-01.example.net as the server's pair, " +
		"request certificate for web-01.example.net as the panel's pair, reload the web server, mail server web-01.example.net"
	if !strings.HasSuffix(got, want) {
		t.Errorf("the save asked the root service\n%q, want it to end with\n%q", got, want)
	}

	asked = panel.rootService.requests()
	wantRedirect(t, boss.post("/admin/settings/server", serverCardFields("panel.example.net")), "/admin/settings?notice=settings-saved")
	if got := panel.askedSince(asked); strings.Contains(got, "request certificate") {
		t.Errorf("a hostname that does not point here asked %q", got)
	}
	wantStatus(t, boss.get("/admin/settings"), http.StatusOK)
}

// Rule: only an admin session may ask for the hostname's certificate; a reseller and a user are
// refused, and nothing reaches the root service.
func TestRequestACertificateNowIsForAdminsOnly(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.saveHostname(panel.visitorAs("boss"), pointingHostname)
	panel.noteServerPair(rootapi.PairPanel, pointingHostname, true, time.Now().Add(365*24*time.Hour))
	panel.noteServerPair(rootapi.PairServer, pointingHostname, true, time.Now().Add(365*24*time.Hour))
	asked := panel.rootService.requests()

	for _, name := range []string{"hostco", "alice"} {
		wantStatus(t, panel.visitorAs(name).post(requestCertificatePath, url.Values{}), http.StatusForbidden)
	}

	if got := panel.askedSince(asked); got != "" {
		t.Errorf("a refused session asked the root service %q", got)
	}
}
