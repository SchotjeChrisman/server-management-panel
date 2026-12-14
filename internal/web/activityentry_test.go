package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

// newestEntry returns the entry of the Activity log that began last.
func (panel *testPanel) newestEntry() activity.Entry {
	panel.t.Helper()
	entries, err := panel.activity.Entries(context.Background())
	if err != nil || len(entries) == 0 {
		panel.t.Fatalf("the Activity log has no entry: %v", err)
	}
	return entries[0]
}

func entryPath(entry activity.Entry) string {
	return fmt.Sprintf("/admin/activity/%d", entry.Number)
}

// stepRow is one step on the page of an entry: its phrase and, after it, its label.
func stepRow(phrase, colour, state string) string {
	return "<span>" + phrase + "</span>\n          " + statusLabel(colour, state)
}

const (
	greyLabel  = ""
	stopButton = `<button class="pf-v6-c-button pf-m-secondary pf-m-danger" type="submit">`
)

// Rule: adding a domain is written to Activity with its steps, the root operations of the
// job, and what the root service answered for each. "What" in the list leads to the entry,
// which shows title, result, for whom, who started it, when and how long it took.
func TestActivityEntryOfAJob(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	wantRedirect(t, alice.post("/user/domains/add", domainFields("alice.example.org")), "/user/domains?notice=domain-added")
	wantLogged(t, panel, "a domain added", did("Add domain alice.example.org", "alice", "alice"))
	entry := panel.newestEntry()
	boss := panel.visitorAs("boss")

	wantAll(t, boss.get("/admin/activity").Body.String(),
		`data-label="What"><a href="`+entryPath(entry)+`">Add domain alice.example.org</a></td>`)

	answer := boss.get(entryPath(entry))
	wantStatus(t, answer, http.StatusOK)
	if refresh := answer.Header().Get("Refresh"); refresh != "" {
		t.Errorf("the page of an entry that has ended reloads itself: Refresh: %s", refresh)
	}
	page := answer.Body.String()
	wantInOrder(t, page,
		`<a href="/admin" class="pf-v6-c-breadcrumb__link">Admin level</a>`, `<a href="/admin/activity" class="pf-v6-c-breadcrumb__link">Activity</a>`,
		`id="page-title">Add domain alice.example.org</h1>`, statusLabel("pf-m-green", "Done"),
		"For account alice · started by alice at "+momentText(entry.Started)+" · took 0 seconds",
		`<h2 class="pf-v6-c-card__title-text">Steps</h2>`,
		stepRow("Create folder /home/alice/domains/alice.example.org", "pf-m-green", "Done"),
		stepRow("Write PHP configuration of alice.example.org", "pf-m-green", "Done"),
		stepRow("Reload PHP", "pf-m-green", "Done"),
		stepRow("Write web server configuration of alice.example.org", "pf-m-green", "Done"),
		stepRow("Reload web server", "pf-m-green", "Done"),
		`<h2 class="pf-v6-c-card__title-text">Output</h2>`,
		`<code class="pf-v6-c-code-block__code">[`,
		"] made /home/alice/domains/alice.example.org/public_html</code>",
	)
	wantNone(t, page, stopButton, "/stop", "No output.", "without steps")
}

// Rule: the output of a failed test names files of other accounts, so it stands in the entry
// and on no page of the account; the request leaves that one entry, which says it failed, with
// the step that failed and the steps that were not done.
func TestActivityEntryOfAFailedJob(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.rootService.failReload = &rootapi.RefusedError{Reason: "the web server did not accept its configuration; every file was put back"}

	failed := alice.post("/user/domains/suspend", ticked("alice.example.org"))
	wantStatus(t, failed, http.StatusInternalServerError)
	wantAll(t, failed.Body.String(), "The web server did not accept the change. Nothing was changed.")
	wantNone(t, failed.Body.String(), "AH00526", "panel-secret", "every file was put back")
	wantLogged(t, panel, "a suspension the web server did not take",
		logged{What: "Suspend domain alice.example.org", For: "alice", StartedBy: "alice", Result: activity.Failed})

	page := panel.visitorAs("boss").get(entryPath(panel.newestEntry())).Body.String()
	wantInOrder(t, page,
		`id="page-title">Suspend domain alice.example.org</h1>`, statusLabel("pf-m-red", "Failed"),
		stepRow("Write web server configuration of alice.example.org", "pf-m-green", "Done"),
		stepRow("Reload web server", "pf-m-red", "Failed"),
		"] AH00526: Syntax error on line 3 of /etc/apache2/sites-enabled/panel-secret.example.conf\n",
		"] the web server did not accept its configuration; every file was put back</code>",
	)
}

// Rule: while an entry runs its page reloads every 2 seconds and has Stop. Stop marks the
// entry; the step that runs is finished first, then the job starts none: the remaining steps
// are not done, the entry ends as stopped, and the domain stays not finished and is taken off
// the server again.
func TestStopEndsARunningJobBeforeItsNextStep(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	boss := panel.visitorAs("boss")
	var running, stopping string
	panel.rootService.whileFoldersAreMade = func() {
		path := entryPath(panel.newestEntry())
		answer := boss.get(path)
		if refresh := answer.Header().Get("Refresh"); refresh != "2" {
			t.Errorf("the page of a running entry has Refresh: %q, want 2", refresh)
		}
		running = answer.Body.String()
		wantRedirect(t, boss.post(path+"/stop", nil), path)
		stopping = boss.get(path).Body.String()
	}

	stopped := alice.post("/user/domains/add", domainFields("alice.example.org"))
	wantStatus(t, stopped, http.StatusInternalServerError)
	wantAll(t, stopped.Body.String(), "Domain alice.example.org could not be created", "An administrator stopped this before it was finished.",
		rowOf("alice.example.org"), statusLabel("pf-m-red", "Not finished"))
	const takenOff = "remove the site of alice.example.org for alice, reload PHP, reload the web server"
	if asked := panel.rootService.requests(); asked != "folders of alice.example.org for alice, "+takenOff {
		t.Errorf("after Stop the root service was asked %q, want the step that ran, none after it, and the domain taken off", asked)
	}
	wantLogged(t, panel, "a stopped job", logged{What: "Add domain alice.example.org", For: "alice", StartedBy: "alice", Result: activity.Stopped})

	entry := panel.newestEntry()
	wantInOrder(t, running,
		`id="page-title">Add domain alice.example.org</h1>`, statusLabel("pf-m-blue", "Running"),
		`<form class="pf-v6-c-action-list__item" method="post" action="`+entryPath(entry)+`/stop">`, stopButton, "Stop",
		"For account alice · started by alice at "+momentText(entry.Started)+" · running for 0 seconds",
		stepRow("Create folder /home/alice/domains/alice.example.org", "pf-m-blue", "Running"),
		stepRow("Write PHP configuration of alice.example.org", greyLabel, "Waiting"),
		stepRow("Reload web server", greyLabel, "Waiting"),
		"No output.",
	)
	wantAll(t, stopping, statusLabel("pf-m-blue", "Running"), "running for 0 seconds · stops after the step that runs", "] Stop asked by boss</code>")
	wantNone(t, stopping, stopButton, "/stop")

	answer := boss.get(entryPath(entry))
	if refresh := answer.Header().Get("Refresh"); refresh != "" {
		t.Errorf("the page of a stopped entry reloads itself: Refresh: %s", refresh)
	}
	page := answer.Body.String()
	wantInOrder(t, page,
		statusLabel("pf-m-yellow", "Stopped"),
		stepRow("Create folder /home/alice/domains/alice.example.org", "pf-m-green", "Done"),
		stepRow("Write PHP configuration of alice.example.org", greyLabel, "Not done"),
		stepRow("Reload PHP", greyLabel, "Not done"),
		stepRow("Write web server configuration of alice.example.org", greyLabel, "Not done"),
		stepRow("Reload web server", greyLabel, "Not done"),
		"] Stop asked by boss\n", "] made /home/alice/domains/alice.example.org/public_html</code>",
	)
	wantNone(t, page, stopButton)
	wantAll(t, boss.get("/admin/activity?result=Stopped").Body.String(), "Add domain alice.example.org", "1 - 1 of 1")
}

// Rule: only admins see entries and stop them. An address that names no entry is no page.
func TestOnlyAdminsSeeAndStopEntries(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	ctx := context.Background()
	watcher := panel.activity.Watch(func(string) activity.Entry {
		return activity.Entry{What: "Add domain alice.example.org", For: "alice", StartedBy: "alice"}
	})
	watcher.Begin(ctx, "alice.example.org", []string{"Create folder", "Reload web server"})
	path := entryPath(panel.newestEntry())

	for _, session := range []string{"hostco", "alice", "carol"} {
		visitor := panel.visitorAs(session)
		for _, answer := range []int{visitor.get(path).Code, visitor.post(path+"/stop", nil).Code} {
			if answer != statusOfLevelGuard {
				t.Errorf("%s at %s: status %d, want %d", session, path, answer, statusOfLevelGuard)
			}
		}
	}
	stranger := panel.visitorAs(noSession)
	wantRedirect(t, stranger.get(path), "/sign-in")
	wantRedirect(t, stranger.post(path+"/stop", nil), "/sign-in")
	if entry := panel.newestEntry(); entry.IsStopAsked {
		t.Error("an account below Admin level marked an entry to stop")
	}

	second := panel.visitorAs("second")
	wantStatus(t, second.get(path), http.StatusOK)
	for _, missing := range []string{"/admin/activity/999", "/admin/activity/0", "/admin/activity/01", "/admin/activity/x", "/admin/activity/1234567890"} {
		wantStatus(t, second.get(missing), statusOfMissingPage)
	}
	wantStatus(t, second.get(path+"/stop"), http.StatusMethodNotAllowed)
	wantStatus(t, second.post("/admin/activity/x/stop", nil), statusOfMissingPage)
	// Stop of an entry that is not there marks nothing and leads to the page that is not there.
	wantRedirect(t, second.post("/admin/activity/999/stop", nil), "/admin/activity/999")

	wantRedirect(t, second.post(path+"/stop", nil), path)
	if entry := panel.newestEntry(); !entry.IsStopAsked || entry.Result != activity.Running {
		t.Errorf("after Stop of an admin the entry is %+v, want marked and running until its job looks", entry)
	}
	if watcher.StepStarts(ctx, 0) {
		t.Error("the job goes on after Stop")
	}
	wantAll(t, second.get(path).Body.String(), statusLabel("pf-m-yellow", "Stopped"), "] Stop asked by second</code>")

	// An entry that has ended is not marked.
	wantRedirect(t, second.post(path+"/stop", nil), path)
	if page := second.get(path).Body.String(); strings.Count(page, "Stop asked by") != 1 {
		t.Error("Stop of an entry that had ended wrote to it")
	}
}

// Rule: an entry of something done in one go has a page too, which says so, and nothing that
// was typed or that a program said comes out of an entry as markup.
func TestActivityEntryShowsTextAsText(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	ctx := context.Background()
	panel.record(activity.Entry{What: "Create API token " + markup, For: "boss", StartedBy: activity.StartedByToken("boss", markup), Took: 90 * time.Second, Result: activity.Done})
	boss := panel.visitorAs("boss")

	plain := boss.get(entryPath(panel.newestEntry())).Body.String()
	wantAll(t, plain, `id="page-title">Create API token &lt;script&gt;`, "started by boss (token &lt;script&gt;", " · took 1 minute",
		"This was done in one go, without steps.", "No output.")
	wantNone(t, plain, markup, stopButton)

	watcher := panel.activity.Watch(func(subject string) activity.Entry {
		return activity.Entry{What: "Add domain " + subject, For: "alice", StartedBy: "alice"}
	})
	watcher.Begin(ctx, "alice.example.org", []string{"Reload web server"})
	watcher.StepStarts(ctx, 0)
	watcher.StepEnded(ctx, 0, []string{"AH00526: Syntax error in " + markup, "</code></pre><b>bold</b>"}, true)
	watcher.End(ctx, true)
	failed := boss.get(entryPath(panel.newestEntry())).Body.String()
	wantAll(t, failed, "] AH00526: Syntax error in &lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;\n", "] &lt;/code&gt;&lt;/pre&gt;&lt;b&gt;bold&lt;/b&gt;</code>")
	wantNone(t, failed, markup, "<b>bold</b>")
}

// Rule: a change of the address list is written to Activity with its two steps.
func TestActivityEntryOfAnAddressChange(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/ips/add", url.Values{"address": {fourthIP}, "netmask": {netmaskOfIPs}}), "/admin/ips?notice=ip-added")
	wantLogged(t, panel, "an address added", did("Add the IP address "+fourthIP, activity.ForServer, "boss"))

	page := boss.get(entryPath(panel.newestEntry())).Body.String()
	wantInOrder(t, page,
		`id="page-title">Add the IP address `+fourthIP+`</h1>`, statusLabel("pf-m-green", "Done"), "For Server · started by boss at ",
		stepRow("Write default sites", "pf-m-green", "Done"), stepRow("Reload web server", "pf-m-green", "Done"),
	)
}
