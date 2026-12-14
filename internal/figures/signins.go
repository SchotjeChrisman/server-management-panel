package figures

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
)

// This file holds the look's reads of the sign-ins in the journal, of SSH and of the mailboxes,
// on from the moment of the last line taken, which log_positions keeps in the look's one
// transaction; and the hand-over of the failures of the three services and of the mailboxes'
// sign-ins after it.

// SignInsOfSMTP names the failed sign-ins to send mail, which Exim's log holds, beside the
// services of read_sign_ins.
const SignInsOfSMTP = "smtp"

// maxSignInReadsPerLook bounds the reads of one journal in one look; the next look goes on where
// the last one stopped.
const maxSignInReadsPerLook = 10

// signInJournals are the two reads of the journal, each with the name log_positions keeps the
// moment of its last line taken under, in microseconds since 1970.
var signInJournals = []struct{ service, log string }{
	{rootapi.SignInsOfSSH, "journal ssh.service"},
	{rootapi.SignInsOfMailboxes, "journal dovecot.service"},
}

// journalRead is what a look read of one journal; isRead is false when it was not read, because
// the service is not installed or the first read failed.
type journalRead struct {
	service, log    string
	isRead          bool
	lastMomentMicro int64
	failures        []rootapi.SignInFailure
	signedIn        []rootapi.SignedIn
}

// readSignIns reads both journals. A read that fails ends that journal's reads; what the reads
// before it took stands with its moment, and the failure comes back beside it.
func (service *Service) readSignIns(ctx context.Context, moment time.Time) ([]journalRead, error) {
	var reads []journalRead
	var errs []error
	for _, journal := range signInJournals {
		read, err := service.readJournal(ctx, moment, journal.service, journal.log)
		reads = append(reads, read)
		errs = append(errs, err)
	}
	return reads, errors.Join(errs...)
}

// readJournal reads one journal on from the moment stored, at most maxSignInReadsPerLook reads
// while more is left. Without a stored moment it begins carerules.FailureWindowSeconds before the
// look, the window that counts toward a block.
func (service *Service) readJournal(ctx context.Context, moment time.Time, journalService, log string) (journalRead, error) {
	read := journalRead{service: journalService, log: log}
	err := service.database.QueryRowContext(ctx, "SELECT position FROM log_positions WHERE log = ?", log).Scan(&read.lastMomentMicro)
	if errors.Is(err, sql.ErrNoRows) {
		read.lastMomentMicro = moment.Add(-carerules.FailureWindowSeconds * time.Second).UnixMicro()
	} else if err != nil {
		return read, fmt.Errorf("read the moment of the last %s sign-in taken: %w", journalService, err)
	}
	for range maxSignInReadsPerLook {
		answer, err := service.reach.ReadSignIns(ctx, rootapi.SignInsFields{Service: journalService, SinceMicro: read.lastMomentMicro})
		var refused *rootapi.RefusedError
		if errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable {
			return read, nil
		}
		if err != nil {
			return read, fmt.Errorf("read the %s sign-ins: %w", journalService, err)
		}
		read.isRead = true
		read.lastMomentMicro = max(read.lastMomentMicro, answer.LastMomentMicro)
		read.failures = append(read.failures, answer.Failures...)
		read.signedIn = append(read.signedIn, answer.SignedIn...)
		if !answer.HasMore {
			break
		}
	}
	return read, nil
}

// writeSignInPositions stores the moment of the last line taken of each journal that was read.
func writeSignInPositions(ctx context.Context, database executor, reads []journalRead) error {
	const statement = `INSERT INTO log_positions (log, inode, position) VALUES (?, 0, ?)
		ON CONFLICT (log) DO UPDATE SET position = excluded.position`
	for _, read := range reads {
		if !read.isRead {
			continue
		}
		if _, err := database.ExecContext(ctx, statement, read.log, read.lastMomentMicro); err != nil {
			return fmt.Errorf("store the moment of the last %s sign-in taken: %w", read.service, err)
		}
	}
	return nil
}

// handOverSignIns hands the failures of each journal and of sending mail to the program, and the
// mailboxes' sign-ins that succeeded, after the look stored where it stopped. A failure of one
// hand-over does not stop the next.
func (service *Service) handOverSignIns(ctx context.Context, reads []journalRead, smtpFailures []rootapi.SignInFailure) error {
	var errs []error
	for _, read := range reads {
		if len(read.failures) > 0 {
			errs = append(errs, service.reach.NoteSignInFailures(ctx, read.service, read.failures))
		}
		if len(read.signedIn) > 0 {
			errs = append(errs, service.reach.NoteMailboxSignIns(ctx, read.signedIn))
		}
	}
	if len(smtpFailures) > 0 {
		errs = append(errs, service.reach.NoteSignInFailures(ctx, SignInsOfSMTP, smtpFailures))
	}
	return errors.Join(errs...)
}
