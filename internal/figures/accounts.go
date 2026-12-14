package figures

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"serverpanel/internal/charts"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/processes"
)

// This file holds what the look writes of the panel accounts' processes and what the pages read
// back: a row per account and look that ran something, kept 24 hours; the sums of each day, kept
// 400 days; and the busy processes as events, each with the look it began at and the look that
// found it gone or calmer.

// accountSchema holds the tables of the accounts' figures and of the events. A day is the
// server's date as usage writes it; a moment the start of a look's minute in seconds since 1970.
// An event of kind busy_process names the process's user as the Processes page shows it in
// subject and its pid in value.
const accountSchema = `
CREATE TABLE account_minutes (
	username               TEXT    NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	moment                 INTEGER NOT NULL,
	processor_milliseconds INTEGER NOT NULL,
	memory                 INTEGER NOT NULL,
	processes              INTEGER NOT NULL,
	bytes_written          INTEGER NOT NULL,
	php_workers            INTEGER NOT NULL,
	PRIMARY KEY (username, moment)
) STRICT, WITHOUT ROWID;

CREATE TABLE account_days (
	username               TEXT    NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	day                    TEXT    NOT NULL,
	processor_milliseconds INTEGER NOT NULL DEFAULT 0,
	highest_memory         INTEGER NOT NULL DEFAULT 0,
	bytes_written          INTEGER NOT NULL DEFAULT 0,
	mail_sent              INTEGER NOT NULL DEFAULT 0,
	mail_bounced           INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (username, day)
) STRICT, WITHOUT ROWID;

CREATE TABLE events (
	number   INTEGER PRIMARY KEY AUTOINCREMENT,
	kind     TEXT    NOT NULL CHECK (kind IN ('busy_process', 'pool_at_limit', 'site_errors')),
	subject  TEXT    NOT NULL,
	username TEXT    REFERENCES accounts (username) ON DELETE CASCADE,
	value    INTEGER NOT NULL,
	began    INTEGER NOT NULL,
	ended    INTEGER
) STRICT;
`

const busyProcessEvent = "busy_process"

// dayKey writes a day as the day tables keep it.
func dayKey(day time.Time) string {
	return day.Format(time.DateOnly)
}

// executor is a transaction or the database itself.
type executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// writeAccounts writes the row of each account that ran something at the look and adds it to the
// account's row of the day. An account deleted since the read gets no row.
func writeAccounts(ctx context.Context, database executor, moment time.Time, uses []processes.AccountUse) error {
	const minuteStatement = `INSERT INTO account_minutes (username, moment, processor_milliseconds, memory, processes, bytes_written, php_workers)
		SELECT username, ?, ?, ?, ?, ?, ? FROM accounts WHERE username = ?`
	const dayStatement = `INSERT INTO account_days (username, day, processor_milliseconds, highest_memory, bytes_written)
		SELECT username, ?, ?, ?, ? FROM accounts WHERE username = ?
		ON CONFLICT (username, day) DO UPDATE SET
			processor_milliseconds = processor_milliseconds + excluded.processor_milliseconds,
			highest_memory = max(highest_memory, excluded.highest_memory),
			bytes_written = bytes_written + excluded.bytes_written`
	day := dayKey(moment)
	for _, use := range uses {
		if _, err := database.ExecContext(ctx, minuteStatement, moment.Unix(), use.ProcessorMilliseconds, use.MemoryBytes, use.Processes, use.WrittenBytes, use.PHPWorkers, use.Username); err != nil {
			return fmt.Errorf("write the figures of %s: %w", use.Username, err)
		}
		if _, err := database.ExecContext(ctx, dayStatement, day, use.ProcessorMilliseconds, use.MemoryBytes, use.WrittenBytes, use.Username); err != nil {
			return fmt.Errorf("add to the day of %s: %w", use.Username, err)
		}
	}
	return nil
}

// busyKey tells one busy process from another among the open events: its user and its pid.
type busyKey struct {
	user string
	id   int64
}

// writeBusyProcesses opens an event for each busy process that has none open, from the look it
// began at, and ends every open one whose process is gone or calmer at this look.
func writeBusyProcesses(ctx context.Context, database executor, moment time.Time, busy []processes.BusyProcess) error {
	open, err := openBusyEvents(ctx, database)
	if err != nil {
		return err
	}
	isBusy := map[busyKey]bool{}
	for _, process := range busy {
		key := busyKey{user: process.User, id: process.ID}
		isBusy[key] = true
		if _, isOpen := open[key]; isOpen {
			continue
		}
		const statement = `INSERT INTO events (kind, subject, username, value, began)
			VALUES (?, ?, (SELECT username FROM accounts WHERE username = ?), ?, ?)`
		if _, err := database.ExecContext(ctx, statement, busyProcessEvent, process.User, process.Username, process.ID, process.Began.Unix()); err != nil {
			return fmt.Errorf("write the busy process %d: %w", process.ID, err)
		}
	}
	for key, number := range open {
		if isBusy[key] {
			continue
		}
		if _, err := database.ExecContext(ctx, "UPDATE events SET ended = ? WHERE number = ?", moment.Unix(), number); err != nil {
			return fmt.Errorf("end the busy process %d: %w", key.id, err)
		}
	}
	return nil
}

// openBusyEvents are the numbers of the events of busy processes that have not ended.
func openBusyEvents(ctx context.Context, database executor) (map[busyKey]int64, error) {
	rows, err := database.QueryContext(ctx, "SELECT number, subject, value FROM events WHERE kind = ? AND ended IS NULL", busyProcessEvent)
	if err != nil {
		return nil, fmt.Errorf("read the busy processes: %w", err)
	}
	defer rows.Close()
	open := map[busyKey]int64{}
	for rows.Next() {
		var number int64
		var key busyKey
		if err := rows.Scan(&number, &key.user, &key.id); err != nil {
			return nil, fmt.Errorf("read the busy processes: %w", err)
		}
		open[key] = number
	}
	return open, rows.Err()
}

// AccountFigures are an account's figures at one look; all are empty when that look could not
// read the processes, and 0 when the account ran nothing.
type AccountFigures struct {
	processorMilliseconds sql.NullInt64
	memory                sql.NullInt64
	phpWorkers            sql.NullInt64
}

const (
	millisecondsPerMinute = 60 * 1000
	minutesPerHour        = 60
)

// ProcessorMinutesPerHour is the processor time of the look's minute at the pace of an hour: its
// milliseconds times the minutes of an hour, in minutes.
func (figures AccountFigures) ProcessorMinutesPerHour() charts.Value {
	return scaled(figures.processorMilliseconds, millisecondsPerMinute/minutesPerHour)
}

func (figures AccountFigures) MemoryBytes() charts.Value { return scaled(figures.memory, 1) }
func (figures AccountFigures) PHPWorkers() charts.Value  { return scaled(figures.phpWorkers, 1) }

// accountColumns are the columns of AccountFigures, read for every look of the server: empty
// where the look has no count of processes, 0 where the account has no row.
var accountColumns = []string{
	"CASE WHEN s.processes IS NULL THEN NULL ELSE coalesce(a.processor_milliseconds, 0) END",
	"CASE WHEN s.processes IS NULL THEN NULL ELSE coalesce(a.memory, 0) END",
	"CASE WHEN s.processes IS NULL THEN NULL ELSE coalesce(a.php_workers, 0) END",
}

const accountLooks = " FROM server_minutes s LEFT JOIN account_minutes a ON a.username = ? AND a.moment = s.moment "

func accountTargetsOf(figures *AccountFigures) []any {
	return []any{&figures.processorMilliseconds, &figures.memory, &figures.phpWorkers}
}

// accountPeriodName names the period of an account's charts: the 24 hours its minutes are kept.
const accountPeriodName = "day"

// AccountHistory reads the last 24 hours of an account, one row per look of the server, and the
// figures of the last look.
func (service *Service) AccountHistory(ctx context.Context, username string) (History[AccountFigures], error) {
	period, _ := monitorrules.PeriodNamed(accountPeriodName)
	history := History[AccountFigures]{Period: period}
	history.From, history.To = service.periodBounds(period)
	query := "SELECT s.moment, " + strings.Join(accountColumns, ", ") + accountLooks + "WHERE s.moment >= ? AND s.moment < ? ORDER BY s.moment"
	var err error
	history.Rows, err = readRows(ctx, service.database, query, []any{username, history.From.Unix(), history.To.Unix()}, func(row *HistoryRow[AccountFigures]) []any {
		return accountTargetsOf(&row.Average)
	}, func(row *HistoryRow[AccountFigures]) { row.Highest = row.Average })
	if err != nil {
		return History[AccountFigures]{}, err
	}
	latest, err := readRows(ctx, service.database, "SELECT s.moment, "+strings.Join(accountColumns, ", ")+accountLooks+"ORDER BY s.moment DESC LIMIT 1", []any{username}, func(row *HistoryRow[AccountFigures]) []any {
		return accountTargetsOf(&row.Average)
	}, func(*HistoryRow[AccountFigures]) {})
	if err != nil {
		return History[AccountFigures]{}, err
	}
	if len(latest) > 0 {
		history.Latest = latest[0].Average
	}
	return history, nil
}

// AccountNow is what an account ran at the last look.
type AccountNow struct {
	MemoryBytes int64
	Processes   int64
}

// AccountsNow reads the rows of the last look; an account without one ran nothing.
func (service *Service) AccountsNow(ctx context.Context) (map[string]AccountNow, error) {
	const query = "SELECT username, memory, processes FROM account_minutes WHERE moment = (SELECT max(moment) FROM server_minutes)"
	rows, err := service.database.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read the accounts at the last look: %w", err)
	}
	defer rows.Close()
	now := map[string]AccountNow{}
	for rows.Next() {
		var username string
		var figures AccountNow
		if err := rows.Scan(&username, &figures.MemoryBytes, &figures.Processes); err != nil {
			return nil, fmt.Errorf("read the accounts at the last look: %w", err)
		}
		now[username] = figures
	}
	return now, rows.Err()
}

// AccountDays is what an account used over some days together.
type AccountDays struct {
	ProcessorMilliseconds int64
	BytesWritten          int64
	MailSent              int64
}

// AccountDays adds up the day rows of each account from the first day to the last, both
// included; an account without a row used nothing.
func (service *Service) AccountDays(ctx context.Context, firstDay, lastDay time.Time) (map[string]AccountDays, error) {
	const query = `SELECT username, sum(processor_milliseconds), sum(bytes_written), sum(mail_sent) FROM account_days
		WHERE day >= ? AND day <= ? GROUP BY username`
	rows, err := service.database.QueryContext(ctx, query, dayKey(firstDay), dayKey(lastDay))
	if err != nil {
		return nil, fmt.Errorf("read the days of the accounts: %w", err)
	}
	defer rows.Close()
	days := map[string]AccountDays{}
	for rows.Next() {
		var username string
		var sums AccountDays
		if err := rows.Scan(&username, &sums.ProcessorMilliseconds, &sums.BytesWritten, &sums.MailSent); err != nil {
			return nil, fmt.Errorf("read the days of the accounts: %w", err)
		}
		days[username] = sums
	}
	return days, rows.Err()
}
