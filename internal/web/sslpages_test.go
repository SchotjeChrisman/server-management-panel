package web

import (
	"crypto/rand"
	"crypto/x509/pkix"
	"encoding/pem"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
)

// The certificate pages of alice.example.org.
const (
	sslPage         = "/user/domains/alice.example.org/ssl"
	createPage      = sslPage + "/create"
	requestPage     = sslPage + "/request"
	pastePage       = sslPage + "/paste"
	authoritiesPage = sslPage + "/ca"
)

// giveAliceSSL gives alice the SSL limit, which every certificate page needs.
func (panel *testPanel) giveAliceSSL() {
	panel.t.Helper()
	if _, err := panel.database.Exec("UPDATE accounts SET limits = json_set(limits, '$.SSL', json('true')) WHERE username = 'alice'"); err != nil {
		panel.t.Fatal(err)
	}
}

// pairFor is a new key and a certificate it signed itself for the names, as an account pastes
// them.
func pairFor(t *testing.T, names ...string) string {
	t.Helper()
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := certrules.NewSelfSigned(key, pkix.Name{CommonName: names[0]}, names, nil, time.Now(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyFile, err := certrules.KeyFile(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(keyFile) + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func subjectFields(kind string) url.Values {
	return url.Values{
		"kind": {kind}, "country": {"nl"}, "state": {"Noord-Holland"}, "city": {"Amsterdam"}, "company": {"Example BV"},
		"division": {""}, "common_name": {"www.alice.example.org"}, "email": {"anna@example.net"},
	}
}

// Rule: every certificate page needs a session of the domain's account with the SSL limit: no
// session goes to sign-in, an account without the limit and another account's domain are
// refused, and none of them reaches the root service or changes what is stored.
func TestSSLPagesAreForTheDomainsAccountWithTheSSLLimit(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	gets := []string{sslPage, createPage, createPage + "?kind=request", pastePage, authoritiesPage}
	posts := map[string]url.Values{
		sslPage: {"choice": {"server"}}, createPage: subjectFields("self-signed"),
		pastePage: {"text": {pairFor(t, "alice.example.org")}}, authoritiesPage: {"use": {"on"}, "text": {"CA"}},
	}
	before, asked := panel.state(), panel.rootService.requests()

	for _, page := range gets {
		wantStatus(t, alice.get(page), http.StatusForbidden)
	}
	for page, fields := range posts {
		wantStatus(t, alice.post(page, fields), http.StatusForbidden)
	}
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a request without the SSL limit changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
	panel.giveAliceSSL()
	before = panel.state()
	hostco, signedOut := panel.visitorAs("hostco"), panel.newVisitor()
	for _, page := range gets {
		wantStatus(t, hostco.get(page), http.StatusForbidden)
		wantRedirect(t, signedOut.get(page), "/sign-in")
	}
	for page, fields := range posts {
		wantStatus(t, hostco.post(page, fields), http.StatusForbidden)
		wantRedirect(t, signedOut.post(page, fields), "/sign-in")
	}
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
	wantAll(t, alice.get("/user?domain=alice.example.org").Body.String(), `href="`+sslPage+`"`)
}

// Rule: every POST of the certificate pages is refused with 422 for a domain that is not
// finished, and asks the root service nothing.
func TestSSLPostsOnADomainThatIsNotFinishedAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()
	if _, err := panel.database.Exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	asked := panel.rootService.requests()
	posts := map[string]url.Values{
		sslPage: {"choice": {"server"}}, sslPage + "?": {"choice": {"self_signed"}}, createPage: subjectFields("request"),
		pastePage: {"text": {pairFor(t, "alice.example.org")}}, authoritiesPage: {"use": {"on"}, "text": {"CA"}},
	}
	for page, fields := range posts {
		page = strings.TrimSuffix(page, "?")
		answer := alice.post(page, fields)
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), "alice.example.org is not finished")
	}
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("the root service was asked %s", since)
	}
}

// Rule: SSL certificates shows the server's certificate for a new domain with its choice marked,
// and Save with the server's certificate writes the site, reloads and then removes the domain's
// pair; the last three choices lead to their pages and change nothing.
func TestSSLCertificatesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()

	page := alice.get(sslPage).Body.String()
	wantInOrder(t, page,
		`id="page-title">SSL certificates</h1>`, "Current certificate", "Status", "Not known yet",
		`value="server" checked`, "Get a free Let&#39;s Encrypt certificate and renew it automatically",
		"Create your own self-signed certificate", "Create a certificate request", "Paste a pre-generated certificate and key",
		`href="`+authoritiesPage+`"`, "Paste a CA root certificate")
	wantNone(t, page, "This removes the certificate now in use", "Renew now")

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(sslPage, url.Values{"choice": {"self_signed"}}), createPage+"?kind=self-signed")
	wantRedirect(t, alice.post(sslPage, url.Values{"choice": {"request"}}), createPage+"?kind=request")
	wantRedirect(t, alice.post(sslPage, url.Values{"choice": {"pasted"}}), pastePage)
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("a choice that changes nothing asked the root service %s", since)
	}

	if _, err := panel.database.Exec("INSERT INTO subdomains (domain, label) VALUES ('alice.example.org', 'blog')"); err != nil {
		t.Fatal(err)
	}
	wantRedirect(t, alice.post(createPage, subjectFields("self-signed")), sslPage+"?notice=certificate-created")
	own := alice.get(sslPage).Body.String()
	wantInOrder(t, own, "Self-signed", "This server", "alice.example.org, www.alice.example.org", "in 364 days",
		"Not covered: blog.alice.example.org.", `value="server"`, "This removes the certificate now in use and its key from the server.", `value="self_signed" checked`)

	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(sslPage, url.Values{"choice": {"server"}}), sslPage+"?notice=servers-certificate-used")
	since := panel.askedSince(asked)
	if !strings.HasPrefix(since, "site of alice.example.org") || !strings.HasSuffix(since, "reload the web server, remove certificate of alice.example.org with request false") {
		t.Errorf("going back to the server's certificate asked %s", since)
	}
	wantAll(t, alice.get(sslPage).Body.String(), `value="server" checked`)
	wantLogged(t, panel, "the certificate jobs",
		did("Create certificate for alice.example.org", "alice", "alice"), did("Use the server's certificate for alice.example.org", "alice", "alice"))
}

// Rule: Save with Let's Encrypt asks for the names that point here and serves the certificate,
// after which the card has "Renew now"; a try that fails keeps the certificate, says "Renewal
// failed" and shows certbot's lines with every byte outside 0x20 to 0x7E as "?". The first job
// is "Request certificate for", a later one "Renew certificate for".
func TestLetsEncryptOnSSLCertificates(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(sslPage, url.Values{"choice": {"lets_encrypt"}}), sslPage+"?notice=certificate-issued")
	since := panel.askedSince(asked)
	if !strings.HasPrefix(since, "request certificate for alice.example.org, site of alice.example.org") || !strings.HasSuffix(since, "reload the web server") {
		t.Errorf("Let's Encrypt asked %s", since)
	}
	issued := alice.get(sslPage + "?notice=certificate-issued").Body.String()
	wantAll(t, issued, "Certificate issued")
	wantInOrder(t, issued, "Current certificate", `action="`+sslPage+`/renew"`, "Renew now", statusLabel("pf-m-green", "Valid"), "R11",
		"Not covered: www.alice.example.org.", `value="lets_encrypt" checked`)

	panel.rootService.failRequestCertificate = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	failed := alice.post(sslPage+"/renew", nil)
	wantStatus(t, failed, statusRefusedForm)
	wantAll(t, failed.Body.String(), "Let&#39;s Encrypt did not issue the certificate.")
	wantInOrder(t, alice.get(sslPage).Body.String(), statusLabel("pf-m-red", "Renewal failed"), "R11",
		"Let&#39;s Encrypt did not issue the certificate.", "Challenge failed for www.example.org\nbad byte ? here", `value="lets_encrypt" checked`)
	wantLogged(t, panel, "the jobs of Let's Encrypt",
		did("Request certificate for alice.example.org", "alice", "alice"), logged{What: "Renew certificate for alice.example.org", For: "alice", StartedBy: "alice", Result: activity.Failed})
}

// Rule: a certificate request is shown on its page with no key, the page is not there while no
// request waits, and Create a certificate and Paste a certificate and key then name its day.
func TestCertificateRequestPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()
	wantStatus(t, alice.get(requestPage), http.StatusNotFound)

	refused := alice.post(createPage, url.Values{"kind": {"request"}, "country": {"NLD"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("country"))

	wantRedirect(t, alice.post(createPage, subjectFields("request")), requestPage+"?notice=certificate-request-created")
	request := alice.get(requestPage).Body.String()
	wantInOrder(t, request, "Send this text to the certificate authority.", "-----BEGIN CERTIFICATE REQUEST-----", "Back to SSL certificates")
	wantNone(t, request, "PRIVATE KEY", "Copy")
	today := dateText(time.Now())
	wantAll(t, alice.get(createPage+"?kind=request").Body.String(), "This replaces the request of "+today+".")
	wantAll(t, alice.get(pastePage).Body.String(), "For the request of "+today+", paste the certificate alone.")
	wantAll(t, alice.get(sslPage).Body.String(), "A certificate request of "+today+" waits", `href="`+requestPage+`"`)
}

// Rule: no answer to a paste holds the text that was sent: not a paste the panel refuses, not one
// the root service refuses, and the box is empty again.
func TestARefusedPasteIsNotSentBack(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()
	asked := panel.rootService.requests()

	forOtherName := pairFor(t, "shop.example.net")
	refused := alice.post(pastePage, url.Values{"text": {forOtherName}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("text"), "The certificate is for none of this domain&#39;s names.")
	wantNone(t, refused.Body.String(), "PRIVATE KEY", "BEGIN CERTIFICATE", pemLine(forOtherName))
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("a paste the panel refused reached the root service: %s", since)
	}

	panel.rootService.failStoreCertificate = &rootapi.RefusedError{Reason: rootapi.CodeInvalid}
	valid := pairFor(t, "alice.example.org")
	refused = alice.post(pastePage, url.Values{"text": {valid}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("text"), "The key does not belong to the certificate.")
	wantNone(t, refused.Body.String(), "PRIVATE KEY", "BEGIN CERTIFICATE", pemLine(valid))

	panel.rootService.failStoreCertificate = nil
	wantRedirect(t, alice.post(pastePage, url.Values{"text": {valid}}), sslPage+"?notice=certificate-stored")
	wantAll(t, alice.get(sslPage).Body.String(), `value="pasted" checked`, "Some Authority")
}

// Rule: no form shows a private key again, whichever field it was typed into: the CA box, a path
// of Site redirection, a field of Create a certificate; a file's text in the editor is shown whole.
func TestAPrivateKeyIsNotShownAgainInAnyForm(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()
	pair := pairFor(t, "alice.example.org")
	key := pair[:strings.Index(pair, "-----BEGIN CERTIFICATE-----")]
	wantRedirect(t, alice.post(pastePage, url.Values{"text": {pair}}), sslPage+"?notice=certificate-stored")

	authorities := alice.post(authoritiesPage, url.Values{"use": {"on"}, "text": {key}})
	wantStatus(t, authorities, statusRefusedForm)
	wantNone(t, authorities.Body.String(), "PRIVATE KEY", pemLine(key))

	redirect := alice.post("/user/domains/alice.example.org/redirects/add", url.Values{"path": {key}, "destination": {"https://alice.example.org/"}, "code": {"301"}})
	wantStatus(t, redirect, statusRefusedForm)
	wantNone(t, redirect.Body.String(), "PRIVATE KEY", pemLine(key))

	fields := subjectFields("self-signed")
	fields.Set("company", pemLine(key))
	fields.Set("common_name", "shop.example.net")
	created := alice.post(createPage, fields)
	wantStatus(t, created, statusRefusedForm)
	wantAll(t, created.Body.String(), fieldErrorMark("common_name"), `value="shop.example.net"`)
	wantNone(t, created.Body.String(), pemLine(key))

	fileText := Field{Kind: Textarea, Value: key, IsFileText: true}
	if fileText.ShownValue() != key {
		t.Error("the editor would not show a file that holds a key, and its next save would empty it")
	}
}

// pemLine is the second line of a pasted text, a line of the key's own bytes.
func pemLine(text string) string {
	return strings.Split(text, "\n")[1]
}

// Rule: CA root certificate offers its form for a pasted pair alone, and refuses the POST with
// 422 for any other; unticked sends no text, ticked with an empty box is refused.
func TestCARootCertificatePage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()

	page := alice.get(authoritiesPage).Body.String()
	wantAll(t, page, "A CA certificate belongs to a pasted certificate.")
	wantNone(t, page, "Use a CA cert.")
	wantStatus(t, alice.post(authoritiesPage, url.Values{"use": {"on"}, "text": {"CA"}}), statusRefusedForm)

	wantRedirect(t, alice.post(pastePage, url.Values{"text": {pairFor(t, "alice.example.org")}}), sslPage+"?notice=certificate-stored")
	wantInOrder(t, alice.get(authoritiesPage).Body.String(), "Use a CA cert.", "Also called a CA bundle.", "CA TEXT</textarea>")
	empty := alice.post(authoritiesPage, url.Values{"use": {"on"}, "text": {" "}})
	wantStatus(t, empty, statusRefusedForm)
	wantAll(t, empty.Body.String(), "Paste the CA certificate, or untick Use a CA cert.")

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(authoritiesPage, url.Values{"text": {"ignored"}}), sslPage+"?notice=ca-certificates-stored")
	if since := panel.askedSince(asked); !strings.HasPrefix(since, "store CA certificates of alice.example.org") {
		t.Errorf("unticked asked %s", since)
	}
}

// Rule: the row http://* to https://* of Site redirection is refused while the domain serves the
// server's certificate, listed and deleted with the other rows once it serves its own; while it
// is there, SSL certificates refuses the server's certificate and says that the names the
// certificate lacks are not sent to https.
func TestRedirectToHTTPS(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()
	const redirectsPage = "/user/domains/alice.example.org/redirects"
	toHTTPS := url.Values{"path": {"http://*"}, "destination": {"https://*"}, "code": {"301"}}

	refused := alice.post(redirectsPage+"/add", toHTTPS)
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "Choose a certificate for this domain first.")

	wantRedirect(t, alice.post(createPage, subjectFields("self-signed")), sslPage+"?notice=certificate-created")
	wantStatus(t, alice.post(redirectsPage+"/add", toHTTPS), http.StatusSeeOther)
	wantInOrder(t, alice.get(redirectsPage).Body.String(),
		rowOf("http://*"), cellOf("From", "http://*"), cellOf("To", "https://*"), cellOf("Kind", "Permanent (301)"))

	if _, err := panel.database.Exec("INSERT INTO subdomains (domain, label) VALUES ('alice.example.org', 'blog')"); err != nil {
		t.Fatal(err)
	}
	wantAll(t, alice.get(sslPage).Body.String(), "Not covered: blog.alice.example.org. These names are not sent to https.")
	asked := panel.rootService.requests()
	kept := alice.post(sslPage, url.Values{"choice": {"server"}})
	wantStatus(t, kept, statusRefusedForm)
	wantAll(t, kept.Body.String(), "Remove the redirect from http to https first.")
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("the refused choice asked the root service %s", since)
	}

	wantStatus(t, alice.post(redirectsPage+"/delete", url.Values{"ticked": {"http://*"}}), http.StatusSeeOther)
	wantNone(t, alice.get(redirectsPage).Body.String(), rowOf("http://*"))
	wantAll(t, alice.get(sslPage).Body.String(), "Not covered: blog.alice.example.org.")
	wantNone(t, alice.get(sslPage).Body.String(), "These names are not sent to https.")
}

// Rule: a certificate pasted without its key is refused, and the box is empty again.
func TestARefusedPasteOfACertificateAloneIsNotSentBack(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.giveAliceSSL()
	pair := pairFor(t, "alice.example.org")
	certificateAlone := pair[strings.Index(pair, "-----BEGIN CERTIFICATE-----"):]

	refused := alice.post(pastePage, url.Values{"text": {certificateAlone}})

	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("text"))
	wantNone(t, refused.Body.String(), "BEGIN CERTIFICATE", pemLine(certificateAlone))
}
