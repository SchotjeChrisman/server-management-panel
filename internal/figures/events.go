package figures

import (
	"context"
	"fmt"
	"time"
)

// This file holds the events the look notes beside its figures, which "Seen around the same time"
// of an alert lists: a busy process (accounts.go), a PHP pool at its limit, and a site whose
// requests were answered with errors.

const (
	poolAtLimitEvent = "pool_at_limit"
	siteErrorsEvent  = "site_errors"
	// siteErrorsForEvent is how many requests of one site answered with an error in one look make
	// an event.
	siteErrorsForEvent = 10
	// eventGapSeconds is the longest gap within which notes of the same thing are one event.
	eventGapSeconds = 120
)

// noteEvent notes that a thing happened at the look: the event of the same kind and subject that
// ended within eventGapSeconds goes on to this look, with value added, and otherwise a new one
// begins and ends here. username is empty for an event of no account.
func noteEvent(ctx context.Context, database executor, kind, subject, username string, value int64, moment time.Time) error {
	const extend = `UPDATE events SET ended = ?, value = CASE WHEN kind = ? THEN value + ? ELSE value END
		WHERE number = (SELECT number FROM events WHERE kind = ? AND subject = ? AND ended >= ? ORDER BY ended DESC LIMIT 1)`
	result, err := database.ExecContext(ctx, extend, moment.Unix(), siteErrorsEvent, value, kind, subject, moment.Unix()-eventGapSeconds)
	if err != nil {
		return fmt.Errorf("note the event %s of %s: %w", kind, subject, err)
	}
	if extended, err := result.RowsAffected(); err != nil || extended > 0 {
		return err
	}
	const insert = `INSERT INTO events (kind, subject, username, value, began, ended)
		VALUES (?, ?, (SELECT username FROM accounts WHERE username = ?), ?, ?, ?)`
	if _, err := database.ExecContext(ctx, insert, kind, subject, username, value, moment.Unix(), moment.Unix()); err != nil {
		return fmt.Errorf("note the event %s of %s: %w", kind, subject, err)
	}
	return nil
}

// EventKind is what an event is about.
type EventKind string

const (
	EventBusyProcess EventKind = busyProcessEvent
	EventPoolAtLimit EventKind = poolAtLimitEvent
	EventSiteErrors  EventKind = siteErrorsEvent
)

// Event is one thing the look noted: a busy process with its user as Subject and its pid as
// Value, a pool with its domain as Subject and its workers as Value, or a site with its domain as
// Subject and the requests answered with an error as Value. Ended is zero while a busy process
// still is.
type Event struct {
	Kind     EventKind
	Subject  string
	Username string
	Value    int64
	Began    time.Time
	Ended    time.Time
}

// EventsBetween reads the events that were going on at some moment from one moment to the other,
// the earliest first.
func (service *Service) EventsBetween(ctx context.Context, from, to time.Time) ([]Event, error) {
	const query = `SELECT kind, subject, COALESCE(username, ''), value, began, COALESCE(ended, 0) FROM events
		WHERE began <= ? AND (ended IS NULL OR ended >= ?) ORDER BY began, number`
	rows, err := service.database.QueryContext(ctx, query, to.Unix(), from.Unix())
	if err != nil {
		return nil, fmt.Errorf("read the events: %w", err)
	}
	defer rows.Close()
	var events []Event
	for rows.Next() {
		var event Event
		var began, ended int64
		if err := rows.Scan(&event.Kind, &event.Subject, &event.Username, &event.Value, &began, &ended); err != nil {
			return nil, fmt.Errorf("read the events: %w", err)
		}
		event.Began = time.Unix(began, 0)
		if ended != 0 {
			event.Ended = time.Unix(ended, 0)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

// MinutesSince reads the minute rows from the moment on, the oldest first.
func (service *Service) MinutesSince(ctx context.Context, from time.Time) ([]HistoryRow[Figures], error) {
	return service.minuteRows(ctx, from, service.now().Add(lookInterval))
}
