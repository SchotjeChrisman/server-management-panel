package activity

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

var testNow = time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)

func newTestLog(t *testing.T) *Log {
	t.Helper()
	// Foreign keys are on, as the panel opens its database: the steps go with their entry.
	database, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "panel.db")+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	for _, statements := range []string{Schema, StepsSchema} {
		if _, err := database.Exec(statements); err != nil {
			t.Fatal(err)
		}
	}
	return New(database, func() time.Time { return testNow })
}

func (log *Log) mustRecord(t *testing.T, entry Entry) {
	t.Helper()
	if err := log.Record(context.Background(), entry); err != nil {
		t.Fatal(err)
	}
}

func (log *Log) mustRead(t *testing.T) []Entry {
	t.Helper()
	entries, err := log.Entries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestEntriesComeBackAsWrittenNewestFirst(t *testing.T) {
	log := newTestLog(t)
	older := Entry{
		What: "Create reseller hostco", For: "hostco", StartedBy: "boss",
		Started: testNow.Add(-time.Hour), Took: 42 * time.Second, Result: Done,
	}
	newer := Entry{
		What: "Save Server settings", For: ForServer, StartedBy: StartedByToken("boss", `Deploy <b>"CI"</b>`),
		Started: testNow, Took: 3 * time.Millisecond, Result: Failed,
	}
	log.mustRecord(t, older)
	log.mustRecord(t, newer)
	// Two entries of one moment come back in the order they were written, the later one first.
	log.mustRecord(t, Entry{What: "Sign out", For: "hostco", StartedBy: StartedByActing("boss", "hostco"), Started: testNow, Result: Done})

	entries := log.mustRead(t)
	if len(entries) != 3 {
		t.Fatalf("%d entries, want 3", len(entries))
	}
	if entries[0].What != "Sign out" || entries[0].StartedBy != "boss as hostco" {
		t.Errorf("the newest entry is %+v", entries[0])
	}
	for position, want := range map[int]Entry{1: newer, 2: older} {
		got := entries[position]
		if !got.Started.Equal(want.Started) {
			t.Errorf("entry %d started %v, want %v", position, got.Started, want.Started)
		}
		// The log numbers the entries in the order they were written.
		got.Started, want.Number = want.Started, int64(3-position)
		if got != want {
			t.Errorf("entry %d is %+v, want %+v", position, got, want)
		}
	}
}

func TestStartedByPhrases(t *testing.T) {
	if got := StartedByActing("chris", "hostco"); got != "chris as hostco" {
		t.Errorf("an acting session is written as %q", got)
	}
	if got := StartedByToken("chris", "Deploy from CI"); got != "chris (token Deploy from CI)" {
		t.Errorf("a token is written as %q", got)
	}
}

func TestResultOutsideTheFourIsRefused(t *testing.T) {
	log := newTestLog(t)
	if err := log.Record(context.Background(), Entry{What: "Something", For: ForServer, StartedBy: StartedByPanel, Started: testNow, Result: "half"}); err == nil {
		t.Error("an entry with the result \"half\" was written")
	}
}

func TestEntryLeftRunningIsFailedAtStart(t *testing.T) {
	log := newTestLog(t)
	log.mustRecord(t, Entry{What: "Add domain example.org", For: "alice", StartedBy: "alice", Started: testNow, Result: Running})
	log.mustRecord(t, Entry{What: "Create user alice", For: "alice", StartedBy: "hostco", Started: testNow.Add(-time.Minute), Result: Done})

	if err := log.FailRunning(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries := log.mustRead(t)
	if entries[0].Result != Failed || entries[1].Result != Done {
		t.Errorf("after the start the results are %s and %s, want failed and done", entries[0].Result, entries[1].Result)
	}
}

func TestEntriesOlderThanAYearAreRemoved(t *testing.T) {
	log := newTestLog(t)
	log.mustRecord(t, Entry{What: "too old", For: ForServer, StartedBy: StartedByPanel, Started: testNow.Add(-EntriesKept - time.Second), Result: Done})
	log.mustRecord(t, Entry{What: "a year old", For: ForServer, StartedBy: StartedByPanel, Started: testNow.Add(-EntriesKept), Result: Done})
	log.mustRecord(t, Entry{What: "new", For: ForServer, StartedBy: StartedByPanel, Started: testNow, Result: Done})

	if err := log.RemoveOld(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries := log.mustRead(t)
	if len(entries) != 2 || entries[0].What != "new" || entries[1].What != "a year old" {
		t.Errorf("left after removing are %+v, want the two entries of the last 365 days", entries)
	}
}
