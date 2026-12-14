package figures

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"serverpanel/internal/charts"
	"serverpanel/internal/monitorrules"
)

// History is what a page draws of a period: the rows from From up to To, oldest first, and the
// figures of the last look, which a card shows as now at every period. Row is the figures of one
// row: the server's Figures, or an account's AccountFigures.
type History[Row any] struct {
	Period monitorrules.Period
	From   time.Time
	To     time.Time
	Rows   []HistoryRow[Row]
	Latest Row
}

// HistoryRow is a minute row, whose average and highest are its figures, or an hour row.
type HistoryRow[Row any] struct {
	Moment  time.Time
	Average Row
	Highest Row
}

// History reads the period that ends with the point now is in: the minute rows for a period that
// reads them, the hour rows otherwise, which end with the last full hour.
func (service *Service) History(ctx context.Context, period monitorrules.Period) (History[Figures], error) {
	history := History[Figures]{Period: period}
	history.From, history.To = service.periodBounds(period)
	var err error
	if period.ReadsHourRows {
		history.Rows, err = service.hourRows(ctx, history.From, history.To)
	} else {
		history.Rows, err = service.minuteRows(ctx, history.From, history.To)
	}
	if err != nil {
		return History[Figures]{}, err
	}
	history.Latest, err = service.latest(ctx)
	return history, err
}

// periodBounds are the start and the end of the period that ends with the point now is in, so
// that every point starts at a whole multiple of its length.
func (service *Service) periodBounds(period monitorrules.Period) (from, to time.Time) {
	length := time.Duration(period.PointSeconds) * time.Second
	to = service.now().Truncate(length).Add(length)
	return to.Add(-time.Duration(period.Seconds) * time.Second), to
}

func (service *Service) minuteRows(ctx context.Context, from, to time.Time) ([]HistoryRow[Figures], error) {
	query := "SELECT moment, " + strings.Join(columnsOf(minuteColumn), ", ") + " FROM server_minutes WHERE moment >= ? AND moment < ? ORDER BY moment"
	return readRows(ctx, service.database, query, []any{from.Unix(), to.Unix()}, func(row *HistoryRow[Figures]) []any {
		return targetsOf(&row.Average)
	}, func(row *HistoryRow[Figures]) { row.Highest = row.Average })
}

func (service *Service) hourRows(ctx context.Context, from, to time.Time) ([]HistoryRow[Figures], error) {
	columns := append(columnsOf(averageColumn), columnsOf(highestColumn)...)
	query := "SELECT moment, " + strings.Join(columns, ", ") + " FROM server_hours WHERE moment >= ? AND moment < ? ORDER BY moment"
	return readRows(ctx, service.database, query, []any{from.Unix(), to.Unix()}, func(row *HistoryRow[Figures]) []any {
		return append(targetsOf(&row.Average), targetsOf(&row.Highest)...)
	}, func(*HistoryRow[Figures]) {})
}

// readRows reads the rows of a query whose first column is the moment; targetsOfRow names where
// each column after the moment goes, and complete finishes a row after it was read.
func readRows[Row any](ctx context.Context, database *sql.DB, query string, values []any, targetsOfRow func(*HistoryRow[Row]) []any, complete func(*HistoryRow[Row])) ([]HistoryRow[Row], error) {
	rows, err := database.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, fmt.Errorf("read the figures: %w", err)
	}
	defer rows.Close()
	var history []HistoryRow[Row]
	for rows.Next() {
		var row HistoryRow[Row]
		var moment int64
		if err := rows.Scan(append([]any{&moment}, targetsOfRow(&row)...)...); err != nil {
			return nil, fmt.Errorf("read the figures: %w", err)
		}
		row.Moment = time.Unix(moment, 0)
		complete(&row)
		history = append(history, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the figures: %w", err)
	}
	return history, nil
}

// latest reads the figures of the last look; without any look they are all empty.
func (service *Service) latest(ctx context.Context) (Figures, error) {
	var figures Figures
	query := "SELECT " + strings.Join(columnsOf(minuteColumn), ", ") + " FROM server_minutes ORDER BY moment DESC LIMIT 1"
	err := service.database.QueryRowContext(ctx, query).Scan(targetsOf(&figures)...)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Figures{}, fmt.Errorf("read the figures of the last look: %w", err)
	}
	return figures, nil
}

func targetsOf(figures *Figures) []any {
	targets := make([]any, figureCount)
	for figure := range figureCount {
		targets[figure] = &figures[figure]
	}
	return targets
}

// ValueOf takes the value a chart draws from a row's figures.
type ValueOf[Row any] func(Row) charts.Value

// Points are the points of the period, one for every length of a point from From on: the average
// of the values of the rows in it, and a gap where it has none.
func (history History[Row]) Points(valueOf ValueOf[Row]) []charts.Point {
	length := time.Duration(history.Period.PointSeconds) * time.Second
	count := int(history.Period.Seconds / history.Period.PointSeconds)
	sums := make([]float64, count)
	counts := make([]int, count)
	for _, row := range history.Rows {
		value := valueOf(row.Average)
		place := int(row.Moment.Sub(history.From) / length)
		if value.IsMeasured && place >= 0 && place < count {
			sums[place] += value.Number
			counts[place]++
		}
	}
	points := make([]charts.Point, count)
	for place := range points {
		points[place].Moment = history.From.Add(time.Duration(place) * length)
		if counts[place] > 0 {
			points[place].Value = charts.Value{Number: sums[place] / float64(counts[place]), IsMeasured: true}
		}
	}
	return points
}

// Peak is the highest value of a period and the moment of its row.
type Peak struct {
	Moment time.Time
	Value  float64
}

// Peak is the highest row of the period by its highest figures, the first of equal ones; isThere
// is false when the period measured nothing.
func (history History[Row]) Peak(valueOf ValueOf[Row]) (peak Peak, isThere bool) {
	for _, row := range history.Rows {
		value := valueOf(row.Highest)
		if value.IsMeasured && (!isThere || value.Number > peak.Value) {
			peak, isThere = Peak{Moment: row.Moment, Value: value.Number}, true
		}
	}
	return peak, isThere
}

// Now is the value of the last look.
func (history History[Row]) Now(valueOf ValueOf[Row]) charts.Value {
	return valueOf(history.Latest)
}
