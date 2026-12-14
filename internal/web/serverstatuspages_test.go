package web

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
)

// putSiteDay stores a domain's row of today as the look writes it.
func (panel *testPanel) putSiteDay(domain string, day time.Time, requests, errors, bytes, microseconds, withTime, minutesAtLimit int64) {
	panel.t.Helper()
	const statement = "INSERT INTO site_days VALUES (?, ?, ?, ?, ?, ?, ?, ?)"
	if _, err := panel.database.Exec(statement, domain, day.Format(time.DateOnly), requests, errors, bytes, microseconds, withTime, minutesAtLimit); err != nil {
		panel.t.Fatal(err)
	}
}

func poolWorker(id int64, user string, uid uint32, domain string) rootapi.ProcessEntry {
	return rootapi.ProcessEntry{ID: id, Start: 100, Uid: uid, User: user, IsPanelAccount: true, Command: "php-fpm: pool panel-" + domain + "  "}
}

// redLabel is a value shown as a red label.
func redLabel(text string) string {
	return `<span class="pf-v6-c-label pf-m-filled pf-m-red"><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">` + text + `</span>`
}

// Rule: 053 as drawn, with the plan's differences: three charts (requests a second, busy workers
// of the limit mpm_event.conf names, the share answered with an error); the 20 busiest sites of
// today with their errors (red from 1 %), answer time and bandwidth; a row per finished domain
// whose pool has a worker now or was at its limit today, "domain (account)", PHP 8.5, "3 of 5"
// and the minutes at the limit. Workers another account runs under the pool's name count for no
// pool.
func TestTheWebServerStatusPage(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	panel.aliceWithDomains("shop.example.org", "quiet.example.org", "calm.example.org")
	last := clock.Now().Truncate(time.Minute).Add(-time.Minute)
	peak := last.Add(-30 * time.Minute)
	panel.putServerMinute(peak, map[string]int64{"requests": 31 * 60, "errors": 76, "busy_workers": 96})
	panel.putServerMinute(last, map[string]int64{"requests": 18 * 60, "errors": 2, "busy_workers": 22})
	panel.monitoredMachine["etc/apache2/mods-enabled/mpm_event.conf"] = &fstest.MapFile{Data: []byte("<IfModule mpm_event_module>\n\tMaxRequestWorkers\t  150\n</IfModule>\n")}
	today := clock.Now()
	panel.putSiteDay("shop.example.org", today, 412300, 16904, 5261334937, 380*1000*1000, 1000, 38)
	panel.putSiteDay("quiet.example.org", today, 4912, 0, 600, 182*1000*4912, 4912, 0)
	panel.runningProcesses(
		poolWorker(10, "alice", 1001, "shop.example.org"), poolWorker(11, "alice", 1001, "shop.example.org"),
		poolWorker(12, "alice", 1001, "shop.example.org"), poolWorker(13, "alice", 1001, "quiet.example.org"),
		poolWorker(14, "bobby", 1002, "calm.example.org"),
	)
	at := peak.In(time.Local).Format("15:04")
	page := panel.visitorAs("boss").get("/admin/monitoring/web-server")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantInOrder(t, html,
		`<a href="/admin/monitoring" class="pf-v6-c-breadcrumb__link">Monitoring</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Web server status</h1>`,
		"How busy the web server and PHP are. A pool that reaches its limit makes that account&#39;s sites wait.</p>",
		`<span class="pf-v6-c-menu-toggle__text">Last 24 hours</span>`,
		chartCardOf("Requests", "18 a second"), "Peak 31 a second at "+at,
		chartCardOf("Busy workers", "22 of 150"), "Peak 96 at "+at,
		chartCardOf("Answered with an error", "0.2%"), "Peak 4.1% at "+at,
		"Busiest sites", "Site", "Owner", "Requests today", "Errors", "Answer time", "Bandwidth today",
		"shop.example.org", "alice", "412300", redLabel("4.1%"), "380 ms", carerules.SizeText(5261334937),
		"quiet.example.org", "alice", "4912", "0.0%", "182 ms", carerules.SizeText(600),
		"PHP pools", "PHP pool", "PHP", "Workers", "At its limit",
		"quiet.example.org (alice)", "8.5", "1 of 5", "Never",
		"shop.example.org (alice)", "8.5", "3 of 5", redLabel("38 minutes today"),
	)
	wantNone(t, html, "calm.example.org (alice)", "Slow requests today", "Reached its limit")

	without := newPopulatedPanel(t)
	empty := without.visitorAs("boss").get("/admin/monitoring/web-server").Body.String()
	wantAll(t, empty, chartCardOf("Busy workers", "-"), "No site was asked for anything today.", "No PHP pool runs a worker now or reached its limit today.")
}

// runningStatements is MariaDB as 054 is drawn: two statements of panel users and one of root,
// of 47 that run, and two databases.
var runningStatements = rootapi.DatabaseStatus{
	ThreadsConnected: 14, MaxConnections: 151, LongQueryMicroseconds: 2000000, UptimeSeconds: 600,
	Queries: []rootapi.RunningQuery{
		{ID: 88121, User: "alice_shop", Database: "alice_shop", Seconds: 48, Query: "UPDATE products SET stock = stock - 1 WHERE sku IN (<b>)"},
		{ID: 88140, User: "root", Database: "", Seconds: 3, Query: "SELECT 1"},
		{ID: 88150, User: "alice_site", Database: "alice_site", Seconds: 0, Query: "SELECT option_value FROM wp_options WHERE autoload = 'yes'"},
	},
	QueriesRunning: 47,
	Sizes:          []rootapi.SchemaSize{{Name: "alice_shop", Tables: 212, Bytes: 2040109465}, {Name: "alice_site", Tables: 14, Bytes: 192937984}},
}

// Rule: 054 as drawn, with the plan's differences: the description takes its seconds from the
// server; the connections of the last look of the most allowed, queries a second, slow queries of
// the last 60 minutes; the statements that run, cut with their total, a statement of a panel user
// with Stop and root's without; the largest databases with their owners and no slow queries.
func TestTheDatabaseServerStatusPage(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	panel.rootService.databaseStatus = runningStatements
	last := clock.Now().Truncate(time.Minute).Add(-time.Minute)
	peak := last.Add(-30 * time.Minute)
	panel.putServerMinute(last.Add(-2*time.Hour), map[string]int64{"slow_queries": 3})
	panel.putServerMinute(peak, map[string]int64{"database_connections": 61, "queries": 1900 * 60, "slow_queries": 10})
	panel.putServerMinute(last, map[string]int64{"database_connections": 14, "queries": 420 * 60, "slow_queries": 1})
	at := peak.In(time.Local).Format("15:04")
	page := panel.visitorAs("boss").get("/admin/monitoring/database-server")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantInOrder(t, html,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Database server status</h1>`,
		"A slow query is one that takes more than 2 seconds. A row&#39;s menu under Running now stops the query.</p>",
		chartCardOf("Connections", "14 of 151"), "Peak 61 at "+at,
		chartCardOf("Queries", "420 a second"), "Peak 1900 a second at "+at,
		chartCardOf("Slow queries", "11 this hour"), "Peak 600 an hour at "+at,
		"Running now", "47 statements run; the 3 running longest are listed.",
		"ID", "User", "Database", "For", "Query",
		"88121", "alice_shop", "48 s", `<span class="panel-code-text">UPDATE products SET stock = stock - 1 WHERE sku IN (&lt;b&gt;)</span>`,
		"88140", "root", "SELECT 1", "88150", "alice_site",
		"Largest databases", "Database", "Owner", "Size", "Tables",
		"alice_shop", "alice", carerules.SizeText(2040109465), "212", "alice_site", "alice", "14",
		"Stop query 88121?", `<form id="stop-query-88121-form" method="post" action="/admin/monitoring/database-server/stop-query">`,
		`<input type="hidden" name="id" value="88121">`,
	)
	wantNone(t, html, "stop-query-88140", "Slow queries today", "<b>")

	panel.rootService.failDatabaseStatus = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	without := panel.visitorAs("boss").get("/admin/monitoring/database-server")
	wantStatus(t, without, http.StatusOK)
	wantAll(t, without.Body.String(), "The database server is not installed.", chartCardOf("Connections", "14"))
	wantNone(t, without.Body.String(), `<h2 class="pf-v6-c-title pf-m-xl">Running now</h2>`, "Largest databases")
}

// Rule: Stop ends a listed statement of a panel user as one Activity entry "Stop query <id> of
// <user>" about the server, and comes back with the notice.
func TestStoppingAQuery(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDatabases("shop")
	soFar := len(panel.logged())
	panel.rootService.databaseStatus = runningStatements
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/monitoring/database-server/stop-query", url.Values{"id": {"88121"}}),
		"/admin/monitoring/database-server?notice=query-stopped")
	wantAll(t, panel.rootService.requests(), "stop database query 88121")
	wantLoggedNext(t, panel, soFar, "a stop", did("Stop query 88121 of alice_shop", "Server", "boss"))
	wantAll(t, boss.get("/admin/monitoring/database-server?notice=query-stopped").Body.String(), "Query stopped", "Its connection stays open.")
}

// Rule: an ID that is no whole number from 1 on and a statement of a user the panel did not make
// (root, one made by plain SQL, MariaDB's event_scheduler) are refused before the root service is
// asked to stop anything; a statement the read does not list, or that ended by the stop, is no
// longer running.
func TestAQueryStopThatMayNotBeIsRefusedFirst(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDatabases("shop", "site")
	panel.rootService.databaseStatus = runningStatements
	panel.rootService.databaseStatus.Queries = append(slices.Clone(runningStatements.Queries),
		rootapi.RunningQuery{ID: 88160, User: "alice_other"}, rootapi.RunningQuery{ID: 88170, User: "event_scheduler"})
	boss := panel.visitorAs("boss")
	for _, id := range []string{"", "0", "-1", "088121", "88121; KILL 1", "9223372036854775808", "88140", "88160", "88170"} {
		wantStatus(t, boss.post("/admin/monitoring/database-server/stop-query", url.Values{"id": {id}}), http.StatusForbidden)
	}
	answer := boss.post("/admin/monitoring/database-server/stop-query", url.Values{"id": {"99999"}})
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "This query is no longer running.")
	wantNone(t, panel.rootService.requests(), "stop database query")

	panel.rootService.failStopQuery = &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	answer = boss.post("/admin/monitoring/database-server/stop-query", url.Values{"id": {"88150"}})
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "This query is no longer running.")
}

// Rule: 092's PHP workers say how long one of the account's pools had all its workers today.
func TestTheResourceUsagePageSaysWhenAPoolReachedItsLimit(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	alice := panel.aliceWithDomains("shop.example.org", "quiet.example.org")
	panel.putServerMinute(clock.Now().Truncate(time.Minute).Add(-time.Minute), map[string]int64{"processes": 3})
	wantAll(t, alice.get("/user/resources").Body.String(), "Reached the limit: never")
	panel.putSiteDay("shop.example.org", clock.Now(), 0, 0, 0, 0, 0, 38)
	panel.putSiteDay("quiet.example.org", clock.Now(), 0, 0, 0, 0, 0, 2)
	wantAll(t, alice.get("/user/resources").Body.String(), "Reached the limit: 38 minutes today")
}
