package figures

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/mailqueue"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/processes"
)

const (
	lookInterval   = monitorrules.LookSeconds * time.Second
	secondsPerHour = 3600
	// wholeShare is a share of 100 % in hundredths of a per cent.
	wholeShare = 100 * hundredths
)

// LookEveryMinute is the goroutine of the look: it waits for the start of the next minute of the
// clock, looks, hands afterEachLook the look's moment, and waits again. A look starts only when
// the one before has ended, so a minute a slow look ran into is skipped and has no row. It ends
// with ctx.
func (service *Service) LookEveryMinute(ctx context.Context, afterEachLook func(ctx context.Context, moment time.Time)) {
	for {
		now := service.now()
		start := nextMinuteStart(now)
		select {
		case <-ctx.Done():
			return
		case <-service.reach.After(start.Sub(now)):
		}
		if err := service.look(ctx, start); err != nil {
			log.Printf("the look at the server at %s: %v", start.Format(time.TimeOnly), err)
		}
		afterEachLook(ctx, start)
	}
}

// nextMinuteStart is the start of the minute after the one now is in.
func nextMinuteStart(now time.Time) time.Time {
	return now.Truncate(lookInterval).Add(lookInterval)
}

// look reads the machine, the processes, the sites' logs, the two servers, the mail and the
// sign-ins in the journal, writes the minute row of the moment with the rows of the accounts, the
// busy processes, the sites, the mail and the places in the logs in one transaction, has the
// accounts at the daily limit of mail held, hands over the sign-ins, and then writes the hour rows of every ended hour that has minute rows and none of its own yet. The row is
// written also when a part could not be read; that figure stays empty, and without the processes
// the accounts get no row and the busy processes stay as they were.
func (service *Service) look(ctx context.Context, moment time.Time) error {
	reading, readErr := readMachine(ctx, service.reach, moment)
	figures := minuteFigures(service.lastReading, reading)
	service.lastReading = reading
	processesLook, processesErr := service.reach.LookAtProcesses(ctx, moment)
	if processesErr != nil {
		processesErr = fmt.Errorf("read the processes: %w", processesErr)
	} else {
		figures[Processes] = measured(int64(processesLook.Counted))
	}
	visits, hasVisits, visitsErr := service.readVisits(ctx)
	if hasVisits {
		visitFigures(visits, &figures)
	}
	webErr := service.readWebWorkers(ctx, &figures)
	databaseErr := service.readDatabase(ctx, moment, &figures)
	mail, mailErr := service.lookAtMail(ctx)
	mailFigures(mail, &figures)
	signIns, signInsErr := service.readSignIns(ctx, moment)
	readErrs := errors.Join(readErr, processesErr, visitsErr, webErr, databaseErr, mailErr, signInsErr)
	seen := lookSeen{
		moment: moment, figures: figures, processes: processesLook, hasProcesses: processesErr == nil, visits: visits, mail: mail,
		signIns: signIns,
	}
	written, err := service.writeLook(ctx, seen)
	if err != nil {
		return errors.Join(readErrs, err)
	}
	holdErr := service.reach.HoldMail(ctx, written.held, written.newlyHeld)
	handOverErr := service.handOverSignIns(ctx, signIns, mail.SignInFailures)
	return errors.Join(readErrs, holdErr, handOverErr, service.writeEndedHours(ctx, moment))
}

// lookSeen is what a look saw and writes.
type lookSeen struct {
	moment       time.Time
	figures      Figures
	processes    processes.Look
	hasProcesses bool
	visits       visitsRead
	mail         mailqueue.Look
	signIns      []journalRead
}

// writeLook writes what a look saw in one transaction, so that a position in a log is stored
// with what was read up to it, and answers what writing the mail found.
func (service *Service) writeLook(ctx context.Context, seen lookSeen) (mailWritten, error) {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return mailWritten{}, fmt.Errorf("write the look: %w", err)
	}
	defer transaction.Rollback()
	written, err := writeMail(ctx, transaction, seen.moment, seen.mail)
	if err != nil {
		return mailWritten{}, err
	}
	if seen.mail.IsLogRead {
		seen.figures[MailBounced] = measured(written.bounced)
	}
	if err := writeMinute(ctx, transaction, seen.moment, seen.figures); err != nil {
		return mailWritten{}, err
	}
	if seen.hasProcesses {
		if err := writeAccounts(ctx, transaction, seen.moment, seen.processes.Accounts); err != nil {
			return mailWritten{}, err
		}
		if err := writeBusyProcesses(ctx, transaction, seen.moment, seen.processes.Busy); err != nil {
			return mailWritten{}, err
		}
		if err := writePoolsAtLimit(ctx, transaction, seen.moment, seen.processes.Pools); err != nil {
			return mailWritten{}, err
		}
	}
	if err := writeVisits(ctx, transaction, seen.visits); err != nil {
		return mailWritten{}, err
	}
	if err := writeSiteErrors(ctx, transaction, seen.moment, seen.visits); err != nil {
		return mailWritten{}, err
	}
	if err := writeSignInPositions(ctx, transaction, seen.signIns); err != nil {
		return mailWritten{}, err
	}
	if err := transaction.Commit(); err != nil {
		return mailWritten{}, fmt.Errorf("write the look: %w", err)
	}
	return written, nil
}

// minuteFigures are the figures of a look from what it read and what the look before it read.
// The counters count from the start of the server, so a figure is their growth; without a reading
// before, or without the counter in either, it stays empty. Bytes are per minute, so a skipped
// minute does not count double.
func minuteFigures(before, now machineReading) Figures {
	figures := now.gauges
	if before.cpu != nil && now.cpu != nil {
		figures[Processor], figures[DiskWait] = processorShares(*before.cpu, *now.cpu)
	}
	seconds := int64(now.moment.Sub(before.moment) / time.Second)
	if seconds <= 0 {
		return figures
	}
	if before.disk != nil && now.disk != nil {
		figures[DiskRead] = perMinute(bytesPerSector*int64(growth(before.disk.read, now.disk.read)), seconds)
		figures[DiskWritten] = perMinute(bytesPerSector*int64(growth(before.disk.written, now.disk.written)), seconds)
	}
	if before.network != nil && now.network != nil {
		figures[NetworkReceived] = perMinute(growth(before.network.Received, now.network.Received), seconds)
		figures[NetworkSent] = perMinute(growth(before.network.Sent, now.network.Sent), seconds)
	}
	return figures
}

// processorShares are the share of the processors' time spent working (everything but idle and
// waiting for the disk) and the share spent waiting for the disk, of the growth of all eight
// figures. The figures are judged together: when their sum fell the server started again and
// they count from zero; a single figure that fell while the sum grew grows by nothing, since the
// kernel lets the time waiting for the disk go back a little (proc(5)).
func processorShares(before, now logparse.CPUTimes) (processor, diskWait sql.NullInt64) {
	if now.All < before.All {
		before = logparse.CPUTimes{}
	}
	all := now.All - before.All
	if all == 0 {
		return sql.NullInt64{}, sql.NullInt64{}
	}
	idle := min(grownOrNothing(before.Idle, now.Idle), all)
	waiting := min(grownOrNothing(before.DiskWait, now.DiskWait), all-idle)
	working := all - idle - waiting
	return measured(shareOf(working, all)), measured(shareOf(waiting, all))
}

// shareOf is part of whole in hundredths of a per cent, rounded.
func shareOf(part, whole uint64) int64 {
	return int64((part*wholeShare + whole/2) / whole)
}

func grownOrNothing(before, now uint64) uint64 {
	if now < before {
		return 0
	}
	return now - before
}

// growth is how much a counter grew; one that fell was reset by a restart and counts from zero.
func growth[Count int64 | uint64](before, now Count) Count {
	if now < before {
		return now
	}
	return now - before
}

// perMinute is a growth over seconds as the growth of one minute, rounded.
func perMinute(grown, seconds int64) sql.NullInt64 {
	return measured((grown*monitorrules.LookSeconds + seconds/2) / seconds)
}

// writeMinute writes the row of a look.
func writeMinute(ctx context.Context, database executor, moment time.Time, figures Figures) error {
	values := []any{moment.Unix()}
	for figure := range figureCount {
		values = append(values, figures[figure])
	}
	statement := "INSERT INTO server_minutes (moment, " + strings.Join(columnsOf(minuteColumn), ", ") + ") VALUES (?" + strings.Repeat(", ?", int(figureCount)) + ")"
	if _, err := database.ExecContext(ctx, statement, values...); err != nil {
		return fmt.Errorf("write the figures of the look: %w", err)
	}
	return nil
}

// writeEndedHours writes the hour row of every hour that ended before the moment's hour, has
// minute rows and comes after the newest hour row. An hour row is the average and the highest of
// each figure over its minute rows; an hour without any has no row. Minute rows are only ever
// written for the moment of a look, so an hour before the newest hour row gains none later.
func (service *Service) writeEndedHours(ctx context.Context, moment time.Time) error {
	columns := []string{"moment"}
	selected := []string{fmt.Sprintf("moment / %d * %d AS hour", secondsPerHour, secondsPerHour)}
	for figure := range figureCount {
		columns = append(columns, averageColumn(figure), highestColumn(figure))
		selected = append(selected, "CAST(round(avg("+columnOf[figure]+")) AS INTEGER)", "max("+columnOf[figure]+")")
	}
	statement := "INSERT INTO server_hours (" + strings.Join(columns, ", ") + ") SELECT " + strings.Join(selected, ", ") + `
		FROM server_minutes
		WHERE moment >= coalesce((SELECT max(moment) + ? FROM server_hours), 0) AND moment < ?
		GROUP BY hour`
	thisHour := moment.Unix() / secondsPerHour * secondsPerHour
	if _, err := service.database.ExecContext(ctx, statement, secondsPerHour, thisHour); err != nil {
		return fmt.Errorf("write the hour rows of the figures: %w", err)
	}
	return nil
}
