package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"serverpanel/internal/rootapi"
)

// fakeLogRoot stands in for the root service's read_log: it answers with its lines or its error
// and keeps what it was asked.
type fakeLogRoot struct {
	lock  sync.Mutex
	lines []string
	err   error
	asked []rootapi.LogFields
}

func (fake *fakeLogRoot) ReadLog(_ context.Context, fields rootapi.LogFields) (rootapi.LogLines, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, fields)
	return rootapi.LogLines{Lines: fake.lines}, fake.err
}

func (fake *fakeLogRoot) set(change func(fake *fakeLogRoot)) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	change(fake)
}

func (fake *fakeLogRoot) reads() []rootapi.LogFields {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return slices.Clone(fake.asked)
}

const serverLogsPath = "/admin/logs"

// Logs as drawn on 033, with what the plan changes: the time choices are those of 144, the choices
// are sent with a button, and unasked the page shows the first log over every line. The lines
// are shown escaped inside a pre element.
func TestTheServerLogPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	const scriptLine = `[Thu Dec 10 13:00:12 2026] [core:error] [client 203.0.113.77] File does not exist: /<script>alert(1)</script>`
	panel.logRoot.set(func(fake *fakeLogRoot) { fake.lines = []string{"[Thu Dec 10 12:58:03 2026] first", scriptLine} })
	boss := panel.visitorAs("boss")

	answer := boss.get(serverLogsPath)
	wantStatus(t, answer, http.StatusOK)
	if refresh := answer.Header().Get("Refresh"); refresh != "" {
		t.Errorf("the page loads itself again without Follow new lines: Refresh: %s", refresh)
	}
	page := answer.Body.String()
	wantInOrder(t, page,
		`<a href="/admin" class="pf-v6-c-breadcrumb__link">Admin level</a>`, "Logs",
		`action="/admin/logs"`,
		`<option value="web-errors" selected>Web server errors</option>`, `<option value="php">PHP</option>`,
		`<option value="mail-rejected">Mail, refused</option>`, `<option value="root-service">Root service</option>`,
		`<option value="system">System</option>`,
		`<option value="3600">Last hour</option>`, `<option value="86400">Last 24 hours</option>`, `<option value="" selected>Everything</option>`,
		`placeholder="Only lines containing..."`, "Follow new lines",
		logLines("[Thu Dec 10 12:58:03 2026] first", scriptLine),
	)
	wantNone(t, page, "<script>alert(1)</script>", `name="follow" checked`)
	if reads := panel.logRoot.reads(); !slices.Equal(reads, []rootapi.LogFields{{Log: "web-errors"}}) {
		t.Errorf("read_log was asked %+v, want web-errors over every line", reads)
	}

	wantInOrder(t, boss.get("/admin").Body.String(), sidebarGroup("Server care"), sidebarLink("/admin/backups", "Backups"), sidebarLink("/admin/logs", "Logs"))
}

// Rule: the request carries the log's key, the time choice and the text and nothing else, and
// "Follow new lines" loads the page again every 5 seconds with the same choices.
func TestTheServerLogChoices(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	answer := boss.get(serverLogsPath + "?log=mail&since=86400&q=Refused&follow=on")
	wantStatus(t, answer, http.StatusOK)
	if refresh := answer.Header().Get("Refresh"); refresh != "5" {
		t.Errorf("Follow new lines: Refresh %q, want 5", refresh)
	}
	wantAll(t, answer.Body.String(), `<option value="mail" selected>Mail</option>`, `<option value="86400" selected>Last 24 hours</option>`,
		`value="Refused"`, `name="follow" checked`, noLogLines)

	boss.get(serverLogsPath + "?log=system&since=60")
	want := []rootapi.LogFields{{Log: "mail", Since: 86400, Contains: "Refused"}, {Log: "system"}}
	if reads := panel.logRoot.reads(); !slices.Equal(reads, want) {
		t.Errorf("read_log was asked %+v, want %+v (a time outside the choices counts as not given)", reads, want)
	}
}

// Rule: a key outside the list is 404, and a text the rule refuses is shown at its field; neither
// reaches the root service.
func TestServerLogRequestsOutsideTheRules(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	for _, path := range []string{"?log=auth", "?log=", "?log=..%2Fshadow"} {
		wantStatus(t, boss.get(serverLogsPath+path), http.StatusNotFound)
	}
	for _, search := range []string{strings.Repeat("a", 65), "a%0Ab", "a%09b"} {
		answer := boss.get(serverLogsPath + "?q=" + search)
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), "Error:")
	}
	wantStatus(t, boss.get(serverLogsPath+"?q="+strings.Repeat("a", 64)), http.StatusOK)
	if reads := panel.logRoot.reads(); len(reads) != 1 {
		t.Errorf("read_log was asked %+v, want only the text of 64 characters", reads)
	}
}

// Rule: a log the server does not have says so; a busy root service answers 503 with Retry-After.
func TestServerLogRefusals(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	panel.logRoot.set(func(fake *fakeLogRoot) { fake.err = &rootapi.RefusedError{Reason: rootapi.CodeMissing} })
	missing := boss.get(serverLogsPath + "?log=mail-rejected")
	wantStatus(t, missing, http.StatusOK)
	wantAll(t, missing.Body.String(), "This log does not exist on this server.")
	wantNone(t, missing.Body.String(), noLogLines)

	panel.logRoot.set(func(fake *fakeLogRoot) { fake.err = &rootapi.RefusedError{Reason: rootapi.CodeBusy} })
	busy := boss.get(serverLogsPath)
	wantStatus(t, busy, http.StatusServiceUnavailable)
	if retry := busy.Header().Get("Retry-After"); retry != "10" {
		t.Errorf("a busy read answered Retry-After %q", retry)
	}
}

// Rule: only an admin reads the server's logs.
func TestOnlyAdminsReadServerLogs(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, session := range []string{"hostco", "alice"} {
		wantStatus(t, panel.visitorAs(session).get(serverLogsPath), statusOfLevelGuard)
	}
	if reads := panel.logRoot.reads(); len(reads) != 0 {
		t.Errorf("read_log was asked %+v", reads)
	}
}
