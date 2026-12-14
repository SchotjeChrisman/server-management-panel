package figures

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"serverpanel/internal/charts"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/processes"
)

// addAccounts stores panel accounts by their names alone.
func (fixture *fixture) addAccounts(usernames ...string) {
	fixture.t.Helper()
	for _, username := range usernames {
		const statement = "INSERT INTO accounts VALUES (?, 'user', ?, '', '', '{}', '', '', 0, 0, 0)"
		if _, err := fixture.database.Exec(statement, username, username); err != nil {
			fixture.t.Fatal(err)
		}
	}
}

// rowsOf reads a table's rows as text, one line per row in the order of the query.
func (fixture *fixture) rowsOf(query string) []string {
	fixture.t.Helper()
	rows, err := fixture.database.Query(query)
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	columns, _ := rows.Columns()
	var lines []string
	for rows.Next() {
		values := make([]sql.NullString, len(columns))
		targets := make([]any, len(columns))
		for position := range values {
			targets[position] = &values[position]
		}
		if err := rows.Scan(targets...); err != nil {
			fixture.t.Fatal(err)
		}
		line := ""
		for position, value := range values {
			if position > 0 {
				line += " "
			}
			if value.Valid {
				line += value.String
			} else {
				line += "-"
			}
		}
		lines = append(lines, line)
	}
	return lines
}

func at(moment time.Time) string { return fmt.Sprint(moment.Unix()) }

// Rule: per account and look a row of the processor time, the memory, the number, the written
// bytes and the PHP workers; the same sums added to the day's row (the memory as the highest);
// a day of its own after midnight; no row for a name that is no account; the processes the look
// counted in the server's row.
func TestTheLookWritesTheAccountsRowsAndTheirDay(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bob")
	first, second := tenOClock, tenOClock.Add(time.Minute)
	fixture.processes = processes.Look{Counted: 310, Accounts: []processes.AccountUse{
		{Username: "alice", ProcessorMilliseconds: 6000, MemoryBytes: 300, Processes: 3, WrittenBytes: 40, PHPWorkers: 2},
		{Username: "gone", ProcessorMilliseconds: 1, MemoryBytes: 1, Processes: 1},
	}}
	fixture.mustLookAt(first)
	fixture.processes.Accounts = []processes.AccountUse{
		{Username: "alice", ProcessorMilliseconds: 4000, MemoryBytes: 200, Processes: 2, WrittenBytes: 60, PHPWorkers: 1},
		{Username: "bob", ProcessorMilliseconds: 10, MemoryBytes: 5, Processes: 1},
	}
	fixture.mustLookAt(second)
	afterMidnight := time.Date(2026, 12, 12, 0, 0, 0, 0, zone)
	fixture.processes.Accounts = []processes.AccountUse{{Username: "alice", ProcessorMilliseconds: 500, MemoryBytes: 100, Processes: 1}}
	fixture.mustLookAt(afterMidnight)

	want(t, "the minute rows", fixture.rowsOf("SELECT username, moment, processor_milliseconds, memory, processes, bytes_written, php_workers FROM account_minutes ORDER BY moment, username"), []string{
		"alice " + at(first) + " 6000 300 3 40 2",
		"alice " + at(second) + " 4000 200 2 60 1",
		"bob " + at(second) + " 10 5 1 0 0",
		"alice " + at(afterMidnight) + " 500 100 1 0 0",
	})
	want(t, "the day rows", fixture.rowsOf("SELECT username, day, processor_milliseconds, highest_memory, bytes_written, mail_sent FROM account_days ORDER BY day, username"), []string{
		"alice 2026-12-11 10000 300 100 0",
		"bob 2026-12-11 10 5 0 0",
		"alice 2026-12-12 500 100 0 0",
	})
	want(t, "the processes of the server's row", fixture.minute(second)[Processes], int64(310))
}

// Rule: a look that could not read the processes still writes the server's row, with the
// processes empty, and nothing of the accounts; a busy process stays as it was.
func TestALookWithoutTheProcessesWritesNoAccountRow(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	fixture.processes.Busy = []processes.BusyProcess{{ID: 4711, User: "alice", Username: "alice", Began: tenOClock}}
	fixture.mustLookAt(tenOClock)
	fixture.processes = processes.Look{Accounts: []processes.AccountUse{{Username: "alice", Processes: 1}}}
	fixture.processesErr = errors.New("the root service is busy")
	next := tenOClock.Add(time.Minute)
	if err := fixture.lookAt(next); err == nil {
		t.Error("the look said nothing of the processes it could not read")
	}
	if _, isThere := fixture.minute(next)[Processes]; isThere {
		t.Error("the processes were written without a read")
	}
	want(t, "the minute rows of the accounts", fixture.rowsOf("SELECT username FROM account_minutes"), []string(nil))
	want(t, "the busy process", fixture.rowsOf("SELECT value, ended FROM events"), []string{"4711 -"})
}

// Rule: a busy process is written to events once, with the look it began at, and its row is
// closed at the look that finds it gone or calmer; a process of the system names its user and no
// account.
func TestBusyProcessesAreEventsWithABeginningAndAnEnd(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("shopco")
	began := tenOClock.Add(-9 * time.Minute)
	shopco := processes.BusyProcess{ID: 48213, User: "shopco", Username: "shopco", Began: began}
	mysql := processes.BusyProcess{ID: 1204, User: "mysql", Began: tenOClock}
	fixture.processes.Busy = []processes.BusyProcess{shopco}
	fixture.mustLookAt(tenOClock)
	fixture.processes.Busy = []processes.BusyProcess{shopco, mysql}
	fixture.mustLookAt(tenOClock.Add(time.Minute))
	calmer := tenOClock.Add(2 * time.Minute)
	fixture.processes.Busy = []processes.BusyProcess{mysql}
	fixture.mustLookAt(calmer)
	want(t, "the events", fixture.rowsOf("SELECT kind, subject, username, value, began, ended FROM events ORDER BY number"), []string{
		"busy_process shopco shopco 48213 " + at(began) + " " + at(calmer),
		"busy_process mysql - 1204 " + at(tenOClock) + " -",
	})
}

// putLook stores a look of the server with its count of processes, empty when negative, and the
// rows of the accounts at it.
func (fixture *fixture) putLook(moment time.Time, counted int64, rows ...string) {
	fixture.t.Helper()
	count := sql.NullInt64{Int64: counted, Valid: counted >= 0}
	if _, err := fixture.database.Exec("INSERT INTO server_minutes (moment, processes) VALUES (?, ?)", moment.Unix(), count); err != nil {
		fixture.t.Fatal(err)
	}
	for _, row := range rows {
		var username string
		var milliseconds, memory, workers int64
		if _, err := fmt.Sscan(row, &username, &milliseconds, &memory, &workers); err != nil {
			fixture.t.Fatal(err)
		}
		const statement = `INSERT INTO account_minutes (username, moment, processor_milliseconds, memory, processes, bytes_written, php_workers)
			VALUES (?, ?, ?, ?, 1, 0, ?)`
		if _, err := fixture.database.Exec(statement, username, moment.Unix(), milliseconds, memory, workers); err != nil {
			fixture.t.Fatal(err)
		}
	}
}

// Rule: an account's charts are of the last 24 hours, one point of 5 minutes for every look of
// the server: a look at which the account ran nothing counts 0, a look without a count of the
// processes is a gap; the processor time is drawn as minutes an hour.
func TestTheHistoryOfAnAccount(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bob")
	fixture.clock.set(tenOClock.Add(30 * time.Second))
	point := tenOClock.Add(-5 * time.Minute)
	fixture.putLook(point, 10, "alice 6000 300 2", "bob 60000 1 5")
	fixture.putLook(point.Add(time.Minute), 10)
	fixture.putLook(point.Add(2*time.Minute), -1)
	fixture.putLook(tenOClock, 10, "alice 3000 100 1")
	history, err := fixture.service.AccountHistory(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	points := history.Points(AccountFigures.ProcessorMinutesPerHour)
	want(t, "the number of points", len(points), 288)
	want(t, "the last two points", []charts.Value{points[286].Value, points[287].Value},
		[]charts.Value{{Number: 3, IsMeasured: true}, {Number: 3, IsMeasured: true}})
	peak, _ := history.Peak(AccountFigures.MemoryBytes)
	want(t, "the peak of the memory", peak, Peak{Moment: time.Unix(point.Unix(), 0), Value: 300})
	want(t, "the workers now", history.Now(AccountFigures.PHPWorkers), charts.Value{Number: 1, IsMeasured: true})
	want(t, "the processor time now", history.Now(AccountFigures.ProcessorMinutesPerHour), charts.Value{Number: 3, IsMeasured: true})
}

// Rule: 044 takes the memory and the processes of the last look's rows, and adds up the day rows
// from the first day to the last, both included.
func TestTheAccountsNowAndOverDays(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bob")
	fixture.putLook(tenOClock.Add(-time.Minute), 3, "bob 1 999 0")
	fixture.putLook(tenOClock, 3, "alice 1 300 0")
	now, err := fixture.service.AccountsNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the accounts now", now, map[string]AccountNow{"alice": {MemoryBytes: 300, Processes: 1}})
	for _, day := range []string{"2026-12-09", "2026-12-10", "2026-12-11"} {
		const statement = "INSERT INTO account_days (username, day, processor_milliseconds, bytes_written, mail_sent) VALUES ('alice', ?, 1000, 10, 1)"
		if _, err := fixture.database.Exec(statement, day); err != nil {
			t.Fatal(err)
		}
	}
	days, err := fixture.service.AccountDays(ctx, tenOClock.AddDate(0, 0, -1), tenOClock)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the two days", days, map[string]AccountDays{"alice": {ProcessorMilliseconds: 2000, BytesWritten: 20, MailSent: 2}})
}

// Rule: the count at 00:10 removes the accounts' minute rows older than 24 hours, their day rows
// older than 400 days and the events that ended more than 30 days ago; an open event stays.
func TestOldRowsOfTheAccountsAreRemoved(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	now := time.Date(2026, 12, 11, 0, 10, 0, 0, zone)
	fixture.clock.set(now)
	minutesKept := now.Add(-monitorrules.AccountMinutesKeptHours * time.Hour)
	for _, moment := range []time.Time{minutesKept.Add(-time.Second), minutesKept} {
		if _, err := fixture.database.Exec("INSERT INTO account_minutes VALUES ('alice', ?, 0, 0, 1, 0, 0)", moment.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	daysKept := now.AddDate(0, 0, -monitorrules.DayRowsKeptDays)
	for _, day := range []time.Time{daysKept.AddDate(0, 0, -1), daysKept} {
		if _, err := fixture.database.Exec("INSERT INTO account_days (username, day) VALUES ('alice', ?)", dayKey(day)); err != nil {
			t.Fatal(err)
		}
	}
	eventsKept := now.AddDate(0, 0, -monitorrules.EventsKeptDays)
	for value, ended := range []sql.NullInt64{{Int64: eventsKept.Unix() - 1, Valid: true}, {Int64: eventsKept.Unix(), Valid: true}, {}} {
		const statement = "INSERT INTO events (kind, subject, value, began, ended) VALUES ('busy_process', 'alice', ?, 0, ?)"
		if _, err := fixture.database.Exec(statement, value, ended); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, "the minute rows", fixture.rowsOf("SELECT moment FROM account_minutes"), []string{at(minutesKept)})
	want(t, "the day rows", fixture.rowsOf("SELECT day FROM account_days"), []string{dayKey(daysKept)})
	want(t, "the events", fixture.rowsOf("SELECT value FROM events ORDER BY value"), []string{"1", "2"})
}
