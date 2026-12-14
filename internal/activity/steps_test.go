package activity

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var stepsOfAdd = []string{"Create folder /home/alice/domains/example.org", "Write web server configuration of example.org", "Reload web server"}

// watchAdd begins the job "Add domain <subject>" for alice and returns its watcher and entry.
func (log *Log) watchAdd(t *testing.T, subject string) (*Watcher, Entry) {
	t.Helper()
	watcher := log.Watch(func(subject string) Entry {
		return Entry{What: "Add domain " + subject, For: "alice", StartedBy: "hostco"}
	})
	watcher.Begin(context.Background(), subject, stepsOfAdd)
	return watcher, log.mustRead(t)[0]
}

// states is the states of an entry's steps as a text to compare: "done, running, waiting".
func (log *Log) states(t *testing.T, number int64) string {
	t.Helper()
	steps, err := log.Steps(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, step := range steps {
		states = append(states, string(step.State))
	}
	return strings.Join(states, ", ")
}

// output is the output lines of an entry as a text to compare.
func (log *Log) output(t *testing.T, number int64) string {
	t.Helper()
	lines, err := log.Output(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, line := range lines {
		if !line.Moment.Equal(testNow) {
			t.Errorf("the line %q has the moment %v, want the moment it was written, %v", line.Text, line.Moment, testNow)
		}
		texts = append(texts, line.Text)
	}
	return strings.Join(texts, " | ")
}

func (log *Log) mustFind(t *testing.T, number int64) Entry {
	t.Helper()
	entry, found, err := log.Entry(context.Background(), number)
	if err != nil || !found {
		t.Fatalf("entry %d: found %t, %v", number, found, err)
	}
	return entry
}

// Rule: an entry of a job is written while the job runs. It begins as running with every step
// waiting; each step is running and then done, with what the root service answered and the
// moment; the entry ends as done.
func TestAJobIsWrittenStepByStep(t *testing.T) {
	ctx := context.Background()
	log := newTestLog(t)
	watcher, entry := log.watchAdd(t, "example.org")

	want := Entry{Number: entry.Number, What: "Add domain example.org", For: "alice", StartedBy: "hostco", Started: entry.Started, Result: Running}
	if entry != want || !entry.Started.Equal(testNow) {
		t.Errorf("the entry begins as %+v, want %+v started at %v", entry, want, testNow)
	}
	steps, err := log.Steps(ctx, entry.Number)
	if err != nil || len(steps) != 3 || steps[0].Phrase != stepsOfAdd[0] || steps[2].Phrase != stepsOfAdd[2] {
		t.Errorf("the steps are %+v, %v, want the three phrases in their order", steps, err)
	}
	if states := log.states(t, entry.Number); states != "waiting, waiting, waiting" {
		t.Errorf("before the first step the steps are %q", states)
	}

	if !watcher.StepStarts(ctx, 0) {
		t.Fatal("the job is told not to go on although nobody asked it to stop")
	}
	if states := log.states(t, entry.Number); states != "running, waiting, waiting" {
		t.Errorf("during the first step the steps are %q", states)
	}
	watcher.StepEnded(ctx, 0, []string{"made /home/alice/domains/example.org", "<script>alert(1)</script>"}, false)
	watcher.StepStarts(ctx, 1)
	watcher.StepEnded(ctx, 1, nil, false)
	watcher.StepStarts(ctx, 2)
	if states := log.states(t, entry.Number); states != "done, done, running" {
		t.Errorf("during the last step the steps are %q", states)
	}
	watcher.StepEnded(ctx, 2, []string{"Syntax OK"}, false)
	if got := log.mustFind(t, entry.Number); got.Result != Running {
		t.Errorf("after the last step and before the job's end the entry is %s, want running", got.Result)
	}
	watcher.End(ctx, false)

	if got := log.mustFind(t, entry.Number); got.Result != Done {
		t.Errorf("the entry ends as %s, want done", got.Result)
	}
	if states := log.states(t, entry.Number); states != "done, done, done" {
		t.Errorf("after the job the steps are %q", states)
	}
	if output := log.output(t, entry.Number); output != "made /home/alice/domains/example.org | <script>alert(1)</script> | Syntax OK" {
		t.Errorf("the output is %q", output)
	}
}

// Rule: the entry tells how long the job took, by the clock the log was given.
func TestAnEntryOfAJobTellsHowLongItTook(t *testing.T) {
	ctx := context.Background()
	now := testNow
	database := newTestLog(t).database
	log := New(database, func() time.Time { return now })
	watcher, entry := log.watchAdd(t, "example.org")
	now = now.Add(42 * time.Second)
	watcher.End(ctx, false)
	if got := log.mustFind(t, entry.Number); got.Took != 42*time.Second {
		t.Errorf("the job took %v by the entry, want 42s", got.Took)
	}
}

// Rule: after a failed step the entry is failed, the step is failed with its output, and the
// steps after it are not done.
func TestAFailedStepFailsTheEntry(t *testing.T) {
	ctx := context.Background()
	log := newTestLog(t)
	watcher, entry := log.watchAdd(t, "example.org")
	watcher.StepStarts(ctx, 0)
	watcher.StepEnded(ctx, 0, nil, false)
	watcher.StepStarts(ctx, 1)
	watcher.StepEnded(ctx, 1, []string{"AH00526: Syntax error", "the web server did not accept its configuration"}, true)
	watcher.End(ctx, true)

	if got := log.mustFind(t, entry.Number); got.Result != Failed {
		t.Errorf("the entry ends as %s, want failed", got.Result)
	}
	if states := log.states(t, entry.Number); states != "done, failed, not done" {
		t.Errorf("the steps are %q, want done, failed, not done", states)
	}
	if output := log.output(t, entry.Number); output != "AH00526: Syntax error | the web server did not accept its configuration" {
		t.Errorf("the output is %q", output)
	}
}

// Rule: Stop marks a running entry. The job looks at the mark before it starts each step: it
// then starts none, the remaining steps become not done and the entry ends as stopped. What was
// done stays done.
func TestStopEndsAJobBeforeItsNextStep(t *testing.T) {
	ctx := context.Background()
	log := newTestLog(t)
	watcher, entry := log.watchAdd(t, "example.org")
	watcher.StepStarts(ctx, 0)

	if err := log.Stop(ctx, entry.Number, "boss"); err != nil {
		t.Fatal(err)
	}
	marked := log.mustFind(t, entry.Number)
	if !marked.IsStopAsked || marked.Result != Running {
		t.Errorf("after Stop the entry is %+v, want marked and still running: the step that runs is finished first", marked)
	}
	watcher.StepEnded(ctx, 0, []string{"made the folder"}, false)

	if watcher.StepStarts(ctx, 1) {
		t.Error("the job is told to go on although the entry is marked to stop")
	}
	// The job tells of its end as of a failure; the entry knows better.
	watcher.End(ctx, true)
	if got := log.mustFind(t, entry.Number); got.Result != Stopped {
		t.Errorf("the entry ends as %s, want stopped", got.Result)
	}
	if states := log.states(t, entry.Number); states != "done, not done, not done" {
		t.Errorf("the steps are %q, want done, not done, not done", states)
	}
	// The line that tells who asked is written when Stop is, before the step's own output.
	if output := log.output(t, entry.Number); output != "Stop asked by boss | made the folder" {
		t.Errorf("the output is %q, want who asked to stop and what the step said", output)
	}
}

// Rule: a step that can end early, such as a long job between its progress lines, sees the mark
// while it runs and ends the entry as stopped.
func TestALongStepSeesTheStopMarkWhileItRuns(t *testing.T) {
	ctx := context.Background()
	log := newTestLog(t)
	watcher, entry := log.watchAdd(t, "example.org")
	watcher.StepStarts(ctx, 0)
	if watcher.IsStopAsked(ctx) {
		t.Fatal("the stop mark is seen although nobody asked")
	}
	if err := log.Stop(ctx, entry.Number, "boss"); err != nil {
		t.Fatal(err)
	}
	if !watcher.IsStopAsked(ctx) {
		t.Fatal("the stop mark is not seen while the step runs")
	}
	watcher.StepEnded(ctx, 0, []string{"ended early"}, true)
	watcher.EndStopped(ctx)
	if got := log.mustFind(t, entry.Number); got.Result != Stopped {
		t.Errorf("the entry ends as %s, want stopped", got.Result)
	}
	if states := log.states(t, entry.Number); states != "failed, not done, not done" {
		t.Errorf("the steps are %q", states)
	}
}

// Rule: only a running entry is marked, and once.
func TestStopLeavesAnEntryAloneThatDoesNotRun(t *testing.T) {
	ctx := context.Background()
	log := newTestLog(t)
	_, entry := log.watchAdd(t, "example.org")
	for range 2 {
		if err := log.Stop(ctx, entry.Number, "boss"); err != nil {
			t.Fatal(err)
		}
	}
	if output := log.output(t, entry.Number); output != "Stop asked by boss" {
		t.Errorf("asked twice, the output is %q, want one line", output)
	}

	ended, second := log.watchAdd(t, "second.example.org")
	ended.End(ctx, false)
	log.mustRecord(t, Entry{What: "Sign out", For: "hostco", StartedBy: "hostco", Started: testNow, Result: Done})
	for _, number := range []int64{second.Number, second.Number + 1, 999} {
		if err := log.Stop(ctx, number, "boss"); err != nil {
			t.Fatal(err)
		}
	}
	for _, number := range []int64{second.Number, second.Number + 1} {
		if got := log.mustFind(t, number); got.IsStopAsked || got.Result != Done || log.output(t, number) != "" {
			t.Errorf("an entry that had ended is %+v after Stop, with the output %q", got, log.output(t, number))
		}
	}
}

// Rule: one watcher follows the jobs of a request one after the other, each as its own entry.
func TestAWatcherWritesAnEntryForEachJob(t *testing.T) {
	ctx := context.Background()
	log := newTestLog(t)
	watcher := log.Watch(func(subject string) Entry {
		return Entry{What: "Delete domain " + subject, For: "alice", StartedBy: "alice"}
	})
	if watcher.HasBegun() {
		t.Error("a watcher that was told of no job says one has begun")
	}
	for _, domain := range []string{"one.example.org", "two.example.org"} {
		watcher.Begin(ctx, domain, []string{"Remove folder"})
		watcher.StepStarts(ctx, 0)
		watcher.StepEnded(ctx, 0, []string{"removed " + domain}, domain == "two.example.org")
		watcher.End(ctx, domain == "two.example.org")
	}
	entries := log.mustRead(t)
	if len(entries) != 2 || !watcher.HasBegun() {
		t.Fatalf("%d entries, want one for each job", len(entries))
	}
	second, first := entries[0], entries[1]
	if first.What != "Delete domain one.example.org" || first.Result != Done || log.output(t, first.Number) != "removed one.example.org" {
		t.Errorf("the first job's entry is %+v with the output %q", first, log.output(t, first.Number))
	}
	if second.What != "Delete domain two.example.org" || second.Result != Failed || log.states(t, second.Number) != "failed" {
		t.Errorf("the second job's entry is %+v with the steps %q", second, log.states(t, second.Number))
	}
}

// Rule: a job goes on when the log cannot be written.
func TestAJobGoesOnWithoutTheLog(t *testing.T) {
	ctx := context.Background()
	log := newTestLog(t)
	// The tables are there and take no entry, as on a full disk.
	if _, err := log.database.Exec("CREATE TRIGGER no_room BEFORE INSERT ON activity BEGIN SELECT RAISE(ABORT, 'the disk is full'); END"); err != nil {
		t.Fatal(err)
	}
	watcher := log.Watch(func(string) Entry { return Entry{What: "Add domain example.org", For: "alice", StartedBy: "alice"} })
	watcher.Begin(ctx, "example.org", stepsOfAdd)
	if !watcher.StepStarts(ctx, 0) {
		t.Error("the job is told not to go on because its entry could not be written")
	}
	watcher.StepEnded(ctx, 0, []string{"made the folder"}, false)
	watcher.End(ctx, false)
	if entries := log.mustRead(t); len(entries) != 0 {
		t.Errorf("half an entry was written: %+v", entries)
	}
}

// Rule: what was left running when the panel last stopped is failed at the start, with the step
// it was at; the steps after that were not done.
func TestStepsLeftRunningAreSettledAtStart(t *testing.T) {
	ctx := context.Background()
	log := newTestLog(t)
	watcher, entry := log.watchAdd(t, "example.org")
	watcher.StepStarts(ctx, 0)
	watcher.StepEnded(ctx, 0, nil, false)
	watcher.StepStarts(ctx, 1)

	if err := log.FailRunning(ctx); err != nil {
		t.Fatal(err)
	}
	if got := log.mustFind(t, entry.Number); got.Result != Failed {
		t.Errorf("the entry is %s after the start, want failed", got.Result)
	}
	if states := log.states(t, entry.Number); states != "done, failed, not done" {
		t.Errorf("the steps are %q after the start, want done, failed, not done", states)
	}
}

// Rule: an entry that is removed takes its steps and its output along.
func TestOldEntriesGoWithTheirStepsAndOutput(t *testing.T) {
	ctx := context.Background()
	now := testNow.Add(-EntriesKept - time.Hour)
	database := newTestLog(t).database
	log := New(database, func() time.Time { return now })
	watcher, old := log.watchAdd(t, "old.example.org")
	watcher.StepStarts(ctx, 0)
	watcher.StepEnded(ctx, 0, []string{"made the folder"}, false)
	watcher.End(ctx, false)

	now = testNow
	if err := log.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	if _, found, err := log.Entry(ctx, old.Number); found || err != nil {
		t.Errorf("the old entry is still there: %t, %v", found, err)
	}
	for _, table := range []string{"activity_steps", "activity_output"} {
		var count int
		if err := database.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Errorf("%s holds %d rows of the removed entry (%v)", table, count, err)
		}
	}
}

// Rule: the step to milestone 3 keeps the entries a file has, with their numbers.
func TestTheStepToMilestoneThreeKeepsTheEntries(t *testing.T) {
	ctx := context.Background()
	database, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "panel.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.Exec(Schema); err != nil {
		t.Fatal(err)
	}
	log := New(database, func() time.Time { return testNow })
	log.mustRecord(t, Entry{What: "Create user alice", For: "alice", StartedBy: "hostco", Started: testNow.Add(-time.Hour), Took: 42 * time.Second, Result: Done})
	log.mustRecord(t, Entry{What: "Save Server settings", For: ForServer, StartedBy: "boss", Started: testNow, Result: Failed})

	if _, err := database.Exec(StepsSchema); err != nil {
		t.Fatal(err)
	}
	entries := log.mustRead(t)
	if len(entries) != 2 {
		t.Fatalf("%d entries after the step, want 2", len(entries))
	}
	kept := Entry{Number: 1, What: "Create user alice", For: "alice", StartedBy: "hostco", Started: entries[1].Started, Took: 42 * time.Second, Result: Done}
	if entries[1] != kept || !entries[1].Started.Equal(testNow.Add(-time.Hour)) || entries[0].Number != 2 || entries[0].Result != Failed {
		t.Errorf("after the step the entries are %+v", entries)
	}
	if err := log.Record(ctx, Entry{What: "Add domain example.org", For: "alice", StartedBy: "alice", Started: testNow, Result: Stopped}); err != nil {
		t.Errorf("after the step an entry cannot end as stopped: %v", err)
	}
}
