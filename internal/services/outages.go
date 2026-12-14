package services

import (
	"context"
	"fmt"
	"time"

	"serverpanel/internal/charts"
	"serverpanel/internal/monitorrules"
)

// UptimeSchema holds the tables of Service uptime (052), for milestone 11's step: the outages of
// the watched units, open while ended is NULL, and the starts by the panel.
const UptimeSchema = `
CREATE TABLE service_outages (
	unit  TEXT NOT NULL,
	began INTEGER NOT NULL,
	ended INTEGER,
	PRIMARY KEY (unit, began)
) STRICT, WITHOUT ROWID;

CREATE TABLE service_starts (
	unit   TEXT NOT NULL,
	moment INTEGER NOT NULL
) STRICT;

CREATE INDEX service_starts_by_unit ON service_starts (unit, moment);
`

// How long the rows are kept: ended outages as long as the day rows of monitoring, the starts as
// long as 052 counts them.
const (
	outagesKeptFor = monitorrules.DayRowsKeptDays * 24 * time.Hour
	startsKeptFor  = charts.DaysShown * 24 * time.Hour
)

// beginOutage opens an outage of the unit at the moment, unless one is open.
func (service *Service) beginOutage(ctx context.Context, unit string, moment time.Time) error {
	_, err := service.database.ExecContext(ctx, `
		INSERT INTO service_outages (unit, began)
		SELECT ?1, ?2 WHERE NOT EXISTS (SELECT 1 FROM service_outages WHERE unit = ?1 AND ended IS NULL)`,
		unit, moment.Unix())
	if err != nil {
		return fmt.Errorf("begin the outage of %s: %w", unit, err)
	}
	return nil
}

// endOutagesBut ends at the moment every open outage of a unit that keepsOutage does not name.
func (service *Service) endOutagesBut(ctx context.Context, keepsOutage map[string]bool, moment time.Time) error {
	open, err := service.unitsWithOpenOutage(ctx)
	if err != nil {
		return err
	}
	for _, unit := range open {
		if keepsOutage[unit] {
			continue
		}
		if _, err := service.database.ExecContext(ctx, "UPDATE service_outages SET ended = ? WHERE unit = ? AND ended IS NULL", moment.Unix(), unit); err != nil {
			return fmt.Errorf("end the outage of %s: %w", unit, err)
		}
	}
	return nil
}

func (service *Service) unitsWithOpenOutage(ctx context.Context) ([]string, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT unit FROM service_outages WHERE ended IS NULL")
	if err != nil {
		return nil, fmt.Errorf("read the open outages: %w", err)
	}
	defer rows.Close()
	var units []string
	for rows.Next() {
		var unit string
		if err := rows.Scan(&unit); err != nil {
			return nil, fmt.Errorf("read the open outages: %w", err)
		}
		units = append(units, unit)
	}
	return units, rows.Err()
}

// RemoveOld removes the outages that ended longer ago than they are kept, and the starts by the
// panel older than 052 counts.
func (service *Service) RemoveOld(ctx context.Context) error {
	now := service.now()
	if _, err := service.database.ExecContext(ctx, "DELETE FROM service_outages WHERE ended < ?", now.Add(-outagesKeptFor).Unix()); err != nil {
		return fmt.Errorf("remove the old outages of the services: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM service_starts WHERE moment < ?", now.Add(-startsKeptFor).Unix()); err != nil {
		return fmt.Errorf("remove the old starts of the services: %w", err)
	}
	return nil
}
