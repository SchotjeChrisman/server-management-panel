package usage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/steps"
)

// This file holds the count at 00:10: one Activity entry per day, "Count usage of 2026-12-10",
// for the day that just ended and for each day before it that was missed while the panel was
// off, at most MaxCatchUpDays back, oldest first. Only the newest day counts disk space and
// applies the limits; the older ones get their bandwidth rows and nothing else.

const (
	// countTime is how long after midnight the count of the day that ended starts.
	countTime = 10 * time.Minute
	// MaxCatchUpDays is how many days the count goes back, the newest included.
	MaxCatchUpDays = 7
)

// The phrases of the count's steps.
const (
	phraseReadLogs    = "Read the logs"
	phraseCountDisk   = "Count disk space"
	phraseApplyLimits = "Apply the limits"
)

// WhatCounts is what Activity calls the count of a day.
func WhatCounts(day time.Time) string {
	return "Count usage of " + dayKey(day)
}

// daysToCount returns the days a count at the moment now has to do, oldest first: those after
// lastCounted (zero: none was counted) up to the day the last 00:10 ended, at most
// MaxCatchUpDays of them. Each is the midnight that begins it.
func daysToCount(now, lastCounted time.Time) []time.Time {
	today := startOfDay(now)
	newest := today.AddDate(0, 0, -1)
	if now.Before(today.Add(countTime)) {
		newest = newest.AddDate(0, 0, -1)
	}
	oldest := newest.AddDate(0, 0, 1-MaxCatchUpDays)
	if !lastCounted.IsZero() && !lastCounted.Before(oldest) {
		oldest = startOfDay(lastCounted.In(now.Location())).AddDate(0, 0, 1)
	}
	var days []time.Time
	for day := oldest; !day.After(newest); day = day.AddDate(0, 0, 1) {
		days = append(days, day)
	}
	return days
}

// CountWhenDue counts the days that are due, each as its own Activity entry; the panel calls it
// when it starts and once a minute after. The days of one call are counted once since the panel
// started: when one fails, the next night or the next start counts it again. hasCounted says
// that a count ran, which is when the old rows of other packages go too.
func (service *Service) CountWhenDue(ctx context.Context, watch Watch) (hasCounted bool, err error) {
	service.countLock.Lock()
	defer service.countLock.Unlock()
	lastCounted, err := service.lastCountedDay(ctx)
	if err != nil {
		return false, err
	}
	days := daysToCount(service.now(), lastCounted)
	if len(days) == 0 {
		return false, nil
	}
	newest := days[len(days)-1]
	if newest.Equal(service.lastTried) {
		return false, nil
	}
	service.lastTried = newest
	var failures []error
	for _, day := range days {
		if err := service.countDay(ctx, day, day.Equal(newest), watch(WhatCounts(day))); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", WhatCounts(day), err))
		}
	}
	failures = append(failures, service.removeOldRows(ctx))
	return true, errors.Join(failures...)
}

// countDay is the count of one day: its logs and, for the newest day of a count, the disk space
// and the limits. The limits are applied also when some accounts' disk space was not counted
// whole: those have the least they take or their old figure. The day is marked counted only
// when every step went well.
func (service *Service) countDay(ctx context.Context, day time.Time, isNewest bool, watcher steps.Watcher) error {
	list := []steps.Step{{Phrase: phraseReadLogs, Run: func(ctx context.Context) ([]string, error) {
		return service.readLogs(ctx, day)
	}}}
	if isNewest {
		list = append(list,
			steps.Step{Phrase: phraseCountDisk, Run: service.countDisk, GoesOnWhenFailed: true},
			steps.Step{Phrase: phraseApplyLimits, Run: func(ctx context.Context) ([]string, error) {
				return service.applyLimits(ctx, day)
			}},
		)
	}
	markCounted := func(ctx context.Context) error {
		const statement = `INSERT INTO usage_days (day, logs_read, counted) VALUES (?, 1, 1)
			ON CONFLICT (day) DO UPDATE SET counted = 1`
		if _, err := service.database.ExecContext(ctx, statement, dayKey(day)); err != nil {
			return fmt.Errorf("mark %s counted: %w", dayKey(day), err)
		}
		return nil
	}
	return steps.Run(ctx, watcher, WhatCounts(day), list, markCounted)
}

// lastCountedDay returns the newest day whose count ended, or the zero time before the first.
func (service *Service) lastCountedDay(ctx context.Context) (time.Time, error) {
	var newest sql.NullString
	if err := service.database.QueryRowContext(ctx, "SELECT MAX(day) FROM usage_days WHERE counted = 1").Scan(&newest); err != nil {
		return time.Time{}, fmt.Errorf("read the last counted day: %w", err)
	}
	if !newest.Valid {
		return time.Time{}, nil
	}
	day, err := time.ParseInLocation(time.DateOnly, newest.String, service.now().Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("read the last counted day: %w", err)
	}
	return day, nil
}

// removeOldRows removes the bandwidth rows, and the marks of their days, older than they are kept.
func (service *Service) removeOldRows(ctx context.Context) error {
	oldestKept := dayKey(startOfDay(service.now()).AddDate(0, 0, -carerules.BandwidthDaysKeptDays))
	for _, statement := range []string{"DELETE FROM bandwidth_days WHERE day < ?", "DELETE FROM usage_days WHERE day < ?"} {
		if _, err := service.database.ExecContext(ctx, statement, oldestKept); err != nil {
			return fmt.Errorf("remove the old usage rows: %w", err)
		}
	}
	return nil
}
