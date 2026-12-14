package activity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// StepsSchema is what milestone 3 adds to the table of Schema, for the step that brings a
// database file up to it: an entry can end as stopped and carries the mark that asks for that,
// and it has steps and output lines, which go with it. SQLite cannot change the CHECK of a
// table that exists, so the table is made anew and takes over its rows.
const StepsSchema = `
CREATE TABLE activity_with_stop (
	id         INTEGER PRIMARY KEY,
	what       TEXT NOT NULL,
	done_for   TEXT NOT NULL,
	started_by TEXT NOT NULL,
	started    INTEGER NOT NULL,
	took       INTEGER NOT NULL,
	result     TEXT NOT NULL CHECK (result IN ('running', 'done', 'failed', 'stopped')),
	stop_asked INTEGER NOT NULL DEFAULT 0
) STRICT;
INSERT INTO activity_with_stop (id, what, done_for, started_by, started, took, result)
	SELECT id, what, done_for, started_by, started, took, result FROM activity;
DROP TABLE activity;
ALTER TABLE activity_with_stop RENAME TO activity;
CREATE INDEX activity_by_started ON activity (started);
CREATE TABLE activity_steps (
	entry    INTEGER NOT NULL REFERENCES activity (id) ON DELETE CASCADE,
	position INTEGER NOT NULL,
	phrase   TEXT NOT NULL,
	state    TEXT NOT NULL CHECK (state IN ('waiting', 'running', 'done', 'failed', 'not done')),
	PRIMARY KEY (entry, position)
) STRICT;
CREATE TABLE activity_output (
	id     INTEGER PRIMARY KEY,
	entry  INTEGER NOT NULL REFERENCES activity (id) ON DELETE CASCADE,
	moment INTEGER NOT NULL,
	line   TEXT NOT NULL
) STRICT;
CREATE INDEX activity_output_by_entry ON activity_output (entry);
`

// StepState is how far one step of an entry is.
type StepState string

const (
	StepWaiting StepState = "waiting"
	StepRunning StepState = "running"
	StepDone    StepState = "done"
	StepFailed  StepState = "failed"
	// StepNotDone is a step that was never started, because a step before it failed or the
	// job was stopped.
	StepNotDone StepState = "not done"
)

// Step is one step of an entry.
type Step struct {
	// Phrase is a fixed phrase of the program with checked names in it, such as "Write web
	// server configuration of example.org".
	Phrase string
	State  StepState
}

// OutputLine is one line the root service answered for a step, with the moment it arrived.
type OutputLine struct {
	Moment time.Time
	Text   string
}

// Steps returns the steps of an entry in their order. An entry of something that is done in
// one go has none.
func (log *Log) Steps(ctx context.Context, number int64) ([]Step, error) {
	rows, err := log.database.QueryContext(ctx, "SELECT phrase, state FROM activity_steps WHERE entry = ? ORDER BY position", number)
	if err != nil {
		return nil, fmt.Errorf("read the steps of activity entry %d: %w", number, err)
	}
	defer rows.Close()

	var steps []Step
	for rows.Next() {
		var step Step
		if err := rows.Scan(&step.Phrase, &step.State); err != nil {
			return nil, fmt.Errorf("read a step of activity entry %d: %w", number, err)
		}
		steps = append(steps, step)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the steps of activity entry %d: %w", number, err)
	}
	return steps, nil
}

// Output returns the output lines of an entry in the order they were written.
func (log *Log) Output(ctx context.Context, number int64) ([]OutputLine, error) {
	rows, err := log.database.QueryContext(ctx, "SELECT moment, line FROM activity_output WHERE entry = ? ORDER BY id", number)
	if err != nil {
		return nil, fmt.Errorf("read the output of activity entry %d: %w", number, err)
	}
	defer rows.Close()

	var lines []OutputLine
	for rows.Next() {
		var line OutputLine
		var moment int64
		if err := rows.Scan(&moment, &line.Text); err != nil {
			return nil, fmt.Errorf("read an output line of activity entry %d: %w", number, err)
		}
		line.Moment = time.Unix(0, moment)
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the output of activity entry %d: %w", number, err)
	}
	return lines, nil
}

// Stop marks a running entry: its job starts no further step and ends as stopped. The step
// that runs is finished first, and what was done stays done. by is the admin who asks, whom the
// entry's output names. An entry that does not run, or is marked already, is left as it is.
func (log *Log) Stop(ctx context.Context, number int64, by string) error {
	err := log.inTransaction(ctx, func(transaction *sql.Tx) error {
		const mark = "UPDATE activity SET stop_asked = 1 WHERE id = ? AND result = 'running' AND stop_asked = 0"
		marked, err := transaction.ExecContext(ctx, mark, number)
		if err != nil {
			return err
		}
		if count, err := marked.RowsAffected(); err != nil || count == 0 {
			return err
		}
		return writeOutput(ctx, transaction, number, log.now(), []string{"Stop asked by " + by})
	})
	if err != nil {
		return fmt.Errorf("mark activity entry %d to stop: %w", number, err)
	}
	return nil
}

// Close ends a running entry that an earlier run of the panel may have begun, with how its step at
// this position ended and what it said. It says whether the entry was still running, so that
// what follows a close, such as a message, happens once. The steps that wait were not done.
func (log *Log) Close(ctx context.Context, number int64, position int, output []string, hasFailed bool) (wasRunning bool, err error) {
	stepState, result := StepDone, Done
	if hasFailed {
		stepState, result = StepFailed, Failed
	}
	err = log.inTransaction(ctx, func(transaction *sql.Tx) error {
		var started int64
		const read = "SELECT started FROM activity WHERE id = ? AND result = 'running'"
		if err := transaction.QueryRowContext(ctx, read, number).Scan(&started); errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		took := log.now().Sub(time.Unix(0, started))
		statements := []struct {
			statement string
			values    []any
		}{
			{"UPDATE activity SET result = ?, took = ? WHERE id = ?", []any{string(result), int64(took), number}},
			{"UPDATE activity_steps SET state = ? WHERE entry = ? AND position = ?", []any{string(stepState), number, position}},
			{"UPDATE activity_steps SET state = ? WHERE entry = ? AND state = ?", []any{string(StepNotDone), number, string(StepWaiting)}},
		}
		for _, each := range statements {
			if _, err := transaction.ExecContext(ctx, each.statement, each.values...); err != nil {
				return err
			}
		}
		wasRunning = true
		return writeOutput(ctx, transaction, number, log.now(), output)
	})
	if err != nil {
		return false, fmt.Errorf("close activity entry %d: %w", number, err)
	}
	return wasRunning, nil
}

// writeOutput adds output lines to an entry, all of one moment.
func writeOutput(ctx context.Context, transaction *sql.Tx, number int64, moment time.Time, lines []string) error {
	for _, line := range lines {
		const statement = "INSERT INTO activity_output (entry, moment, line) VALUES (?, ?, ?)"
		if _, err := transaction.ExecContext(ctx, statement, number, moment.UnixNano(), line); err != nil {
			return err
		}
	}
	return nil
}
