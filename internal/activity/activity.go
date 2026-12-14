// Package activity holds the activity log: what the panel did, for whom, who started it, when,
// how long it took and how it ended. It uses nothing else of the panel: the pages and the API
// write an entry around what they do, so the packages that do the work do not know the log.
//
// The log lives in the web part's database. It is a record for honest use, not proof against
// someone who took over panel-web.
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
	const query = "SELECT what, done_for, started_by, started, took, result FROM activity ORDER BY started DESC, id DESC"
	rows, err := log.database.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read the activity log: %w", err)
	}
	defer rows.Close()

	var entries []Entry
	for rows.Next() {
		var entry Entry
		var started, took int64
		if err := rows.Scan(&entry.What, &entry.For, &entry.StartedBy, &started, &took, &entry.Result); err != nil {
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
// stopped did not finish, so its entry is set to failed.
func (log *Log) FailRunning(ctx context.Context) error {
	const statement = "UPDATE activity SET result = ? WHERE result = ?"
	if _, err := log.database.ExecContext(ctx, statement, string(Failed), string(Running)); err != nil {
		return fmt.Errorf("fail the activity entries that were left running: %w", err)
	}
	return nil
}

// RemoveOld removes the entries that began more than EntriesKept ago.
func (log *Log) RemoveOld(ctx context.Context) error {
	startedBefore := log.now().Add(-EntriesKept).UnixNano()
	if _, err := log.database.ExecContext(ctx, "DELETE FROM activity WHERE started < ?", startedBefore); err != nil {
		return fmt.Errorf("remove old activity entries: %w", err)
	}
	return nil
}
