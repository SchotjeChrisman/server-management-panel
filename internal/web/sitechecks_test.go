package web

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/checks"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/sites"
)

// testSiteAddress is the address every test panel holds for each of its sites.
var testSiteAddress = netip.MustParseAddr("192.0.2.10")

// noNames is a resolver that finds no name.
type noNames struct{}

func (noNames) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}
func (noNames) LookupCNAME(_ context.Context, host string) (string, error) {
	return "", &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}
func (noNames) LookupMX(context.Context, string) ([]*net.MX, error) { return nil, nil }
func (noNames) LookupNS(context.Context, string) ([]*net.NS, error) { return nil, nil }
func (noNames) LookupTXT(context.Context, string) ([]string, error) { return nil, nil }

// testCheckReach is the reach of a test panel's checks: its domains answer on their names at
// testSiteAddress, nothing answers a connection, no name is found, pinging is refused and no mail
// leaves.
func testCheckReach(domains *sites.Service) checks.Reach {
	return checks.Reach{
		OwnNames: func() []string { return []string{panelHostname} },
		Sites: func(ctx context.Context) (map[string]checks.Site, error) {
			all, err := domains.All(ctx)
			if err != nil {
				return nil, err
			}
			sitesByName := map[string]checks.Site{}
			for _, domain := range all {
				site := checks.Site{Domain: domain.Name, Username: domain.Username, Address: testSiteAddress, IsSuspended: domain.Suspended}
				sitesByName[domain.Name], sitesByName["www."+domain.Name] = site, site
			}
			return sitesByName, nil
		},
		Resolver: noNames{},
		Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
		},
		Ping:     func(context.Context, netip.Addr) error { return checks.ErrNoPing },
		MayPing:  func() bool { return false },
		SendMail: func(context.Context, string, string, string) error { return nil },
		After:    time.After,
	}
}

const (
	siteChecksPath      = "/admin/monitoring/checks"
	monitoringOfAlice   = "/user/domains/alice.example.org/monitoring"
	aliceChecksPath     = monitoringOfAlice + "/checks"
	fieldsOfAnotherKind = "host"
	checkPageText       = "status: ok"
)

func checkFormFields(name, address string) url.Values {
	return url.Values{
		paramKind: {"web"}, checks.FieldName: {name}, checks.FieldEvery: {"60"}, checks.FieldSeconds: {"10"}, checks.FieldFailures: {"2"},
		checks.FieldAddress: {address}, checks.FieldExpectedStatus: {"200"}, checks.FieldPageText: {checkPageText},
	}
}

// Rule: an admin adds a check of each kind, sees it on 045 and 046, edits and pauses it, and only
// pauses and deletes a user's check; each change is an Activity entry.
func TestTheSiteChecksOfAdminLevel(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	boss := panel.visitorAs("boss")

	wantInOrder(t, boss.get(siteChecksPath+"/add").Body.String(),
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Add check</h1>`, `name="kind"`, `<option value="dns"`, "Choose",
		"Other kinds: an open port, a ping and a DNS record.",
		`name="name"`, `name="every"`, `<option value="60" selected>Minute</option>`, `name="address"`, `name="expected-status" value="200"`,
		`name="seconds" value="10"`, `name="page-text"`, "Catches a page that answers but shows an error.",
		`<option value="2" selected>2 failures in a row</option>`, "Warn when the certificate has less than 14 days left",
		`formaction="/admin/monitoring/checks/test"`)
	wantAll(t, boss.get(siteChecksPath+"/add").Body.String(), `name="kind" value="web"`)
	wantInOrder(t, boss.get(siteChecksPath+"/add?kind=port").Body.String(), `name="host"`, `name="port"`)
	wantNone(t, boss.get(siteChecksPath+"/add?kind=port").Body.String(), `name="address"`)

	soFar := len(panel.logged())
	wantRedirect(t, boss.post(siteChecksPath+"/add", checkFormFields("API answers", "https://api.shop.example.net/health")), siteChecksPath+"/1?notice=check-added")
	port := url.Values{paramKind: {"port"}, checks.FieldName: {"Mail is accepted"}, checks.FieldEvery: {"300"}, checks.FieldSeconds: {"5"}, checks.FieldFailures: {"1"},
		checks.FieldHost: {"mail.example.net"}, checks.FieldPort: {"25"}}
	wantRedirect(t, boss.post(siteChecksPath+"/add", port), siteChecksPath+"/2?notice=check-added")
	mixed := checkFormFields("Mixed", "https://shop.example.net/")
	mixed.Set(paramKind, "port")
	wantStatus(t, boss.post(siteChecksPath+"/add", mixed), http.StatusForbidden)
	wantStatus(t, boss.post(siteChecksPath+"/add", checkFormFields("Own", "https://"+panelHostname+"/")), statusRefusedForm)
	wantRedirect(t, alice.post(aliceChecksPath+"/add", checkFormFields("Home answers", "https://www.alice.example.org/")), monitoringOfAlice+"?check=3&notice=check-added")
	soFar = wantLoggedNext(t, panel, soFar, "adding checks",
		did("Add check API answers", "Server", "boss"), did("Add check Mail is accepted", "Server", "boss"), did("Add check Home answers", "alice", "alice"))

	wantInOrder(t, boss.get(siteChecksPath).Body.String(),
		`<a class="pf-v6-c-button pf-m-primary" href="/admin/monitoring/checks/add">`,
		`scope="col">Check</th>`, `scope="col">Watches</th>`, `scope="col">Status</th>`, `scope="col">Answer time</th>`,
		`scope="col">Last 30 days</th>`, `scope="col">Uptime</th>`,
		`<a href="/admin/monitoring/checks/1">API answers</a>`, "https://api.shop.example.net/health", "Not checked yet", cellOf("Uptime", "100%"),
		`<a href="/admin/monitoring/checks/2">Mail is accepted</a>`, "mail.example.net, port 25",
		`<a href="/admin/monitoring/checks/3">Home answers (alice)</a>`, "https://www.alice.example.org/",
		"A check runs on this server, so it cannot tell that the server itself is unreachable. Alert rules has a heartbeat for that.")

	wantInOrder(t, boss.get(siteChecksPath+"/1").Body.String(),
		`<a href="/admin/monitoring/checks" class="pf-v6-c-breadcrumb__link">Site checks</a>`, "API answers",
		`href="/admin/monitoring/checks/1/edit"`, `action="/admin/monitoring/checks/pause"`, `name="check" value="1"`,
		"https://api.shop.example.net/health · every minute · expects status 200 and the text status: ok",
		"Answer time", "Uptime since ", "No outage", "Certificate", "Answer time, last 24 hours", "Last 30 days",
		"Outages", "No outage in the last 30 days.")
	wantInOrder(t, boss.get(siteChecksPath+"/1/edit").Body.String(),
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Edit check</h1>`, `name="check" value="1"`, `name="name" value="API answers"`,
		`name="address" value="https://api.shop.example.net/health"`, `commandfor="delete-check-1"`,
		`<dialog class="pf-v6-c-modal-box pf-m-sm" id="delete-check-1"`, `action="/admin/monitoring/checks/delete"`)
	// Delete asks first: no button posts the edit form to the delete route.
	wantNone(t, boss.get(siteChecksPath+"/1/edit").Body.String(), `formaction="/admin/monitoring/checks/delete"`)

	changed := checkFormFields("API health", "https://api.shop.example.net/health")
	changed.Set(paramCheck, "1")
	wantRedirect(t, boss.post(siteChecksPath+"/1/edit", changed), siteChecksPath+"/1?notice=check-saved")
	checkOne := url.Values{paramCheck: {"1"}}
	wantRedirect(t, boss.post(siteChecksPath+"/pause", checkOne), siteChecksPath+"/1?notice=check-paused")
	wantAll(t, boss.get(siteChecksPath+"/1").Body.String(), "API health", "Paused", "Resume")
	wantRedirect(t, boss.post(siteChecksPath+"/pause", checkOne), siteChecksPath+"/1?notice=check-resumed")

	// A user's check stays under the user's rule: an admin sees and stops it, and cannot change it.
	wantNone(t, boss.get(siteChecksPath+"/3").Body.String(), `href="/admin/monitoring/checks/3/edit"`)
	wantStatus(t, boss.get(siteChecksPath+"/3/edit"), http.StatusNotFound)
	wantStatus(t, boss.post(siteChecksPath+"/3/edit", checkFormFields("Taken", "https://www.alice.example.org/")), http.StatusForbidden)
	wantStatus(t, boss.post(siteChecksPath+"/test", url.Values{paramCheck: {"3"}}), http.StatusForbidden)
	wantRedirect(t, boss.post(siteChecksPath+"/pause", url.Values{paramCheck: {"3"}}), siteChecksPath+"/3?notice=check-paused")
	wantRedirect(t, boss.post(siteChecksPath+"/delete", url.Values{paramCheck: {"3"}}), siteChecksPath+"?notice=check-deleted")
	wantStatus(t, boss.get(siteChecksPath+"/3"), http.StatusNotFound)
	wantStatus(t, boss.post(siteChecksPath+"/delete", url.Values{paramCheck: {"3"}}), http.StatusForbidden)
	wantLoggedNext(t, panel, soFar, "changing checks",
		did("Change check API health", "Server", "boss"), did("Pause check API health", "Server", "boss"), did("Resume check API health", "Server", "boss"),
		did("Pause check Home answers", "alice", "boss"), did("Delete check Home answers", "alice", "boss"))
}

// Rule: "Test now" runs the typed check once under the reach rule, stores nothing, and shows the
// result above the form; a Ping where the server refuses it is refused with its sentence.
func TestTestNowShowsTheResultAboveTheForm(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	answer := boss.post(siteChecksPath+"/test", checkFormFields("", "https://shop.example.net/"))
	wantStatus(t, answer, http.StatusOK)
	wantInOrder(t, answer.Body.String(), "The check fails", "The name was not found.", `name="address" value="https://shop.example.net/"`)
	wantNone(t, boss.get(siteChecksPath).Body.String(), "shop.example.net")

	ping := url.Values{paramKind: {"ping"}, checks.FieldName: {"Ping"}, checks.FieldEvery: {"60"}, checks.FieldSeconds: {"10"}, checks.FieldFailures: {"2"}, checks.FieldHost: {"mail.example.net"}}
	refused := boss.post(siteChecksPath+"/add", ping)
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "This server does not let the panel ping.")
}

// Rule: 093 as drawn: the figures of the domain's first check or the one ?check= names, the list
// with its row menu, the mail tick with the account's address as text, and the line at the foot.
// A user adds checks of its own site only, and touches no other domain's checks.
func TestSiteMonitoringOfAUser(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")

	wantInOrder(t, alice.get(monitoringOfAlice).Body.String(),
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`id="page-title">Site monitoring</h1>`, "Whether your site answers, asked every minute.",
		"Checks", `href="`+aliceChecksPath+`/add"`, "No check yet.",
		`action="`+monitoringOfAlice+`/mail"`, `name="mail" checked`, "Mail me when a check fails", "The mail goes to alice@example.com.",
		"The check runs on the server your site is on.")
	wantAll(t, alice.get("/user?domain=alice.example.org").Body.String(), `<a href="`+monitoringOfAlice+`">Site monitoring</a>`)
	wantNone(t, alice.get(aliceChecksPath+"/add").Body.String(), `aria-label="Kind"`)
	wantStatus(t, alice.get(aliceChecksPath+"/add?kind=port"), http.StatusNotFound)

	wantStatus(t, alice.post(aliceChecksPath+"/add", checkFormFields("Shop", "https://shop.example.org/")), statusRefusedForm)
	wantStatus(t, alice.post(aliceChecksPath+"/add", checkFormFields("Port", "https://alice.example.org:8443/")), statusRefusedForm)
	wantStatus(t, alice.post(aliceChecksPath+"/add", url.Values{paramKind: {"port"}, checks.FieldHost: {"alice.example.org"}, checks.FieldPort: {"22"}}), http.StatusForbidden)
	withHost := checkFormFields("Host", "https://alice.example.org/")
	withHost.Set(fieldsOfAnotherKind, "127.0.0.1")
	wantStatus(t, alice.post(aliceChecksPath+"/add", withHost), http.StatusForbidden)
	wantRedirect(t, alice.post(aliceChecksPath+"/add", checkFormFields("Home answers", "https://alice.example.org/")), monitoringOfAlice+"?check=1&notice=check-added")
	wantRedirect(t, alice.post(aliceChecksPath+"/add", checkFormFields("Contact form loads", "https://alice.example.org/contact")), monitoringOfAlice+"?check=2&notice=check-added")

	wantInOrder(t, alice.get(monitoringOfAlice+"?check=2").Body.String(),
		"Now", "Not asked yet", "Uptime since ", "Certificate", "Answer time, last 24 hours", "Last 30 days",
		`scope="col">Check</th>`, `scope="col">Watches</th>`, `scope="col">Status</th>`, `scope="col">Answer time</th>`,
		`<a href="`+monitoringOfAlice+`?check=1">Home answers</a>`, `href="`+aliceChecksPath+`/1/edit"`, `action="`+aliceChecksPath+`/pause"`, `commandfor="delete-check-1"`,
		`<a href="`+monitoringOfAlice+`?check=2">Contact form loads</a>`, `id="delete-check-1"`, `action="`+aliceChecksPath+`/delete"`)
	wantStatus(t, alice.get(monitoringOfAlice+"?check=9"), http.StatusNotFound)
	wantStatus(t, alice.get("/user/domains/shop.example.org/monitoring?check=1"), http.StatusNotFound)
	wantStatus(t, alice.get("/user/domains/shop.example.org/monitoring/checks/1/edit"), http.StatusNotFound)
	wantStatus(t, alice.post("/user/domains/shop.example.org/monitoring/checks/pause", url.Values{paramCheck: {"1"}}), http.StatusForbidden)
	wantStatus(t, panel.visitorAs("bobby").post(aliceChecksPath+"/pause", url.Values{paramCheck: {"1"}}), http.StatusForbidden)

	wantRedirect(t, alice.post(aliceChecksPath+"/pause", url.Values{paramCheck: {"1"}}), monitoringOfAlice+"?check=1&notice=check-paused")
	wantAll(t, alice.get(monitoringOfAlice).Body.String(), "Paused", "Resume")
	wantRedirect(t, alice.post(aliceChecksPath+"/delete", url.Values{paramCheck: {"2"}}), monitoringOfAlice+"?notice=check-deleted")
	wantRedirect(t, alice.post(monitoringOfAlice+"/mail", url.Values{}), monitoringOfAlice+"?notice=check-mail-saved")
	if isOn, _ := panel.checks.IsMailOn(context.Background(), "alice"); isOn {
		t.Error("the mail is still on after the tick was taken off")
	}

	tested := alice.post(aliceChecksPath+"/test", checkFormFields("", "https://alice.example.org/"))
	wantAll(t, tested.Body.String(), "The check fails", "The connection was refused.")
}

// Rule: a mail the hourly brake held back stands above 093's list with its check and moment.
func TestAHeldMailShowsOnSiteMonitoring(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, alice.post(aliceChecksPath+"/add", checkFormFields("Home answers", "https://alice.example.org/")), monitoringOfAlice+"?check=1&notice=check-added")
	held := time.Date(2026, 12, 14, 14, 2, 0, 0, time.Local)
	if _, err := panel.database.Exec("UPDATE checks SET mail_held_at = ?, mail_held_was_down = 1", held.Unix()); err != nil {
		t.Fatal(err)
	}
	wantAll(t, alice.get(monitoringOfAlice).Body.String(),
		"The mail that Home answers went down at 14:02 was not sent: this server sent as many check mails as it may in an hour.")
	if _, err := panel.database.Exec("UPDATE checks SET mail_held_was_down = 0"); err != nil {
		t.Fatal(err)
	}
	wantAll(t, alice.get(monitoringOfAlice).Body.String(), "The mail that Home answers answered again at 14:02")
}

// Rule: the figures read as the plan words them.
func TestCheckFigureTexts(t *testing.T) {
	failed := checks.Check{Address: monitorrules.Address{Scheme: "https", Host: "api.example.net", Path: "/"}, State: checks.State{HasRun: true, LastResult: checks.Result{Failure: checks.Failure{Reason: checks.ReasonTimeout, First: 10}}}}
	if text := answerTimeText(failed); text != "Timed out" {
		t.Errorf("a run that timed out: %q", text)
	}
	failed.State.LastResult.Failure = checks.Failure{Reason: checks.ReasonStatus, First: 502, Second: 200}
	if text := answerTimeText(failed); text != "Status 502 instead of 200" {
		t.Errorf("a run with a wrong status: %q", text)
	}
	if text := strings.Join([]string{string(checkStatus(failed)), string(checkStatus(checks.Check{IsPaused: true}))}, ","); text != "Up,Paused" {
		t.Errorf("states %q", text)
	}
}
