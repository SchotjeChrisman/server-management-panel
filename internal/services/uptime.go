package services

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"serverpanel/internal/charts"
)

// Outage is a time a watched unit was down.
type Outage = charts.Outage

// UnitUptime is what Service uptime (052) shows of one unit beside its state.
type UnitUptime struct {
	Unit Unit
	// IsStoppedByHand says an admin stopped the unit on System / services info, so the panel
	// leaves it alone.
	IsStoppedByHand bool
	// Uptime is counted over the days shown, or from when monitoring began within them.
	charts.Uptime
	// Starts is how often the panel started the unit within the days shown.
	Starts int
	// LastOutage is the newest outage of the kept ones; the zero Outage: none.
	LastOutage Outage
}

// Uptimes returns the uptime of every unit Units lists, in its order. monitoringSince is when
// monitoring began; time before it is not counted, as the panel saw none of it.
func (service *Service) Uptimes(ctx context.Context, monitoringSince time.Time) ([]UnitUptime, error) {
	units, err := service.Units(ctx)
	if err != nil {
		return nil, err
	}
	stopped, err := service.stoppedUnits(ctx)
	if err != nil {
		return nil, err
	}
	now := service.now()
	firstDay := charts.FirstDayShown(now)
	outages, err := service.outagesSince(ctx, firstDay)
	if err != nil {
		return nil, err
	}
	starts, err := service.startsSince(ctx, firstDay)
	if err != nil {
		return nil, err
	}
	lastOutages, err := service.lastOutages(ctx)
	if err != nil {
		return nil, err
	}
	uptimes := make([]UnitUptime, len(units))
	for index, unit := range units {
		uptimes[index] = UnitUptime{
			Unit: unit, IsStoppedByHand: stopped[unit.Unit],
			Uptime:     charts.UptimeOf(outages[unit.Unit], monitoringSince, now),
			Starts:     starts[unit.Unit],
			LastOutage: lastOutages[unit.Unit],
		}
	}
	return uptimes, nil
}

// outagesSince returns, by unit, the outages that lasted at some point after the moment.
func (service *Service) outagesSince(ctx context.Context, moment time.Time) (map[string][]Outage, error) {
	rows, err := service.database.QueryContext(ctx,
		"SELECT unit, began, ended FROM service_outages WHERE ended IS NULL OR ended > ? ORDER BY unit, began", moment.Unix())
	if err != nil {
		return nil, fmt.Errorf("read the outages of the services: %w", err)
	}
	defer rows.Close()
	outages := map[string][]Outage{}
	for rows.Next() {
		unit, outage, err := scanOutage(rows)
		if err != nil {
			return nil, err
		}
		outages[unit] = append(outages[unit], outage)
	}
	return outages, rows.Err()
}

// lastOutages returns the newest outage of each unit that has one.
func (service *Service) lastOutages(ctx context.Context) (map[string]Outage, error) {
	rows, err := service.database.QueryContext(ctx, `
		SELECT unit, began, ended FROM service_outages AS outage
		WHERE began = (SELECT MAX(began) FROM service_outages WHERE unit = outage.unit)`)
	if err != nil {
		return nil, fmt.Errorf("read the last outages of the services: %w", err)
	}
	defer rows.Close()
	last := map[string]Outage{}
	for rows.Next() {
		unit, outage, err := scanOutage(rows)
		if err != nil {
			return nil, err
		}
		last[unit] = outage
	}
	return last, rows.Err()
}

func scanOutage(rows *sql.Rows) (string, Outage, error) {
	var unit string
	var began int64
	var ended sql.NullInt64
	if err := rows.Scan(&unit, &began, &ended); err != nil {
		return "", Outage{}, fmt.Errorf("read an outage of the services: %w", err)
	}
	outage := Outage{Began: time.Unix(began, 0)}
	if ended.Valid {
		outage.Ended = time.Unix(ended.Int64, 0)
	}
	return unit, outage, nil
}

// startsSince counts, by unit, the starts by the panel from the moment on.
func (service *Service) startsSince(ctx context.Context, moment time.Time) (map[string]int, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT unit, COUNT(*) FROM service_starts WHERE moment >= ? GROUP BY unit", moment.Unix())
	if err != nil {
		return nil, fmt.Errorf("read the starts of the services: %w", err)
	}
	defer rows.Close()
	starts := map[string]int{}
	for rows.Next() {
		var unit string
		var count int
		if err := rows.Scan(&unit, &count); err != nil {
			return nil, fmt.Errorf("read the starts of the services: %w", err)
		}
		starts[unit] = count
	}
	return starts, rows.Err()
}
