package checks

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"serverpanel/internal/charts"
	"serverpanel/internal/monitorrules"
)

// Figures is a check with its uptime over the days shown, or since it was made, and the outages
// within them.
type Figures struct {
	Check   Check
	Uptime  charts.Uptime
	Outages []Outage
}

// Outage is a time a check counted as down, with why it went down.
type Outage struct {
	charts.Outage
	Failure Failure
}

// Run is one run of a check: its moment and its milliseconds, or that it failed.
type Run struct {
	Moment       time.Time
	Milliseconds int64
	HasPassed    bool
}

// runsShownFor is how far back the chart of a check's answer time reaches.
const runsShownFor = monitorrules.AccountMinutesKeptHours * time.Hour

// FiguresOf returns the figures of each check, in their order. The outages come newest first.
func (service *Service) FiguresOf(ctx context.Context, checks []Check) ([]Figures, error) {
	now := service.now()
	outages, err := service.outagesSince(ctx, charts.FirstDayShown(now))
	if err != nil {
		return nil, err
	}
	figures := make([]Figures, len(checks))
	for index, check := range checks {
		spans := make([]charts.Outage, len(outages[check.Number]))
		for position, outage := range outages[check.Number] {
			spans[position] = outage.Outage
		}
		figures[index] = Figures{Check: check, Uptime: charts.UptimeOf(spans, check.Made, now), Outages: outages[check.Number]}
	}
	return figures, nil
}

// outagesSince returns, by check, the outages that lasted at some point after the moment,
// newest first.
func (service *Service) outagesSince(ctx context.Context, moment time.Time) (map[int64][]Outage, error) {
	rows, err := service.database.QueryContext(ctx, `
		SELECT check_number, began, ended, reason, reason_first, reason_second FROM check_outages
		WHERE ended IS NULL OR ended > ? ORDER BY check_number, began DESC`, moment.Unix())
	if err != nil {
		return nil, fmt.Errorf("read the outages of the checks: %w", err)
	}
	defer rows.Close()
	outages := map[int64][]Outage{}
	for rows.Next() {
		var number, began int64
		var ended sql.NullInt64
		var outage Outage
		if err := rows.Scan(&number, &began, &ended, &outage.Failure.Reason, &outage.Failure.First, &outage.Failure.Second); err != nil {
			return nil, fmt.Errorf("read an outage of a check: %w", err)
		}
		outage.Began = time.Unix(began, 0)
		if ended.Valid {
			outage.Ended = time.Unix(ended.Int64, 0)
		}
		outages[number] = append(outages[number], outage)
	}
	return outages, rows.Err()
}

// Runs returns a check's runs of the last 24 hours, oldest first.
func (service *Service) Runs(ctx context.Context, check Check) ([]Run, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT moment, milliseconds FROM check_runs WHERE check_number = ? AND moment >= ? ORDER BY moment",
		check.Number, service.now().Add(-runsShownFor).Unix())
	if err != nil {
		return nil, fmt.Errorf("read the runs of check %s: %w", check.Name, err)
	}
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		var moment int64
		var milliseconds sql.NullInt64
		if err := rows.Scan(&moment, &milliseconds); err != nil {
			return nil, fmt.Errorf("read a run of check %s: %w", check.Name, err)
		}
		runs = append(runs, Run{Moment: time.Unix(moment, 0), Milliseconds: milliseconds.Int64, HasPassed: milliseconds.Valid})
	}
	return runs, rows.Err()
}

// Usually is the median of the milliseconds of the runs that passed; isThere is false when none
// did. Of an even number the two in the middle are averaged, rounded down.
func Usually(runs []Run) (milliseconds int64, isThere bool) {
	var passed []int64
	for _, run := range runs {
		if run.HasPassed {
			passed = append(passed, run.Milliseconds)
		}
	}
	if len(passed) == 0 {
		return 0, false
	}
	slices.Sort(passed)
	middle := len(passed) / 2
	if len(passed)%2 == 1 {
		return passed[middle], true
	}
	return (passed[middle-1] + passed[middle]) / 2, true
}

// SiteOf returns the site of this server that answers on the host, if one does.
func (service *Service) SiteOf(ctx context.Context, host string) (site Site, isSite bool, err error) {
	sites, err := service.reach.Sites(ctx)
	if err != nil {
		return Site{}, false, err
	}
	site, isSite = sites[host]
	return site, isSite, nil
}
