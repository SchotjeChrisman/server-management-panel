package panelupdate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
)

// startedUpdate is the entry an earlier panel-web wrote for an update to 0.11.0 and left at its
// fourth step, as the start's rule leaves it.
func (test *testService) startedUpdate() int64 {
	test.t.Helper()
	ctx := context.Background()
	watcher := test.watcher(WhatUpdate("0.11.0"))
	watcher.Begin(ctx, "", []string{stepFetch, stepCheck, stepStage, stepRestart})
	for position := range restartStep {
		watcher.StepStarts(ctx, position)
		watcher.StepEnded(ctx, position, nil, false)
	}
	watcher.StepStarts(ctx, restartStep)
	if err := test.log.FailRunningExcept(ctx, watcher.Entry()); err != nil {
		test.t.Fatal(err)
	}
	return watcher.Entry()
}

func TestTheClosingAtStart(t *testing.T) {
	tests := []struct {
		name        string
		own         string
		ending      rootapi.PanelUpdate
		wantResult  activity.Result
		wantSubject string
		wantLine    string
	}{
		{"done", "0.11.0", endedResult(0, rootapi.UpdateDone, ""), activity.Done, "The panel was updated to 0.11.0", "Updated from 0.10.0 to 0.11.0."},
		{"failed", "0.10.0", endedResult(0, rootapi.UpdateFailed, rootapi.UpdateReasonNotKeptAlive), activity.Failed,
			"The panel could not be updated to 0.11.0. 0.10.0 runs again", rootapi.UpdateReasonNotKeptAlive},
		{"not put back", "0.11.0", endedResult(0, rootapi.UpdateNotPutBack, "putting the previous version back failed: x"), activity.Failed,
			"The panel could not be updated to 0.11.0, and 0.10.0 could not be put back", "0.10.0 could not be put back: putting the previous version back failed: x"},
		{"stale", "0.11.0", endedResult(0, rootapi.UpdateFailed, rootapi.UpdateReasonCutOff), activity.Failed,
			"The panel could not be updated to 0.11.0. 0.10.0 runs again", rootapi.UpdateReasonCutOff},
	}
	for _, each := range tests {
		test := newTestService(t)
		test.reach.Own = releaserules.Build{Version: each.own, Built: 2000, Deploy: 1}
		entry := test.startedUpdate()
		ending := each.ending
		ending.Result.Entry = entry
		ending.Output = []string{"a journal line"}
		test.root.updates = []rootapi.PanelUpdate{runningResult(entry), runningResult(entry), ending}
		atStart := runningResult(entry)
		if KeptEntry(atStart) != entry {
			t.Errorf("%s: kept %d", each.name, KeptEntry(atStart))
		}
		test.FollowFromStart(context.Background(), atStart)
		result, states := test.entryAndSteps(entry)
		if result != each.wantResult || states[3] == activity.StepRunning {
			t.Errorf("%s: %s %v", each.name, result, states)
		}
		if output := test.outputOf(entry); !strings.Contains(output, each.wantLine) {
			t.Errorf("%s: output %q", each.name, output)
		}
		if each.wantResult == activity.Failed && !strings.Contains(test.outputOf(entry), "a journal line") {
			t.Errorf("%s: no journal lines in %q", each.name, test.outputOf(entry))
		}
		messages := test.messages()
		if len(messages) != 1 || messages[0].subject != each.wantSubject || !strings.HasSuffix(messages[0].text, "/admin/panel") {
			t.Errorf("%s: messages %+v", each.name, messages)
		}
		if test.Running().Entry != 0 {
			t.Errorf("%s: still running %+v", each.name, test.Running())
		}
	}
}

func TestAStaleResultAtStartIsClosedAtOnce(t *testing.T) {
	test := newTestService(t)
	entry := test.startedUpdate()
	atStart := endedResult(entry, rootapi.UpdateFailed, "The update unit did not start.")
	test.FollowFromStart(context.Background(), atStart)
	if result, _ := test.entryAndSteps(entry); result != activity.Failed || len(test.messages()) != 1 {
		t.Errorf("entry %s, messages %+v", result, test.messages())
	}
}

func TestAnEntryAlreadyClosedIsToldOnce(t *testing.T) {
	test := newTestService(t)
	test.reach.Own = releaserules.Build{Version: "0.11.0", Built: 2000, Deploy: 1}
	entry := test.startedUpdate()
	done := endedResult(entry, rootapi.UpdateDone, "")
	test.FollowFromStart(context.Background(), done)
	test.FollowFromStart(context.Background(), done)
	if messages := test.messages(); len(messages) != 1 {
		t.Errorf("messages: %+v", messages)
	}
	if result, _ := test.entryAndSteps(entry); result != activity.Done {
		t.Errorf("entry: %s", result)
	}
}

func TestTheStartEmptiesTheUpdateFolder(t *testing.T) {
	test := newTestService(t)
	if err := test.emptyFolder(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(test.reach.Folder, "SHA256SUMS.part"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	test.FollowFromStart(context.Background(), rootapi.PanelUpdate{})
	if entries := test.folderEntries(); len(entries) != 0 {
		t.Errorf("left: %v", entries)
	}
	if KeptEntry(rootapi.PanelUpdate{}) != 0 {
		t.Error("no result keeps an entry")
	}
}

func TestTheLook(t *testing.T) {
	test := offering(t)
	test.clock.pass(time.Minute)
	test.root.afterStage = func(fields rootapi.StagePanelUpdateFields) []rootapi.PanelUpdate {
		return []rootapi.PanelUpdate{endedResult(fields.Entry, rootapi.UpdateFailed, "x")}
	}
	watcherFor := func(what string) Watcher {
		return test.log.Watch(func(string) activity.Entry {
			return activity.Entry{What: what, For: activity.ForServer, StartedBy: activity.StartedByPanel}
		})
	}
	requests := test.stand.requestCount()
	test.Look(context.Background(), watcherFor)
	if test.stand.requestCount() != requests || test.root.stagedCount() != 0 {
		t.Fatal("the look ran with the tick off")
	}
	test.automatic = true
	test.Look(context.Background(), watcherFor)
	test.Wait()
	if test.root.stagedCount() != 1 {
		t.Fatalf("the look staged %d releases", test.root.stagedCount())
	}
	entries, err := test.log.Entries(context.Background())
	if err != nil || len(entries) != 1 || entries[0].StartedBy != activity.StartedByPanel || entries[0].What != "Update the panel to 0.11.0" {
		t.Fatalf("entries: %+v, %v", entries, err)
	}
	requests = test.stand.requestCount()
	test.clock.pass(23 * time.Hour)
	test.Look(context.Background(), watcherFor)
	if test.stand.requestCount() != requests {
		t.Error("the look checked again within 24 hours")
	}
	test.clock.pass(time.Hour)
	test.Look(context.Background(), watcherFor)
	test.Wait()
	if test.stand.requestCount() == requests || test.root.stagedCount() != 2 {
		t.Errorf("the look after 24 hours: %d requests, %d staged", test.stand.requestCount()-requests, test.root.stagedCount())
	}
}

func TestTheLookWaitsForRunningEntriesWithoutANewCheck(t *testing.T) {
	test := newTestService(t)
	test.automatic = true
	test.stand.set(test.release("0.11.0", 2000, 1))
	test.root.afterStage = func(fields rootapi.StagePanelUpdateFields) []rootapi.PanelUpdate {
		return []rootapi.PanelUpdate{endedResult(fields.Entry, rootapi.UpdateFailed, "x")}
	}
	other := test.watcher("Back up the server")
	other.Begin(context.Background(), "", []string{"a"})
	test.Look(context.Background(), test.watcher)
	if test.root.stagedCount() != 0 {
		t.Fatal("an update started while another entry ran")
	}
	other.End(context.Background(), false)
	requests := test.stand.requestCount()
	test.clock.pass(time.Hour)
	test.Look(context.Background(), test.watcher)
	test.Wait()
	if test.root.stagedCount() != 1 || test.stand.requestCount() != requests+3 {
		t.Errorf("the next look: %d staged, %d requests", test.root.stagedCount(), test.stand.requestCount()-requests)
	}
	var whats []string
	entries, _ := test.log.Entries(context.Background())
	for _, entry := range entries {
		whats = append(whats, entry.What)
	}
	if !slices.Contains(whats, "Update the panel to 0.11.0") {
		t.Errorf("entries: %v", whats)
	}
}
