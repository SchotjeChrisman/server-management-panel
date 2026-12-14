package web

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/ips"
)

const (
	logsPath       = "/user/domains/alice.example.org/logs"
	logBackupsPath = logsPath + "/backups"
)

// writeSiteLog writes a file into the log folder of a domain, as the web server and logrotate do.
func (panel *testPanel) writeSiteLog(domain, name, content string) {
	panel.t.Helper()
	folder := filepath.Join(panel.siteLogs.Path, domain)
	if err := os.MkdirAll(folder, 0o750); err != nil {
		panel.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o640); err != nil {
		panel.t.Fatal(err)
	}
}

// visitLine is a line of an access log as Apache's combined format writes it.
func visitLine(written time.Time, request string) string {
	return `203.0.113.77 - - [` + written.In(serverZone).Format("02/Jan/2006:15:04:05 -0700") + `] "` + request + `" 200 18342 "-" "curl/8.5"`
}

// errorLine is a line of an error log as Apache writes it.
func errorLine(written time.Time, text string) string {
	return "[" + written.In(serverZone).Format("Mon Jan 02 15:04:05.000000 2006") + "] [core:error] [pid 12:tid 34] " + text
}

// asText is how html/template writes a text into a page.
var asText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&#34;", "'", "&#39;", "+", "&#43;")

// logLines is the block of the page that holds these lines of a log and no other.
func logLines(lines ...string) string {
	return `<pre class="pf-v6-c-code-block__pre"><code class="pf-v6-c-code-block__code">` + asText.Replace(strings.Join(lines, "\n")) + `</code></pre>`
}

const noLogLines = `<p class="panel-description">No lines.</p>`

// Logs as drawn on 144, with what the plan changes: the time choices are Last hour, Last 24
// hours and Everything, the choices are sent with a button, and "Follow new lines" loads the
// page again every 5 seconds. The lines are shown escaped inside a pre element.
func TestSiteLogPage(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	alice := panel.aliceWithDomains("alice.example.org")
	wantAll(t, alice.get(logsPath).Body.String(), noLogLines)

	now := clock.Now()
	daysAgo := visitLine(now.Add(-48*time.Hour), "GET /days-ago HTTP/1.1")
	hoursAgo := visitLine(now.Add(-3*time.Hour), "GET /hours-ago HTTP/1.1")
	minutesAgo := visitLine(now.Add(-10*time.Minute), `GET /<script>alert(1)</script>?a=1&b=2 HTTP/1.1`)
	const noMoment = "a line without a moment"
	panel.writeSiteLog("alice.example.org", "access.log", strings.Join([]string{daysAgo, hoursAgo, minutesAgo, noMoment}, "\n")+"\n")
	phpError := errorLine(now.Add(-time.Minute), "AH01071: Got error 'PHP message: PHP Warning:  Undefined variable $x'")
	panel.writeSiteLog("alice.example.org", "error.log", errorLine(now.Add(-2*time.Hour), "an old error")+"\n"+phpError+"\n")

	answer := alice.get(logsPath)
	if refresh := answer.Header().Get("Refresh"); refresh != "" {
		t.Errorf("the page loads itself again without Follow new lines: Refresh: %s", refresh)
	}
	page := answer.Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<a href="/user/domains/alice.example.org/statistics" class="pf-v6-c-breadcrumb__link">Statistics / logs</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Logs</h1>`,
		`<form class="pf-v6-c-form panel-inline-form panel-row-form" method="get" action="`+logsPath+`">`,
		`<select id="field-log" name="log">`, `<option value="visits" selected>Visits</option>`, `<option value="errors">Errors</option>`,
		`<select id="field-time" name="time">`, `<option value="hour" selected>Last hour</option>`, `<option value="day">Last 24 hours</option>`, `<option value="all">Everything</option>`,
		`<input type="text" id="field-q" name="q" value="" placeholder="Only lines containing..." autocomplete="off">`,
		`<input class="pf-v6-c-switch__input" type="checkbox" switch role="switch" id="field-follow" name="follow">`, "Follow new lines",
		`<button class="pf-v6-c-button pf-m-secondary" type="submit">`, "Show",
		logLines(minutesAgo),
	)
	// What a visitor sent is text on the page, never markup.
	wantAll(t, page, `&#34;GET /&lt;script&gt;alert(1)&lt;/script&gt;?a=1&amp;b=2 HTTP/1.1&#34; 200`)
	wantNone(t, page, "<script>alert", "days-ago", "hours-ago", noMoment, `name="site"`)

	wantAll(t, alice.get(logsPath+"?time=day").Body.String(), logLines(hoursAgo, minutesAgo), `<option value="day" selected>`)
	wantAll(t, alice.get(logsPath+"?time=all").Body.String(), logLines(daysAgo, hoursAgo, minutesAgo, noMoment), `<option value="all" selected>`)
	wantAll(t, alice.get(logsPath+"?time=all&q=HOURS-ago").Body.String(), logLines(hoursAgo), `name="q" value="HOURS-ago"`)
	wantAll(t, alice.get(logsPath+"?q=nothing-has-this").Body.String(), noLogLines)

	errors := alice.get(logsPath + "?log=errors").Body.String()
	wantAll(t, errors, logLines(phpError), `<option value="errors" selected>Errors</option>`)
	wantNone(t, errors, "an old error", "curl/8.5")

	following := alice.get(logsPath + "?log=errors&time=all&follow=on")
	if refresh := following.Header().Get("Refresh"); refresh != "5" {
		t.Errorf("with Follow new lines the page has Refresh: %q, want 5", refresh)
	}
	wantAll(t, following.Body.String(), `id="field-follow" name="follow" checked>`, "an old error")

	// A value outside what the page takes counts as not given, a text of 65 characters included.
	for _, address := range []string{"?log=other&time=year", "?time=", "?q=" + strings.Repeat("a", 65), "?log=visits&time=hour&q="} {
		wantAll(t, alice.get(logsPath+address).Body.String(), logLines(minutesAgo), `<option value="visits" selected>`, `<option value="hour" selected>`, `name="q" value=""`)
	}

	// The time choice follows the clock: what was ten minutes ago is out of the last hour
	// later. The session lasts an hour without a request, so the clock stops short of that.
	clock.advance(51 * time.Minute)
	wantAll(t, alice.get(logsPath).Body.String(), noLogLines)
}

// Rule: with site=<label> the page shows the log of that subdomain's own site; a label that is
// no subdomain of the domain is no page.
func TestSiteLogOfASubdomain(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "second.example.org")
	wantStatus(t, alice.post("/user/domains/alice.example.org/subdomains/create", url.Values{"subdomain": {"shop"}}), http.StatusSeeOther)
	wantStatus(t, alice.post("/user/domains/second.example.org/subdomains/create", url.Values{"subdomain": {"docs"}}), http.StatusSeeOther)
	panel.writeSiteLog("alice.example.org", "access.log", "a visit of the domain\n")
	panel.writeSiteLog("alice.example.org", "shop.access.log", "a visit of the shop\n")
	panel.writeSiteLog("alice.example.org", "shop.error.log", "an error of the shop\n")
	panel.writeSiteLog("alice.example.org", "docs.access.log", "left by a subdomain that was deleted\n")

	visits := alice.get(logsPath + "?site=shop&time=all").Body.String()
	wantInOrder(t, visits,
		"The site of the subdomain shop.alice.example.org.</p>",
		`<form class="pf-v6-c-form panel-inline-form panel-row-form" method="get" action="`+logsPath+`">`,
		`<input type="hidden" name="site" value="shop">`,
		logLines("a visit of the shop"),
	)
	wantNone(t, visits, "a visit of the domain")
	wantAll(t, alice.get(logsPath+"?site=shop&time=all&log=errors").Body.String(), logLines("an error of the shop"))
	wantAll(t, alice.get(logsPath+"?time=all").Body.String(), logLines("a visit of the domain"))

	for _, label := range []string{"docs", "nosuch", "..", "../second.example.org/docs", "shop/../shop", "SHOP", "shop.access.log"} {
		wantStatus(t, alice.get(logsPath+"?time=all&site="+url.QueryEscape(label)), http.StatusNotFound)
	}
}

// Backed up logs, which no drawing has: the rotated logs of the domain with size and date,
// each a download. Only a name the page lists is served, as a file to keep.
func TestLogBackupsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantAll(t, alice.get(logBackupsPath).Body.String(), nothingFound)

	const rotated = `203.0.113.77 - - [03/Dec/2026:11:42:07 +0100] "GET /<script>alert(1)</script> HTTP/1.1" 200 5`
	panel.writeSiteLog("alice.example.org", "access.log.1", rotated)
	panel.writeSiteLog("alice.example.org", "error.log.2.gz", strings.Repeat("z", 1536))
	panel.writeSiteLog("alice.example.org", "shop.access.log.1", "")
	for _, notABackup := range []string{"access.log", "error.log", "notes.txt", "access.log.100"} {
		panel.writeSiteLog("alice.example.org", notABackup, "not a backup")
	}
	today := time.Now().In(time.Local).Format("2 January 2006")

	page := alice.get(logBackupsPath).Body.String()
	wantInOrder(t, page,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<a href="/user/domains/alice.example.org/statistics" class="pf-v6-c-breadcrumb__link">Statistics / logs</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Backed up Apache logs</h1>`,
		`scope="col">File</th>`, `scope="col">Size</th>`, `scope="col">Date</th>`,
		cellOf("File", `<a href="`+logBackupsPath+`/access.log.1">access.log.1</a>`), cellOf("Size", strconv.Itoa(len(rotated))+" bytes"), cellOf("Date", today),
		cellOf("File", `<a href="`+logBackupsPath+`/error.log.2.gz">error.log.2.gz</a>`), cellOf("Size", "1.5 KB"),
		cellOf("File", `<a href="`+logBackupsPath+`/shop.access.log.1">shop.access.log.1</a>`), cellOf("Size", "0 bytes"),
	)
	wantNone(t, page, "notes.txt", "access.log.100", `/access.log"`, nothingFound)

	download := alice.get(logBackupsPath + "/access.log.1")
	wantStatus(t, download, http.StatusOK)
	header := download.Header()
	if header.Get("Content-Type") != "application/octet-stream" || header.Get("Content-Disposition") != "attachment; filename=access.log.1" {
		t.Errorf("the download is sent as %q with %q, want a file to keep", header.Get("Content-Type"), header.Get("Content-Disposition"))
	}
	if header.Get("Cache-Control") != "no-store" || header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("the download lacks the headers of every answer: %v", header)
	}
	if download.Body.String() != rotated {
		t.Errorf("the download holds %q, want the file as it is", download.Body.String())
	}

	for _, name := range []string{"access.log", "error.log", "notes.txt", "access.log.100", "access.log.2", "..%2Faccess.log.1", "..%2F..%2Fpanel.db", "access.log.1%00"} {
		answer := alice.get(logBackupsPath + "/" + name)
		wantStatus(t, answer, http.StatusNotFound)
		wantNone(t, answer.Body.String(), "not a backup")
	}
}

// Rule: the statistics, the logs and the backed up logs of a domain are for the account the
// domain belongs to; any other domain is refused, whether another account has it or nobody.
func TestStatisticsAndLogsOfAnotherAccountsDomainAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.putAddress("203.0.113.14", ips.Owned, "boss", "carol")
	if err := panel.sites.Add(context.Background(), panel.account("carol"), "carol.example.org", nil); err != nil {
		t.Fatal(err)
	}
	panel.writeSiteLog("carol.example.org", "access.log", "a visit of carol's site\n")
	panel.writeSiteLog("carol.example.org", "access.log.1", "an old visit of carol's site\n")
	before := panel.state()

	for _, domain := range []string{"carol.example.org", "nobody.example.org", "<b>markup</b>"} {
		under := "/user/domains/" + url.PathEscape(domain)
		for _, page := range []string{"/statistics", "/logs", "/logs?time=all", "/logs/backups", "/logs/backups/access.log.1"} {
			answer := alice.get(under + page)
			wantStatus(t, answer, http.StatusForbidden)
			wantNone(t, answer.Body.String(), "carol's site", "carol@example.com", "<b>markup")
		}
		wantStatus(t, alice.post(under+"/statistics/email", url.Values{"email": {"taken@example.net"}}), http.StatusForbidden)
	}
	// hostco reaches the logs of its user by signing in as it, not from its own account.
	hostco := panel.visitorAs("hostco")
	wantStatus(t, hostco.get(logsPath), http.StatusForbidden)
	wantStatus(t, hostco.get(statisticsPath), http.StatusForbidden)
	wantStatus(t, hostco.post(ownEmailRoute, url.Values{"email": {"taken@example.net"}}), http.StatusForbidden)
	if panel.state() != before {
		t.Error("a refused request changed what is stored")
	}
	wantStatus(t, panel.visitorAs("carol").get("/user/domains/carol.example.org/logs/backups/access.log.1"), http.StatusOK)
}
