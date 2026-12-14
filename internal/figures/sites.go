package figures

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/processes"
)

// This file holds what the look writes of the sites: the requests, errors, bytes and answer times
// of each domain's day from its access logs, with the positions in the logs in the same
// transaction, and the minutes at which a domain's PHP pool had all its workers; and what the
// pages read back.

// siteSchema holds the day rows of the sites and the positions in the logs. A day is the server's
// date of a line's own moment; a subdomain's lines count for its domain. log names a log by its
// path; the offset is after the last whole line read of the file with that inode.
const siteSchema = `
CREATE TABLE site_days (
	domain              TEXT    NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	day                 TEXT    NOT NULL,
	requests            INTEGER NOT NULL DEFAULT 0,
	errors              INTEGER NOT NULL DEFAULT 0,
	bytes               INTEGER NOT NULL DEFAULT 0,
	answer_microseconds INTEGER NOT NULL DEFAULT 0,
	requests_with_time  INTEGER NOT NULL DEFAULT 0,
	minutes_at_limit    INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (domain, day)
) STRICT, WITHOUT ROWID;

CREATE TABLE log_positions (
	log      TEXT    PRIMARY KEY,
	inode    INTEGER NOT NULL,
	position INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
`

// The statuses a request counts as answered with an error by.
const (
	firstErrorStatus = 500
	lastErrorStatus  = 599
)

// visitSums are what requests added up to.
type visitSums struct {
	requests, errors, bytes, microseconds, withTime int64
}

func (sums *visitSums) add(visit logparse.WebVisit) {
	sums.requests++
	sums.bytes += visit.Bytes
	if visit.Status >= firstErrorStatus && visit.Status <= lastErrorStatus {
		sums.errors++
	}
	if visit.Microseconds > 0 {
		sums.microseconds += visit.Microseconds
		sums.withTime++
	}
}

func (sums *visitSums) join(other visitSums) {
	sums.requests += other.requests
	sums.errors += other.errors
	sums.bytes += other.bytes
	sums.microseconds += other.microseconds
	sums.withTime += other.withTime
}

// siteDay is a domain on one day.
type siteDay struct {
	domain string
	day    string
}

// visitsRead is what one look read of the sites' logs: the sums of each domain's day, the sums of
// all lines, and the new position of each log that was read.
type visitsRead struct {
	days      map[siteDay]visitSums
	all       visitSums
	positions map[string]logPosition
}

// readVisits reads what every site's log gained since the look before. A log that cannot be read
// keeps its position and counts nothing, so it is read at the next look; the others are read all
// the same, and what went wrong comes back joined. Without the list of logs nothing is read.
func (service *Service) readVisits(ctx context.Context) (read visitsRead, isRead bool, err error) {
	logs, err := service.reach.VisitLogs(ctx)
	if err != nil {
		return visitsRead{}, false, fmt.Errorf("list the logs of the sites: %w", err)
	}
	stored, err := readLogPositions(ctx, service.database)
	if err != nil {
		return visitsRead{}, false, err
	}
	read = visitsRead{days: map[siteDay]visitSums{}, positions: map[string]logPosition{}}
	var problems []error
	for _, visitLog := range logs {
		ofLog := map[siteDay]visitSums{}
		position, isStored := stored[visitLog.Path]
		next, isThere, err := readVisitLog(visitLog.Path, position, isStored, func(line string) {
			visit, isVisit := logparse.ParseWebVisit(line)
			if !isVisit {
				return
			}
			key := siteDay{domain: visitLog.Domain, day: dayKey(visit.Moment.In(time.Local))}
			sums := ofLog[key]
			sums.add(visit)
			ofLog[key] = sums
		})
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if !isThere {
			continue
		}
		read.positions[visitLog.Path] = next
		for key, sums := range ofLog {
			day := read.days[key]
			day.join(sums)
			read.days[key] = day
			read.all.join(sums)
		}
	}
	return read, true, errors.Join(problems...)
}

// visitFigures are the server's figures of the requests a look read.
func visitFigures(read visitsRead, figures *Figures) {
	figures[Requests] = measured(read.all.requests)
	figures[Errors] = measured(read.all.errors)
	figures[AnswerMicroseconds] = measured(read.all.microseconds)
	figures[RequestsWithTime] = measured(read.all.withTime)
}

// writeVisits adds what a look read to the day rows of the domains and stores the positions in
// the logs. A domain deleted since the list of logs gets no row.
func writeVisits(ctx context.Context, database executor, read visitsRead) error {
	const dayStatement = `INSERT INTO site_days (domain, day, requests, errors, bytes, answer_microseconds, requests_with_time)
		SELECT name, ?, ?, ?, ?, ?, ? FROM domains WHERE name = ?
		ON CONFLICT (domain, day) DO UPDATE SET
			requests = requests + excluded.requests,
			errors = errors + excluded.errors,
			bytes = bytes + excluded.bytes,
			answer_microseconds = answer_microseconds + excluded.answer_microseconds,
			requests_with_time = requests_with_time + excluded.requests_with_time`
	for key, sums := range read.days {
		if _, err := database.ExecContext(ctx, dayStatement, key.day, sums.requests, sums.errors, sums.bytes, sums.microseconds, sums.withTime, key.domain); err != nil {
			return fmt.Errorf("add to the day of %s: %w", key.domain, err)
		}
	}
	const positionStatement = `INSERT INTO log_positions (log, inode, position) VALUES (?, ?, ?)
		ON CONFLICT (log) DO UPDATE SET inode = excluded.inode, position = excluded.position`
	for path, position := range read.positions {
		if _, err := database.ExecContext(ctx, positionStatement, path, int64(position.inode), position.offset); err != nil {
			return fmt.Errorf("store the position in %s: %w", path, err)
		}
	}
	return nil
}

// writePoolsAtLimit adds the look's minute to the day of each domain whose pool had all its
// workers, and notes it as an event. A pool counts only for a domain of the account whose workers
// name it.
func writePoolsAtLimit(ctx context.Context, database executor, moment time.Time, pools map[processes.Pool]int) error {
	const statement = `INSERT INTO site_days (domain, day, minutes_at_limit)
		SELECT name, ?, 1 FROM domains WHERE name = ? AND username = ?
		ON CONFLICT (domain, day) DO UPDATE SET minutes_at_limit = minutes_at_limit + 1`
	day := dayKey(moment)
	for pool, workers := range pools {
		if workers < monitorrules.PHPWorkersPerPool {
			continue
		}
		result, err := database.ExecContext(ctx, statement, day, pool.Domain, pool.Username)
		if err != nil {
			return fmt.Errorf("add the minute at the limit of %s: %w", pool.Domain, err)
		}
		if isDomainsPool, err := result.RowsAffected(); err != nil || isDomainsPool == 0 {
			continue
		}
		if err := noteEvent(ctx, database, poolAtLimitEvent, pool.Domain, pool.Username, int64(workers), moment); err != nil {
			return err
		}
	}
	return nil
}

// writeSiteErrors notes an event for each domain whose requests read at the look were answered
// with an error siteErrorsForEvent times or more.
func writeSiteErrors(ctx context.Context, database executor, moment time.Time, read visitsRead) error {
	errorsOf := map[string]int64{}
	for key, sums := range read.days {
		errorsOf[key.domain] += sums.errors
	}
	for domain, count := range errorsOf {
		if count < siteErrorsForEvent {
			continue
		}
		if err := noteEvent(ctx, database, siteErrorsEvent, domain, "", count, moment); err != nil {
			return err
		}
	}
	return nil
}

// SiteDay is a domain's day: its requests, those answered with an error, the bytes sent, the
// microseconds of the requests that had a time, and the minutes at which its PHP pool had all its
// workers.
type SiteDay struct {
	Domain             string
	Username           string
	Requests           int64
	Errors             int64
	Bytes              int64
	AnswerMicroseconds int64
	RequestsWithTime   int64
	MinutesAtLimit     int64
}

// SitesOfDay reads the rows of the domains on the day, the most requests first.
func (service *Service) SitesOfDay(ctx context.Context, day time.Time) ([]SiteDay, error) {
	const query = `SELECT s.domain, d.username, s.requests, s.errors, s.bytes, s.answer_microseconds, s.requests_with_time, s.minutes_at_limit
		FROM site_days s JOIN domains d ON d.name = s.domain WHERE s.day = ? ORDER BY s.requests DESC, s.domain`
	rows, err := service.database.QueryContext(ctx, query, dayKey(day))
	if err != nil {
		return nil, fmt.Errorf("read the days of the sites: %w", err)
	}
	defer rows.Close()
	var days []SiteDay
	for rows.Next() {
		var site SiteDay
		if err := rows.Scan(&site.Domain, &site.Username, &site.Requests, &site.Errors, &site.Bytes, &site.AnswerMicroseconds, &site.RequestsWithTime, &site.MinutesAtLimit); err != nil {
			return nil, fmt.Errorf("read the days of the sites: %w", err)
		}
		days = append(days, site)
	}
	return days, rows.Err()
}

// SlowQueriesInLastHour adds up the database server's slow queries of the looks of the hour
// before now; it is empty when no look of that hour counted them.
func (service *Service) SlowQueriesInLastHour(ctx context.Context) (sql.NullInt64, error) {
	var sum sql.NullInt64
	query := "SELECT sum(" + columnOf[SlowQueries] + ") FROM server_minutes WHERE moment > ?"
	if err := service.database.QueryRowContext(ctx, query, service.now().Unix()-secondsPerHour).Scan(&sum); err != nil {
		return sql.NullInt64{}, fmt.Errorf("read the slow queries of the last hour: %w", err)
	}
	return sum, nil
}
