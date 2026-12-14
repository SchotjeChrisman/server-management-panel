package web

import (
	"net/http"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
)

// This file holds the page of one entry of the Activity log: its steps, what the root service
// answered for each, and Stop, which ends the job of a running entry before its next step.

// activityEntryPath is the address of one entry; number is addressNumber of it, or pathNumber
// for the pattern of the route.
func activityEntryPath(number string) string {
	return numberPath(activityPage.Path, number)
}

func stopActivityEntryPath(number string) string {
	return activityEntryPath(number) + "/stop"
}

// secondsBetweenReloads is how often the browser asks again for an entry that still runs.
const secondsBetweenReloads = "2"

// outputTimeLayout is the moment before an output line: "13:01:02".
const outputTimeLayout = time.TimeOnly

// ActivityEntry is the data of the page "activity-entry".
type ActivityEntry struct {
	Steps []ActivityStep
	// Output is what the root service answered, one line each with its moment before it. It
	// can hold what a program said about a file somebody uploaded; the page shows it as text.
	Output string
}

// ActivityStep is one step of an entry with how far it is.
type ActivityStep struct {
	Phrase string
	State  Status
}

func stepStatus(state activity.StepState) Status {
	switch state {
	case activity.StepWaiting:
		return Waiting
	case activity.StepRunning:
		return Running
	case activity.StepDone:
		return Done
	case activity.StepNotDone:
		return NotDone
	}
	return Failed
}

// durationText is how long something takes, in words: "42 seconds" or "6 minutes".
func durationText(duration time.Duration) string {
	if duration < time.Minute {
		return counted(int(duration/time.Second), "second")
	}
	return counted(int(duration/time.Minute), "minute")
}

// entryDescription is the line under the title of an entry: for whom it is, who started it
// and when, and how long it took or has been running.
func entryDescription(entry activity.Entry, now time.Time) string {
	// The drawing has "For user example". An entry may be for a reseller or an admin too, and
	// without a word before it a name such as "example" reads as English.
	forWhom := "For account " + entry.For
	if entry.For == activity.ForServer {
		forWhom = "For " + entry.For
	}
	parts := []string{
		forWhom,
		"started by " + entry.StartedBy + " at " + momentText(entry.Started),
	}
	switch {
	case entry.Result != activity.Running:
		parts = append(parts, "took "+durationText(entry.Took))
	case entry.IsStopAsked:
		parts = append(parts, "running for "+durationText(now.Sub(entry.Started)), "stops after the step that runs")
	default:
		parts = append(parts, "running for "+durationText(now.Sub(entry.Started)))
	}
	return strings.Join(parts, " · ")
}

func (site *site) showActivityEntry(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	entry, found, err := site.activity.Entry(r.Context(), number)
	if err != nil {
		fail(w, err)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	steps, err := site.activity.Steps(r.Context(), number)
	if err != nil {
		fail(w, err)
		return
	}
	output, err := site.activity.Output(r.Context(), number)
	if err != nil {
		fail(w, err)
		return
	}

	shown := ActivityEntry{}
	for _, step := range steps {
		shown.Steps = append(shown.Steps, ActivityStep{Phrase: step.Phrase, State: stepStatus(step.State)})
	}
	var lines []string
	for _, line := range output {
		lines = append(lines, "["+line.Moment.In(time.Local).Format(outputTimeLayout)+"] "+line.Text)
	}
	shown.Output = strings.Join(lines, "\n")

	page := Page{
		Title:       entry.What,
		TitleLabel:  resultStatus(entry.Result),
		Description: entryDescription(entry, site.now()),
		Breadcrumb:  []Link{AdminLevel, activityPage},
		Content:     shown,
	}
	if entry.Result == activity.Running {
		// The page of a job that runs shows how far it is by asking again by itself.
		w.Header().Set("Refresh", secondsBetweenReloads)
		if !entry.IsStopAsked {
			page.DangerPost = Link{Name: "Stop", Path: stopActivityEntryPath(addressNumber(number))}
		}
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "activity-entry", page)
}

// stopActivityEntry handles "Stop": it marks the entry, and its job looks at the mark before
// it starts its next step. An entry that does not run any more is left as it is; either way
// the browser goes back to the entry, which shows what became of it.
func (site *site) stopActivityEntry(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	if err := site.activity.Stop(r.Context(), number, startedBy(sessionOf(r))); err != nil {
		fail(w, err)
		return
	}
	http.Redirect(w, r, activityEntryPath(addressNumber(number)), http.StatusSeeOther)
}
