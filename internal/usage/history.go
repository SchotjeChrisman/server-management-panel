package usage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// DayBytes is the bandwidth of one day.
type DayBytes struct {
	Day   time.Time
	Bytes int64
}

// AccountBandwidthDays returns an account's own bandwidth on each of the count days before today,
// the oldest first.
func (service *Service) AccountBandwidthDays(ctx context.Context, username string, count int) ([]DayBytes, error) {
	return service.bandwidthDays(ctx, count, "SELECT day, SUM(bytes) FROM bandwidth_days WHERE username = ? AND day >= ? AND day < ? GROUP BY day", username)
}

// ServerBandwidthDays returns the bandwidth of every account together on each of the count days
// before today, the oldest first.
func (service *Service) ServerBandwidthDays(ctx context.Context, count int) ([]DayBytes, error) {
	return service.bandwidthDays(ctx, count, "SELECT day, SUM(bytes) FROM bandwidth_days WHERE day >= ? AND day < ? GROUP BY day")
}

// bandwidthDays runs query, which sums the bytes per day from its last two values on, and gives a
// day without rows 0 bytes. Today is left out: its logs are read tomorrow.
func (service *Service) bandwidthDays(ctx context.Context, count int, query string, values ...any) ([]DayBytes, error) {
	today := startOfDay(service.now())
	first := today.AddDate(0, 0, -count)
	days := make([]DayBytes, count)
	position := map[string]int{}
	for index := range days {
		days[index].Day = first.AddDate(0, 0, index)
		position[dayKey(days[index].Day)] = index
	}
	err := service.eachRow(ctx, func(rows *sql.Rows) error {
		var day string
		var bytes int64
		if err := rows.Scan(&day, &bytes); err != nil {
			return err
		}
		if index, isShown := position[day]; isShown {
			days[index].Bytes = bytes
		}
		return nil
	}, query, append(values, dayKey(first), dayKey(today))...)
	if err != nil {
		return nil, fmt.Errorf("read the bandwidth per day: %w", err)
	}
	return days, nil
}
