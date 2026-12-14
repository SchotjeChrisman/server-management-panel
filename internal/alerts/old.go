package alerts

import (
	"context"
	"fmt"

	"serverpanel/internal/monitorrules"
)

// RemoveOld removes the alerts that were resolved more than DayRowsKeptDays ago, with their
// events. The count at 00:10 runs it.
func (service *Service) RemoveOld(ctx context.Context) error {
	oldest := service.now().AddDate(0, 0, -monitorrules.DayRowsKeptDays)
	if _, err := service.database.ExecContext(ctx, "DELETE FROM alerts WHERE ended < ?", oldest.Unix()); err != nil {
		return fmt.Errorf("remove the old alerts: %w", err)
	}
	return nil
}
