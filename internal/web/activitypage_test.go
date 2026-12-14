package web

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"serverpanel/internal/activity"
)

func statusLabel(colour, status string) string {
	return `<span class="pf-v6-c-label pf-m-filled ` + colour + `"><span class="pf-v6-c-label__content"><span class="pf-v6-c-label__text">` + status + `</span></span></span>`
}

// whatLink is the What cell of an entry in the list: what it did, leading to the entry's page.
func whatLink(number int, what string) string {
	return fmt.Sprintf(`data-label="What"><a href="/admin/activity/%d">%s</a></td>`, number, what)
}

// record writes entries to the Activity log, each a minute after the one before.
func (panel *testPanel) record(entries ...activity.Entry) {
	panel.t.Helper()
	first := time.Date(2026, time.May, 12, 9, 0, 0, 0, time.Local)
	for index, entry := range entries {
		entry.Started = first.Add(time.Duration(index) * time.Minute)
		if err := panel.activity.Record(context.Background(), entry); err != nil {
			panel.t.Fatal(err)
		}
	}
}

func TestActivityPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.record(
		activity.Entry{What: "Create user alice", For: "alice", StartedBy: "hostco", Took: 42 * time.Second, Result: activity.Done},
		activity.Entry{What: "Save Server settings", For: activity.ForServer, StartedBy: "boss", Took: 6*time.Minute + 59*time.Second, Result: activity.Failed},
		activity.Entry{What: "Suspend user alice", For: "alice", StartedBy: activity.StartedByActing("boss", "hostco"), Result: activity.Done},
		activity.Entry{What: "Unsuspend user alice", For: "alice", StartedBy: activity.StartedByToken("boss", markup), Took: 999 * time.Millisecond, Result: activity.Done},
		activity.Entry{What: "Create API token " + markup, For: "boss", StartedBy: "boss", Result: activity.Running, Took: time.Hour},
	)
	boss := panel.visitorAs("boss")

	page := boss.get("/admin/activity")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantInOrder(t, html,
		`id="page-title">Activity</h1>`, "Everything the panel did on the server, who started it and how it ended.",
		`aria-label="Find by what was done"`,
		`popovertarget="filter-for"`, `<span class="pf-v6-c-menu-toggle__text">For</span>`, `id="filter-for" popover aria-label="For"`,
		`<a class="pf-v6-c-menu__item pf-m-selected" href="/admin/activity" aria-current="true">`, ">All</span>",
		`href="/admin/activity?for=Server"`, `href="/admin/activity?for=alice"`, `href="/admin/activity?for=boss"`,
		`popovertarget="filter-by"`, `<span class="pf-v6-c-menu-toggle__text">Started by</span>`,
		`href="/admin/activity?by=boss"`, `href="/admin/activity?by=boss&#43;%28token&#43;%3Cscript%3Ealert%28%22x%22%29%3C%2Fscript%3E%29"`,
		`href="/admin/activity?by=boss&#43;as&#43;hostco"`, `href="/admin/activity?by=hostco"`,
		`popovertarget="filter-result"`, `<span class="pf-v6-c-menu-toggle__text">Result</span>`,
		`href="/admin/activity?result=Done"`, `href="/admin/activity?result=Failed"`, `href="/admin/activity?result=Running"`,
		"1 - 5 of 5",
		">What</", ">For</", ">Started by</", ">Started</", ">Took</", ">Result</",
		// Newest first. What still runs has taken no time yet.
		`data-label="What"><a href="/admin/activity/5">Create API token &lt;script&gt;`, `data-label="For">boss</td>`, `data-label="Started by">boss</td>`,
		`data-label="Started">12 May 09:04</td>`, `data-label="Took"></td>`, statusLabel("pf-m-blue", "Running"),
		whatLink(4, "Unsuspend user alice"), `data-label="Started by">boss (token &lt;script&gt;`, `data-label="Took">0 s</td>`,
		whatLink(3, "Suspend user alice"), `data-label="Started by">boss as hostco</td>`,
		whatLink(2, "Save Server settings"), `data-label="For">Server</td>`, `data-label="Took">6 min</td>`, statusLabel("pf-m-red", "Failed"),
		whatLink(1, "Create user alice"), `data-label="Started by">hostco</td>`, `data-label="Took">42 s</td>`, statusLabel("pf-m-green", "Done"),
	)
	wantNone(t, html, markup, `type="checkbox"`)

	// Rule: the search looks at What, and a choice narrows its own column.
	found := boss.get("/admin/activity?q=SUSPEND").Body.String()
	wantAll(t, found, whatLink(3, "Suspend user alice"), whatLink(4, "Unsuspend user alice"), "1 - 2 of 2",
		// The choices are the values of the whole log and keep the search.
		`href="/admin/activity?for=Server&amp;q=SUSPEND"`)
	wantNone(t, found, "Create user alice", "Save Server settings</a>")
	wantNone(t, boss.get("/admin/activity?q=hostco").Body.String(), `data-label="What"`)

	narrowed := boss.get("/admin/activity?for=alice&result=Done&by=hostco&sort=took&page=3").Body.String()
	wantAll(t, narrowed, whatLink(1, "Create user alice"), "1 - 1 of 1",
		`<span class="pf-v6-c-menu-toggle__text">For: alice</span>`, `<span class="pf-v6-c-menu-toggle__text">Started by: hostco</span>`,
		`<span class="pf-v6-c-menu-toggle__text">Result: Done</span>`,
		`<input type="hidden" name="for" value="alice">`, `<input type="hidden" name="by" value="hostco">`, `<input type="hidden" name="result" value="Done">`,
		// A choice keeps the other filters and the order, drops its own and begins on page one.
		`<a class="pf-v6-c-menu__item" href="/admin/activity?by=hostco&amp;result=Done&amp;sort=took">`,
		`<a class="pf-v6-c-menu__item pf-m-selected" href="/admin/activity?by=hostco&amp;for=alice&amp;result=Done&amp;sort=took" aria-current="true">`,
		`href="/admin/activity?by=hostco&amp;for=Server&amp;result=Done&amp;sort=took"`)
	wantNone(t, narrowed, "Suspend user alice", "Save Server settings")

	byResult := boss.get("/admin/activity?result=Failed").Body.String()
	wantAll(t, byResult, "Save Server settings", "1 - 1 of 1")
	wantNone(t, byResult, "Create user alice")

	acting := boss.get("/admin/activity?by=boss+as+hostco").Body.String()
	wantAll(t, acting, whatLink(3, "Suspend user alice"), "1 - 1 of 1", `<span class="pf-v6-c-menu-toggle__text">Started by: boss as hostco</span>`)

	// Rule: a value that occurs in no entry counts as not given.
	unknown := boss.get("/admin/activity?for=nobody&by=" + markup + "&result=done").Body.String()
	wantAll(t, unknown, "1 - 5 of 5", `<span class="pf-v6-c-menu-toggle__text">For</span>`)
	wantNone(t, unknown, "nobody", markup, `name="for"`, `name="by"`, `name="result"`)

	wantInOrder(t, boss.get("/admin/activity?sort=took").Body.String(), "Unsuspend user alice", "Create user alice", "Save Server settings")
}

func TestActivityPageIsPaged(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	var entries []activity.Entry
	for number := 1; number <= 25; number++ {
		entries = append(entries, activity.Entry{What: fmt.Sprintf("Create user user%02d", number), For: "hostco", StartedBy: "hostco", Result: activity.Done})
	}
	panel.record(entries...)
	boss := panel.visitorAs("boss")

	first := boss.get("/admin/activity?per=10&for=hostco").Body.String()
	wantAll(t, first, "user25", "user16", "1 - 10 of 25", `href="/admin/activity?for=hostco&amp;page=2&amp;per=10"`)
	wantNone(t, first, "user15")
	last := boss.get("/admin/activity?per=10&for=hostco&page=3").Body.String()
	wantAll(t, last, "user05", "user01", "21 - 25 of 25")
	wantNone(t, last, "user06")
}

func TestTookText(t *testing.T) {
	for took, want := range map[time.Duration]string{
		0:                                 "0 s",
		59*time.Second + 999999999:        "59 s",
		time.Minute:                       "1 min",
		2*time.Hour + 30*time.Second:      "120 min",
		119*time.Second + time.Nanosecond: "1 min",
	} {
		if got := tookText(activity.Entry{Took: took, Result: activity.Done}); got != want {
			t.Errorf("%v is shown as %q, want %q", took, got, want)
		}
	}
	if got := tookText(activity.Entry{Took: time.Minute, Result: activity.Running}); got != "" {
		t.Errorf("what still runs is shown as taking %q", got)
	}
}
