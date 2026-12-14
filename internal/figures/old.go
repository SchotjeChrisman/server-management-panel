package figures

import (
	"context"
	"fmt"

	"serverpanel/internal/monitorrules"
)

const secondsPerDay = 24 * secondsPerHour

// RemoveOld removes the minute rows older than 7 days and the hour rows older than 400 days, the
// accounts' minute rows older than 24 hours, the day rows of the accounts, the sites and the file
// systems older than 400 days, the events that ended more than 30 days ago, and the numbers of the
// accounts' messages older than 5 days. The count at 00:10 runs it.
func (service *Service) RemoveOld(ctx context.Context) error {
	moment := service.now()
	now := moment.Unix()
	if _, err := service.database.ExecContext(ctx, "DELETE FROM server_minutes WHERE moment < ?", now-monitorrules.ServerMinutesKeptDays*secondsPerDay); err != nil {
		return fmt.Errorf("remove the old minute rows of the figures: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM server_hours WHERE moment < ?", now-monitorrules.ServerHoursKeptDays*secondsPerDay); err != nil {
		return fmt.Errorf("remove the old hour rows of the figures: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM account_minutes WHERE moment < ?", now-monitorrules.AccountMinutesKeptHours*secondsPerHour); err != nil {
		return fmt.Errorf("remove the old minute rows of the accounts: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM account_days WHERE day < ?", dayKey(moment.AddDate(0, 0, -monitorrules.DayRowsKeptDays))); err != nil {
		return fmt.Errorf("remove the old day rows of the accounts: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM site_days WHERE day < ?", dayKey(moment.AddDate(0, 0, -monitorrules.DayRowsKeptDays))); err != nil {
		return fmt.Errorf("remove the old day rows of the sites: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM file_system_days WHERE day < ?", dayKey(moment.AddDate(0, 0, -monitorrules.DayRowsKeptDays))); err != nil {
		return fmt.Errorf("remove the old day rows of the file systems: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM events WHERE ended < ?", now-monitorrules.EventsKeptDays*secondsPerDay); err != nil {
		return fmt.Errorf("remove the old events: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM mail_arrivals WHERE moment < ?", now-monitorrules.MailArrivalsKeptDays*secondsPerDay); err != nil {
		return fmt.Errorf("remove the old numbers of the accounts' messages: %w", err)
	}
	return nil
}
