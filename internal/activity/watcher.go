package activity

import (
	"context"
	"database/sql"
	"log"
	"time"
)

// Watcher writes the jobs it is told of to the log, each as an entry of its own with its
// steps, while the job runs. The packages that do the work are handed one as the watcher of
// their jobs and so do not know the log.
//
// A job has happened whether or not the log can be written: what the log cannot take goes to
// the server's log, and the job goes on.
type Watcher struct {
	entries *Log
	// entryOf names the entry of a job: what it does, for whom, and who started it. subject is
	// what the job is about, a name the package that runs it has checked.
	entryOf func(subject string) Entry

	// number is the entry of the job that runs; 0 when it could not be written.
	number   int64
	started  time.Time
	hasBegun bool
}

// Watch returns the watcher for the jobs of one request, or of something the panel does by
// itself. entryOf sets What, For and StartedBy of the entry of each job.
func (log *Log) Watch(entryOf func(subject string) Entry) *Watcher {
	return &Watcher{entries: log, entryOf: entryOf}
}

// HasBegun says whether a job was begun, and so whether the log has an entry of it or the
// server's log says why not.
func (watcher *Watcher) HasBegun() bool {
	return watcher.hasBegun
}

// Entry is the number of the entry of the job that was begun last; 0 before the first and when
// it could not be written.
func (watcher *Watcher) Entry() int64 {
	return watcher.number
}

// Begin writes the running entry of a job that is about to do these steps, each waiting.
func (watcher *Watcher) Begin(ctx context.Context, subject string, steps []string) {
	entry := watcher.entryOf(subject)
	entry.Started, entry.Result = watcher.entries.now(), Running
	watcher.started, watcher.hasBegun, watcher.number = entry.Started, true, 0

	err := watcher.write(ctx, func(ctx context.Context, transaction *sql.Tx) error {
		const statement = "INSERT INTO activity (what, done_for, started_by, started, took, result) VALUES (?, ?, ?, ?, 0, ?)"
		written, err := transaction.ExecContext(ctx, statement, entry.What, entry.For, entry.StartedBy, entry.Started.UnixNano(), string(Running))
		if err != nil {
			return err
		}
		number, err := written.LastInsertId()
		if err != nil {
			return err
		}
		for position, phrase := range steps {
			const statement = "INSERT INTO activity_steps (entry, position, phrase, state) VALUES (?, ?, ?, ?)"
			if _, err := transaction.ExecContext(ctx, statement, number, position, phrase, string(StepWaiting)); err != nil {
				return err
			}
		}
		watcher.number = number
		return nil
	})
	if err != nil {
		watcher.number = 0
		log.Printf("the activity entry %q was not written: %v", entry.What, err)
	}
}

// StepStarts looks at the stop mark before a step starts and answers whether the job goes on.
// With the mark set it does not: the steps that wait become not done and the entry ends as
// stopped. Without it the step is running.
func (watcher *Watcher) StepStarts(ctx context.Context, position int) (goesOn bool) {
	goesOn = true
	watcher.update(ctx, func(ctx context.Context, transaction *sql.Tx) error {
		// One statement that writes, and no look at the mark before it: a transaction that
		// reads first and writes then can be refused when another writer came between.
		const statement = `UPDATE activity_steps SET state = ? WHERE entry = ? AND position = ?
			AND NOT (SELECT stop_asked FROM activity WHERE id = ?)`
		started, err := transaction.ExecContext(ctx, statement, string(StepRunning), watcher.number, position, watcher.number)
		if err != nil {
			return err
		}
		if count, err := started.RowsAffected(); err != nil || count > 0 {
			return err
		}
		goesOn = false
		return watcher.end(ctx, transaction, Stopped)
	})
	return goesOn
}

// StepEnded writes how a step ended and what the root service answered for it.
func (watcher *Watcher) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
	state := StepDone
	if hasFailed {
		state = StepFailed
	}
	watcher.update(ctx, func(ctx context.Context, transaction *sql.Tx) error {
		if err := watcher.setStep(ctx, transaction, position, state); err != nil {
			return err
		}
		return writeOutput(ctx, transaction, watcher.number, watcher.entries.now(), output)
	})
}

// End writes how the job ended. A job that was stopped stays stopped.
func (watcher *Watcher) End(ctx context.Context, hasFailed bool) {
	result := Done
	if hasFailed {
		result = Failed
	}
	watcher.update(ctx, func(ctx context.Context, transaction *sql.Tx) error {
		return watcher.end(ctx, transaction, result)
	})
}

// IsStopAsked looks at the stop mark while a step runs, for a step that can end early, such as a
// long job between two of its progress lines. Without an entry nobody can ask.
func (watcher *Watcher) IsStopAsked(ctx context.Context) bool {
	if watcher.number == 0 {
		return false
	}
	var isAsked bool
	const statement = "SELECT stop_asked FROM activity WHERE id = ?"
	if err := watcher.entries.database.QueryRowContext(context.WithoutCancel(ctx), statement, watcher.number).Scan(&isAsked); err != nil {
		log.Printf("the stop mark of activity entry %d was not read: %v", watcher.number, err)
		return false
	}
	return isAsked
}

// EndStopped ends a job whose step ended early because a stop was asked.
func (watcher *Watcher) EndStopped(ctx context.Context) {
	watcher.update(ctx, func(ctx context.Context, transaction *sql.Tx) error {
		return watcher.end(ctx, transaction, Stopped)
	})
}

// end gives the entry its result, unless it has one, and the steps that still wait become not
// done: nothing starts them any more.
func (watcher *Watcher) end(ctx context.Context, transaction *sql.Tx, result Result) error {
	const entry = "UPDATE activity SET result = ?, took = ? WHERE id = ? AND result = 'running'"
	if _, err := transaction.ExecContext(ctx, entry, string(result), int64(watcher.entries.now().Sub(watcher.started)), watcher.number); err != nil {
		return err
	}
	const steps = "UPDATE activity_steps SET state = ? WHERE entry = ? AND state = ?"
	_, err := transaction.ExecContext(ctx, steps, string(StepNotDone), watcher.number, string(StepWaiting))
	return err
}

func (watcher *Watcher) setStep(ctx context.Context, transaction *sql.Tx, position int, state StepState) error {
	const statement = "UPDATE activity_steps SET state = ? WHERE entry = ? AND position = ?"
	_, err := transaction.ExecContext(ctx, statement, string(state), watcher.number, position)
	return err
}

// update writes to the entry of the job that runs. Without an entry there is nothing to write.
func (watcher *Watcher) update(ctx context.Context, write func(ctx context.Context, transaction *sql.Tx) error) {
	if watcher.number == 0 {
		return
	}
	if err := watcher.write(ctx, write); err != nil {
		log.Printf("the activity entry %d was not written to: %v", watcher.number, err)
	}
}

// write writes although the browser went away: what the entry tells of has happened.
func (watcher *Watcher) write(ctx context.Context, write func(ctx context.Context, transaction *sql.Tx) error) error {
	ctx = context.WithoutCancel(ctx)
	return watcher.entries.inTransaction(ctx, func(transaction *sql.Tx) error { return write(ctx, transaction) })
}
