// Package activity holds the activity log: what the panel did, for whom, who started it, when,
// how long it took and how it ended. It uses nothing else of the panel: the pages and the API
// write an entry around what they do, so the packages that do the work do not know the log.
//
// An entry of something that changes the server step by step is written while it runs: it has
// steps, the output of each, and a mark an admin sets to stop it between two steps.
//
// The log lives in the web part's database. It is a record for honest use, not proof against
// someone who took over panel-web.
//
// Where what is:
//
//	activity.go   the log and its entries
//	steps.go      the steps and the output of an entry, and the mark that stops it
//	watcher.go    writing an entry while its job runs
package activity

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Schema is the table of this package, for the step that brings a database file up to date.
// The names are kept for the record as plain text: an entry outlives the account it names.
const Schema = `
CREATE TABLE activity (
	id         INTEGER PRIMARY KEY,
	what       TEXT NOT NULL,
	done_for   TEXT NOT NULL,
	started_by TEXT NOT NULL,
	started    INTEGER NOT NULL,
	took       INTEGER NOT NULL,
	result     TEXT NOT NULL CHECK (result IN ('running', 'done', 'failed'))
) STRICT;
CREATE INDEX activity_by_started ON activity (started);
`

// Result is how something ended, or that it has not ended yet.
type Result string

const (
	Running Result = "running"
	Done    Result = "done"
	Failed  Result = "failed"
	// Stopped is a job that an admin stopped between two of its steps.
	Stopped Result = "stopped"
)

// EntriesKept is how long an entry stays in the log.
const EntriesKept = 365 * 24 * time.Hour

const (
	// ForServer stands where an entry is about no account.
	ForServer = "Server"
	// StartedByPanel stands where the panel did something by itself.
	StartedByPanel = "Panel"
)

// StartedByActing names a person who works in the session of another account: "chris as hostco".
func StartedByActing(person, account string) string {
	return person + " as " + account
}

// StartedByToken names a script that came with an API token of an admin:
// "chris (token Deploy from CI)".
func StartedByToken(owner, tokenName string) string {
	return owner + " (token " + tokenName + ")"
}

// Entry is one line of the log.
type Entry struct {
	// Number names the entry in an address. The log gives it; Record does not read it.
	Number int64
	// What is a fixed phrase of the program with a checked name in it. It is never text someone
	// typed, except the name of an API token.
	What string
	// For is the account acted on, or ForServer.
	For string
	// StartedBy is a username, what StartedByActing or StartedByToken returns, or StartedByPanel.
	StartedBy string
	Started   time.Time
	// Took is how long it took; it is not kept while the entry is running.
	Took   time.Duration
	Result Result
	// IsStopAsked says an admin asked the job of this entry to stop. The log sets it; Record
	// does not read it.
	IsStopAsked bool
}

// Log is the activity log in the panel's database.
type Log struct {
	database *sql.DB
	now      func() time.Time
}

// New works on a database that holds the table of Schema. now is the clock.
func New(database *sql.DB, now func() time.Time) *Log {
	return &Log{database: database, now: now}
}

// Record writes one entry.
func (log *Log) Record(ctx context.Context, entry Entry) error {
	const statement = "INSERT INTO activity (what, done_for, started_by, started, took, result) VALUES (?, ?, ?, ?, ?, ?)"
	_, err := log.database.ExecContext(ctx, statement,
		entry.What, entry.For, entry.StartedBy, entry.Started.UnixNano(), int64(entry.Took), string(entry.Result))
	if err != nil {
		return fmt.Errorf("write the activity entry %q: %w", entry.What, err)
	}
	return nil
}

// Entries returns the whole log, newest first.
func (log *Log) Entries(ctx context.Context) ([]Entry, error) {
	return log.entriesWhere(ctx, "1")
}

// NewestFor returns the newest count entries done for an account, newest first.
func (log *Log) NewestFor(ctx context.Context, account string, count int) ([]Entry, error) {
	return log.entriesWhere(ctx, "id IN (SELECT id FROM activity WHERE done_for = ? ORDER BY started DESC, id DESC LIMIT ?)", account, count)
}

// Entry returns the entry with this number, if the log has it.
func (log *Log) Entry(ctx context.Context, number int64) (entry Entry, found bool, err error) {
	entries, err := log.entriesWhere(ctx, "id = ?", number)
	if err != nil || len(entries) == 0 {
		return Entry{}, false, err
	}
	return entries[0], true, nil
}

// entriesWhere returns the entries a condition of the program picks, newest first.
func (log *Log) entriesWhere(ctx context.Context, condition string, values ...any) ([]Entry, error) {
	query := "SELECT id, what, done_for, started_by, started, took, result, stop_asked FROM activity WHERE " + condition + " ORDER BY started DESC, id DESC"
	rows, err := log.database.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, fmt.Errorf("read the activity log: %w", err)
	}
	defer rows.Close()

	var entries []Entry
	for rows.Next() {
		var entry Entry
		var started, took int64
		if err := rows.Scan(&entry.Number, &entry.What, &entry.For, &entry.StartedBy, &started, &took, &entry.Result, &entry.IsStopAsked); err != nil {
			return nil, fmt.Errorf("read an activity entry: %w", err)
		}
		entry.Started = time.Unix(0, started)
		entry.Took = time.Duration(took)
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the activity log: %w", err)
	}
	return entries, nil
}

// FailRunning is for the start of the panel: whatever was still running when the panel last
// stopped did not finish, so its entry is set to failed, with the step it was at; the steps
// after that one were not done.
func (log *Log) FailRunning(ctx context.Context) error {
	return log.FailRunningExcept(ctx, 0)
}

// FailRunningExcept is FailRunning that leaves one entry running: the panel update that is not
// over yet, which the panel that runs now closes when the update's result has ended.
func (log *Log) FailRunningExcept(ctx context.Context, kept int64) error {
	statements := []string{
		"UPDATE activity_steps SET state = 'failed' WHERE state = 'running' AND entry != ?",
		"UPDATE activity_steps SET state = 'not done' WHERE state = 'waiting' AND entry != ?",
		"UPDATE activity SET result = 'failed' WHERE result = 'running' AND id != ?",
	}
	err := log.inTransaction(ctx, func(transaction *sql.Tx) error {
		for _, statement := range statements {
			if _, err := transaction.ExecContext(ctx, statement, kept); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("fail the activity entries that were left running: %w", err)
	}
	return nil
}

// RunningCount is how many entries run now.
func (log *Log) RunningCount(ctx context.Context) (int, error) {
	var count int
	if err := log.database.QueryRowContext(ctx, "SELECT count(*) FROM activity WHERE result = 'running'").Scan(&count); err != nil {
		return 0, fmt.Errorf("count the running activity entries: %w", err)
	}
	return count, nil
}

// inTransaction runs statements that belong together: all of them are written, or none.
func (log *Log) inTransaction(ctx context.Context, write func(transaction *sql.Tx) error) error {
	transaction, err := log.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	if err := write(transaction); err != nil {
		return err
	}
	return transaction.Commit()
}

// RemoveOld removes the entries that began more than EntriesKept ago, with their steps and
// output.
func (log *Log) RemoveOld(ctx context.Context) error {
	startedBefore := log.now().Add(-EntriesKept).UnixNano()
	if _, err := log.database.ExecContext(ctx, "DELETE FROM activity WHERE started < ?", startedBefore); err != nil {
		return fmt.Errorf("remove old activity entries: %w", err)
	}
	return nil
}
