package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/usage"
)

// fakeProcessesRoot stands in for the root service's read and stop of processes: it answers the
// processes the test set, records the stops it was asked and answers stopErr to them.
type fakeProcessesRoot struct {
	lock      sync.Mutex
	processes rootapi.Processes
	stops     []rootapi.StopProcessFields
	stopErr   error
}

func (fake *fakeProcessesRoot) ReadProcesses(context.Context) (rootapi.Processes, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.processes, nil
}

func (fake *fakeProcessesRoot) StopProcess(_ context.Context, fields rootapi.StopProcessFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.stops = append(fake.stops, fields)
	return nil, fake.stopErr
}

func (fake *fakeProcessesRoot) set(processes rootapi.Processes) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.processes = processes
}

func (fake *fakeProcessesRoot) stopsAsked() []rootapi.StopProcessFields {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.stops
}

// The processes of the test panels' servers: a php import of alice, a cron job of bobby, the
// database server of the system user mysql, and a command with markup in it.
var (
	aliceImport = rootapi.ProcessEntry{ID: 48213, Start: 900, Uid: 1001, User: "alice", IsPanelAccount: true, Ticks: 0,
		ResidentBytes: 50 << 20, Command: "php import.php"}
	bobbyCron = rootapi.ProcessEntry{ID: 5120, Start: 950, Uid: 1002, User: "bobby", IsPanelAccount: true,
		ResidentBytes: 2 << 20, Command: "wp cron event run"}
	mysqlServer = rootapi.ProcessEntry{ID: 1204, Start: 10, Uid: 110, User: "mysql", ResidentBytes: 400 << 20, Command: "mariadbd"}
	markedUp    = rootapi.ProcessEntry{ID: 7, Start: 20, Uid: 1001, User: "alice", IsPanelAccount: true, Command: "<script>x</script>"}
)

// runningProcesses has the panel's server run the processes, counting them whole.
func (panel *testPanel) runningProcesses(entries ...rootapi.ProcessEntry) {
	perUid := map[uint32]int{}
	for _, entry := range entries {
		perUid[entry.Uid]++
	}
	count := rootapi.ProcessCount{Counted: len(entries)}
	for uid, processes := range perUid {
		count.PerUid = append(count.PerUid, rootapi.UidCount{Uid: uid, Processes: processes})
	}
	panel.processesRoot.set(rootapi.Processes{Entries: entries, ProcessCount: count})
}

func stopFields(entry rootapi.ProcessEntry) url.Values {
	return url.Values{"pid": {strconv.FormatInt(entry.ID, 10)}, "start": {strconv.FormatInt(entry.Start, 10)}}
}

// Rule: 042 lists every process with its user, its command, its share, its memory and how long it
// runs; a process of a panel account has a row menu whose Stop opens a dialog posting its pid
// and start, a process of the system has none; markup in a command is shown as text.
func TestTheProcessesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.runningProcesses(aliceImport, mysqlServer, markedUp)
	page := panel.visitorAs("boss").get("/admin/monitoring/processes")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantAll(t, html, "What runs on the server right now, read again every 5 seconds. A row&#39;s menu stops a process of an account.",
		"<th", "PID", "User", "Command", "Processor", "Memory", "Running for", "Every user", "Most processor first",
		"Most memory first", "Longest running first", `<span class="panel-code-text">php import.php</span>`, "50 MB",
		`command="show-modal" commandfor="stop-process-48213"`, `<form id="stop-process-48213-form" method="post" action="/admin/monitoring/processes/stop">`,
		`<input type="hidden" name="pid" value="48213"><input type="hidden" name="start" value="900">`,
		"Stop process 48213?", "&lt;script&gt;x&lt;/script&gt;", "Read again every 5 seconds")
	wantNone(t, html, "stop-process-1204", "<script>x</script>", "data-follow")
	// The headings wrap in place of being cut with an ellipsis, and only the Command column of
	// long text takes the width left.
	wantAll(t, html, `<thead class="pf-v6-c-table__thead pf-m-wrap">`, `<td class="pf-v6-c-table__td panel-wide-cell" role="cell" data-label="Command">`)

	following := panel.visitorAs("boss").get("/admin/monitoring/processes?follow=1").Body.String()
	wantAll(t, following, "data-follow", "Stop reading again")

	narrowed := panel.visitorAs("boss").get("/admin/monitoring/processes?user=mysql").Body.String()
	wantAll(t, narrowed, "mariadbd")
	wantNone(t, narrowed, "php import.php")
}

// Rule: a user, an order or a time that is not offered is no page.
func TestChoicesThatAreNotOfferedAreNoPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.runningProcesses(aliceImport)
	boss := panel.visitorAs("boss")
	for _, path := range []string{
		"/admin/monitoring/processes?sort=pid",
		"/admin/monitoring/processes?user=nobody",
		"/admin/monitoring/processes?sort=memory&sort=running",
		"/admin/monitoring/accounts?period=year",
		"/admin/monitoring/accounts?reseller=nobody",
		"/admin/monitoring/accounts?sort=load",
	} {
		wantStatus(t, boss.get(path), http.StatusNotFound)
	}
	hostco := panel.visitorAs("hostco")
	for _, path := range []string{"/reseller/usage?month=next", "/reseller/usage?sort=disk"} {
		wantStatus(t, hostco.get(path), http.StatusNotFound)
	}
}

// Rule: a read that counted more processes than it lists says so in a yellow line naming who
// runs the most, its name leading to its account.
func TestACutListSaysWhoRunsTheMost(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.processesRoot.set(rootapi.Processes{
		Entries:      []rootapi.ProcessEntry{aliceImport, mysqlServer},
		ProcessCount: rootapi.ProcessCount{Counted: 6000, IsCountCut: true, PerUid: []rootapi.UidCount{{Uid: 1001, Processes: 4100}, {Uid: 110, Processes: 1}}},
	})
	html := panel.visitorAs("boss").get("/admin/monitoring/processes").Body.String()
	wantAll(t, html, "The server runs 6000 processes. The 2 that used the most processor time are listed. alice runs 4100 of them.",
		`href="/admin/users?q=alice`)
}

// Rule: Stop at Admin level stops the process as its account, as one Activity entry "Stop
// process <pid> of <username>", and comes back to the page reading again with the notice.
func TestStoppingAProcessAtAdminLevel(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.runningProcesses(aliceImport, mysqlServer)
	boss := panel.visitorAs("boss")
	boss.get("/admin/monitoring/processes")
	wantRedirect(t, boss.post("/admin/monitoring/processes/stop", stopFields(aliceImport)),
		"/admin/monitoring/processes?follow=1&notice=process-stopped")
	want := []rootapi.StopProcessFields{{Username: "alice", ID: aliceImport.ID, Start: aliceImport.Start}}
	if got := panel.processesRoot.stopsAsked(); len(got) != 1 || got[0] != want[0] {
		t.Errorf("the stops asked: %v, want %v", got, want)
	}
	wantLogged(t, panel, "a stop", did("Stop process 48213 of alice", "alice", "boss"))
	wantAll(t, boss.get("/admin/monitoring/processes?follow=1&notice=process-stopped").Body.String(), "Process stopped")
}

// Rule: a process of the system, one of another account at User level, one the read does not
// list and a pid that is no number are refused before the root service is asked; a process gone
// by the time of the stop says so.
func TestAStopThatMayNotBeIsRefusedFirst(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.runningProcesses(aliceImport, bobbyCron, mysqlServer)
	boss, alice := panel.visitorAs("boss"), panel.visitorAs("alice")
	boss.get("/admin/monitoring/processes")
	wantStatus(t, boss.post("/admin/monitoring/processes/stop", stopFields(mysqlServer)), http.StatusForbidden)
	wantStatus(t, alice.post("/user/resources/stop", stopFields(bobbyCron)), http.StatusForbidden)
	wantStatus(t, boss.post("/admin/monitoring/processes/stop", url.Values{"pid": {"48213; reboot"}, "start": {"900"}}), http.StatusForbidden)
	gone := aliceImport
	gone.Start++
	answer := boss.post("/admin/monitoring/processes/stop", stopFields(gone))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "This process is no longer running.")
	if asked := panel.processesRoot.stopsAsked(); len(asked) != 0 {
		t.Fatalf("the root service was asked %v", asked)
	}
	wantLogged(t, panel, "refused stops")

	panel.processesRoot.stopErr = &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	answer = alice.post("/user/resources/stop", stopFields(aliceImport))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "This process is no longer running.")
}

// Rule: 092 shows the account's three charts and only its own processes, each with Stop; its
// Stop comes back to the page with the notice.
func TestTheResourceUsagePage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.runningProcesses(aliceImport, bobbyCron, mysqlServer)
	alice := panel.visitorAs("alice")
	html := alice.get("/user/resources").Body.String()
	wantAll(t, html, "What your account uses of the server, over the last 24 hours. A site that often has all its PHP workers busy feels slow to visitors.",
		"Processor time", "0 min today", "Memory", "PHP workers", "Running now", "php import.php",
		`action="/user/resources/stop"`)
	wantNone(t, html, "wp cron event run", "mariadbd", ">User<")
	wantRedirect(t, alice.post("/user/resources/stop", stopFields(aliceImport)), "/user/resources?notice=process-stopped")
	wantLogged(t, panel, "a stop of her own", did("Stop process 48213 of alice", "alice", "alice"))
}

// Rule: 044 has a row for every finished account with its processor time of the days chosen, its
// memory and processes of the last look, its disk writes and its bandwidth.
func TestTheUsageByAccountPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	moment := time.Now().Unix()
	for _, statement := range []string{
		"INSERT INTO server_minutes (moment, processes) VALUES (?, 3)",
		"INSERT INTO account_minutes VALUES ('alice', ?, 1000, 52428800, 3, 0, 0)",
		"INSERT INTO account_days (username, day, processor_milliseconds) VALUES ('alice', date(?, 'unixepoch', 'localtime'), 840000)",
	} {
		if _, err := panel.database.Exec(statement, moment); err != nil {
			t.Fatal(err)
		}
	}
	html := panel.visitorAs("boss").get("/admin/monitoring/accounts?sort=name").Body.String()
	wantAll(t, html, "Which accounts load the server: processor, memory and disk writes next to the bandwidth their package counts.",
		"Account", "Reseller", "Processor time", "Memory now", "Processes", "Disk writes", "Bandwidth",
		"Today", "Yesterday", "Last 7 days", "Last 30 days", "Every reseller", "Most processor time first", "By name")
	wantInOrder(t, html, `href="/admin/users?q=alice`, "hostco", "14 min", "50 MB", `href="/admin/users?q=carol`, `href="/admin/resellers/hostco"`)
	wantNone(t, html, "Find")
}

// Rule: 078 lists only the reseller's own users, with their bandwidth and disk space against
// their limits and their state.
func TestTheUsageByUserPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	html := panel.visitorAs("hostco").get("/reseller/usage").Body.String()
	wantAll(t, html, "Which of your users come close to their package. A user gets a message at 75% of the bandwidth and is suspended at 100% until next month.",
		"User", "Bandwidth", "Disk space", "Processor time today", "Mail sent today", "State",
		"This month", "Last month", "Closest to its limits first", `href="/reseller/users/alice"`, "Fine")
	wantNone(t, html, "bobby", "carol")
}

// Rule: a user kept out is Suspended; one whose bandwidth or disk space reaches 75 % of its limit
// this month is Near its limits; an unlimited figure counts for nothing; the rest is Fine.
func TestTheStateOfAUserOfUsageByUser(t *testing.T) {
	t.Parallel()
	const megabyte = 1 << 20
	limits := accounts.Limits{BandwidthMB: accounts.Limit{Value: 1000}, DiskSpaceMB: accounts.Limit{Unlimited: true}}
	for _, test := range []struct {
		name      string
		used      usage.Usage
		isKeptOut bool
		want      Status
	}{
		{"below the mark", usage.Usage{Bandwidth: usage.Figure{Bytes: 749 * megabyte}}, false, Fine},
		{"at the mark", usage.Usage{Bandwidth: usage.Figure{Bytes: 750 * megabyte}}, false, NearItsLimits},
		{"unlimited disk space", usage.Usage{Disk: usage.Figure{Bytes: 1 << 40}}, false, Fine},
		{"kept out", usage.Usage{}, true, Suspended},
	} {
		share, hasLimit := limitShare(test.used, limits)
		row := userUsage{isKeptOut: test.isKeptOut, limitShare: share, hasLimit: hasLimit}
		if got := userUsageState(row); got != test.want {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
}
