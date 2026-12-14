package panelupdate

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
)

// offering is a service whose last check offered 0.11.0.
func offering(t *testing.T) *testService {
	t.Helper()
	test := newTestService(t)
	test.stand.set(test.release("0.11.0", 2000, 1))
	if outcome := test.check(); !outcome.IsOffered() {
		t.Fatalf("outcome: %+v", outcome)
	}
	return test
}

// update starts the update to 0.11.0 and waits until it was followed to its end.
func (test *testService) update() int64 {
	test.t.Helper()
	watcher := test.watcher(WhatUpdate("0.11.0"))
	if err := test.Update(context.Background(), "0.11.0", watcher); err != nil {
		test.t.Fatal(err)
	}
	test.Wait()
	return watcher.Entry()
}

func TestAnUpdateRunsItsFourStepsAndIsFollowedToItsResult(t *testing.T) {
	test := offering(t)
	test.root.afterStage = func(fields rootapi.StagePanelUpdateFields) []rootapi.PanelUpdate {
		return []rootapi.PanelUpdate{runningResult(fields.Entry), runningResult(fields.Entry), endedResult(fields.Entry, rootapi.UpdateDone, "")}
	}
	entry := test.update()
	if staged := test.root.staged; len(staged) != 1 || staged[0] != (rootapi.StagePanelUpdateFields{Version: "0.11.0", Entry: entry}) {
		t.Errorf("staged: %+v", staged)
	}
	// A done result is a success only for the panel-web that runs the new version; this one
	// still runs 0.10.0, as one that the update unit never stopped would.
	result, states := test.entryAndSteps(entry)
	want := []activity.StepState{activity.StepDone, activity.StepDone, activity.StepDone, activity.StepFailed}
	if result != activity.Failed || !slices.Equal(states, want) {
		t.Errorf("entry: %s %v", result, states)
	}
	if len(test.messages()) != 0 {
		t.Errorf("messages: %+v", test.messages())
	}
	if len(test.folderEntries()) != 0 || test.Running().Entry != 0 {
		t.Errorf("after the update: folder %v, running %+v", test.folderEntries(), test.Running())
	}
}

func TestTheReleaseIsInTheFolderWhenItIsHandedOver(t *testing.T) {
	test := offering(t)
	var fetched []string
	test.root.afterStage = func(fields rootapi.StagePanelUpdateFields) []rootapi.PanelUpdate {
		fetched = test.folderEntries()
		return []rootapi.PanelUpdate{endedResult(fields.Entry, rootapi.UpdateFailed, "x")}
	}
	test.update()
	want := []string{releaserules.SumsName, releaserules.SignatureName, releaserules.TarballName("0.11.0")}
	slices.Sort(want)
	if !slices.Equal(fetched, want) {
		t.Errorf("fetched: %v", fetched)
	}
}

func TestEachStepThatFailsFailsTheEntryAndEmptiesTheFolder(t *testing.T) {
	tests := map[string]struct {
		breakIt  func(test *testService)
		atStep   int
		inOutput string
	}{
		"fetch": {func(test *testService) {
			test.stand.answer = func(w http.ResponseWriter, r *http.Request) bool {
				if strings.Contains(r.URL.Path, "/assets/") {
					w.WriteHeader(http.StatusNotFound)
					return true
				}
				return false
			}
		}, 0, "status 404"},
		"check": {func(test *testService) {
			// One byte of the tarball GitHub serves is changed after the check.
			id := test.LastCheck().Release.Tarball.ID
			test.stand.lock.Lock()
			changed := append([]byte{}, test.stand.assets[id]...)
			changed[len(changed)/2] ^= 1
			test.stand.assets[id] = changed
			test.stand.lock.Unlock()
		}, 1, "The release 0.11.0 was not installed: its tarball does not match its SHA-256 sum."},
		"stage": {func(test *testService) {
			test.root.stageErr = &rootapi.RefusedError{Reason: rootapi.CodeInvalid}
		}, 2, "invalid"},
	}
	for name, each := range tests {
		test := offering(t)
		each.breakIt(test)
		entry := test.update()
		result, states := test.entryAndSteps(entry)
		if result != activity.Failed || states[each.atStep] != activity.StepFailed || states[3] != activity.StepNotDone {
			t.Errorf("%s: %s %v", name, result, states)
		}
		if output := test.outputOf(entry); !strings.Contains(output, each.inOutput) {
			t.Errorf("%s: output %q", name, output)
		}
		if len(test.folderEntries()) != 0 || test.Running().Entry != 0 {
			t.Errorf("%s: folder %v, running %+v", name, test.folderEntries(), test.Running())
		}
		if len(test.messages()) != 0 {
			t.Errorf("%s: messages %+v", name, test.messages())
		}
	}
}

func TestUpdateIsRefused(t *testing.T) {
	notOffered := offering(t)
	if err := notOffered.Update(context.Background(), "0.12.0", notOffered.watcher("x")); !errors.Is(err, ErrNotOffered) {
		t.Errorf("another version: %v", err)
	}
	busy := offering(t)
	other := busy.watcher("Back up the server")
	other.Begin(context.Background(), "", []string{"a"})
	var busyError *BusyError
	if err := busy.Update(context.Background(), "0.11.0", busy.watcher("x")); !errors.As(err, &busyError) || err.Error() != "The panel is busy: 1 jobs are running. Update when they have ended." {
		t.Errorf("another entry runs: %v", err)
	}
	unreachable := offering(t)
	unreachable.root.readErr = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	if err := unreachable.Update(context.Background(), "0.11.0", unreachable.watcher("x")); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("unreachable: %v", err)
	}
	notPutBack := offering(t)
	notPutBack.root.updates = []rootapi.PanelUpdate{endedResult(7, rootapi.UpdateNotPutBack, "x")}
	if err := notPutBack.Update(context.Background(), "0.11.0", notPutBack.watcher("x")); !errors.Is(err, ErrNotPutBack) {
		t.Errorf("not put back: %v", err)
	}
	unitRuns := offering(t)
	unitRuns.root.updates = []rootapi.PanelUpdate{runningResult(7)}
	if err := unitRuns.Update(context.Background(), "0.11.0", unitRuns.watcher("x")); !errors.Is(err, ErrUpdateRuns) {
		t.Errorf("the unit runs: %v", err)
	}
	for name, test := range map[string]*testService{"another version": notOffered, "busy": busy, "unreachable": unreachable, "not put back": notPutBack, "unit runs": unitRuns} {
		if test.root.stagedCount() != 0 {
			t.Errorf("%s: a release was staged", name)
		}
	}
}

func TestAnUpdateNeverStoppedIsClosedByThePanelThatAskedForIt(t *testing.T) {
	tests := map[string][]rootapi.PanelUpdate{
		"too little room":  {endedResult(0, rootapi.UpdateFailed, "there is not enough room for it: 5 MB more are needed")},
		"unit not started": {endedResult(0, rootapi.UpdateFailed, "The update unit did not start.")},
		"stale staged": {
			{Result: &rootapi.UpdateResult{State: rootapi.UpdateStaged, Entry: 0, From: "0.10.0", To: "0.11.0", Started: 1}},
			{Result: &rootapi.UpdateResult{State: rootapi.UpdateStaged, Entry: 0, From: "0.10.0", To: "0.11.0", Started: 1}},
			endedResult(0, rootapi.UpdateFailed, "The update unit did not start."),
		},
	}
	for name, answers := range tests {
		test := offering(t)
		test.root.afterStage = func(fields rootapi.StagePanelUpdateFields) []rootapi.PanelUpdate {
			named := make([]rootapi.PanelUpdate, len(answers))
			for position, answer := range answers {
				result := *answer.Result
				result.Entry = fields.Entry
				named[position] = rootapi.PanelUpdate{Result: &result}
			}
			return named
		}
		entry := test.update()
		result, states := test.entryAndSteps(entry)
		if result != activity.Failed || states[3] != activity.StepFailed {
			t.Errorf("%s: %s %v", name, result, states)
		}
		if output := test.outputOf(entry); !strings.Contains(output, answers[len(answers)-1].Result.Reason) {
			t.Errorf("%s: output %q", name, output)
		}
		messages := test.messages()
		if len(messages) != 1 || messages[0].subject != "The panel could not be updated to 0.11.0. 0.10.0 runs again" {
			t.Errorf("%s: messages %+v", name, messages)
		}
		// The busy rule is lifted: the result has ended and nothing runs.
		test.clock.pass(time.Minute)
		test.check()
		if _, err := test.checkMayUpdate(context.Background(), "0.11.0"); err != nil {
			t.Errorf("%s: a new update is refused: %v", name, err)
		}
	}
}

func TestUpdateIsRefusedWhileAnUpdateRuns(t *testing.T) {
	test := offering(t)
	test.setRunning(Running{Version: "0.11.0", Entry: 3})
	if err := test.Update(context.Background(), "0.11.0", test.watcher("x")); !errors.Is(err, ErrUpdateRuns) {
		t.Errorf("Update: %v", err)
	}
}
