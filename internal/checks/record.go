package checks

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"serverpanel/internal/monitorrules"
)

// change is what a run changed of its check: whether it went down at it, or answered again and
// how long it was down, and whether it first saw a certificate with little time left.
type change struct {
	isDown, isUpAgain, isCertificateShort bool
	downFor                               time.Duration
}

// record writes down a run that began at the moment: its row, and the check's state. A check
// counts as down when as many runs in a row failed as its own number says, with an outage from
// that run on, and as up again at the first run that passes, which ends the outage. A run of a
// check that was paused or deleted meanwhile changes nothing. The owner of a user's check is
// told afterwards.
func (service *Service) record(ctx context.Context, number int64, moment time.Time, result Result) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer transaction.Rollback()
	// The run's row is written first: a transaction that begins with a write waits for another
	// writer, where one that reads first fails at once when it comes to write.
	inserted, err := transaction.ExecContext(ctx, `INSERT INTO check_runs (check_number, moment, milliseconds, failure)
		SELECT number, ?, ?, ? FROM checks WHERE number = ? AND NOT paused`, moment.Unix(), lastMilliseconds(result), string(result.Failure.Reason), number)
	if err != nil {
		return fmt.Errorf("note a run of check %d: %w", number, err)
	}
	if count, err := inserted.RowsAffected(); err != nil || count == 0 {
		return err
	}
	check, err := scanCheck(transaction.QueryRowContext(ctx, "SELECT "+checkColumns+" FROM checks WHERE number = ?", number))
	if err != nil {
		return fmt.Errorf("read check %d: %w", number, err)
	}
	changed, err := writeState(ctx, transaction, &check, moment, result)
	if err != nil {
		return fmt.Errorf("note a run of check %s: %w", check.Name, err)
	}
	if err := transaction.Commit(); err != nil {
		return err
	}
	return service.tellOwner(ctx, check, changed, moment)
}

// writeState writes the check's state after a run, and returns what changed.
func writeState(ctx context.Context, transaction *sql.Tx, check *Check, moment time.Time, result Result) (change, error) {
	var changed change
	state := &check.State
	if result.HasPassed() {
		changed.isUpAgain = check.IsDown()
		if changed.isUpAgain {
			changed.downFor = moment.Sub(state.DownSince)
			if _, err := transaction.ExecContext(ctx, "UPDATE check_outages SET ended = ? WHERE check_number = ? AND ended IS NULL", moment.Unix(), check.Number); err != nil {
				return change{}, err
			}
		}
		state.FailuresInRow, state.DownSince = 0, time.Time{}
	} else {
		state.FailuresInRow++
		changed.isDown = !check.IsDown() && state.FailuresInRow >= check.FailuresForDown
		if changed.isDown {
			state.DownSince = moment
			if _, err := transaction.ExecContext(ctx, "INSERT INTO check_outages (check_number, began, reason, reason_first, reason_second) VALUES (?, ?, ?, ?, ?)",
				check.Number, moment.Unix(), string(result.Failure.Reason), result.Failure.First, result.Failure.Second); err != nil {
				return change{}, err
			}
		}
	}
	if result.CertificateEnds != 0 {
		ends := time.Unix(result.CertificateEnds, 0)
		changed.isCertificateShort = hasLittleTimeLeft(ends, moment) && (state.CertificateEnds.IsZero() || !hasLittleTimeLeft(state.CertificateEnds, moment))
		state.CertificateEnds = ends
	}
	state.LastResult, state.HasRun = result, true
	_, err := transaction.ExecContext(ctx, `
		UPDATE checks SET failures_in_row = ?, down_since = ?, last_milliseconds = ?, last_failure = ?, last_failure_first = ?,
			last_failure_second = ?, certificate_ends = ?
		WHERE number = ?`,
		state.FailuresInRow, secondsOrZero(state.DownSince), lastMilliseconds(result), string(result.Failure.Reason), result.Failure.First,
		result.Failure.Second, secondsOrZero(state.CertificateEnds), check.Number)
	return changed, err
}

// hasLittleTimeLeft says whether a certificate that ends then has less than
// monitorrules.LittleTimeLeftDays left at the moment.
func hasLittleTimeLeft(ends, moment time.Time) bool {
	return ends.Sub(moment) < monitorrules.LittleTimeLeftDays*24*time.Hour
}

// lastMilliseconds is a run's milliseconds for the database: NULL when it failed.
func lastMilliseconds(result Result) any {
	if !result.HasPassed() {
		return nil
	}
	return result.Milliseconds
}
