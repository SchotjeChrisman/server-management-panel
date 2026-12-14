package checks

import (
	"context"
	"fmt"
	"time"

	"serverpanel/internal/monitorrules"
)

// outagesKeptFor is how long an ended outage is kept, as long as the day rows of monitoring.
const outagesKeptFor = monitorrules.DayRowsKeptDays * 24 * time.Hour

// RemoveOld removes the runs past the 24 hours their pages show and the outages that ended
// longer ago than they are kept. Open outages stay.
func (service *Service) RemoveOld(ctx context.Context) error {
	now := service.now()
	if _, err := service.database.ExecContext(ctx, "DELETE FROM check_runs WHERE moment < ?", now.Add(-runsShownFor).Unix()); err != nil {
		return fmt.Errorf("remove the old runs of the checks: %w", err)
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM check_outages WHERE ended < ?", now.Add(-outagesKeptFor).Unix()); err != nil {
		return fmt.Errorf("remove the old outages of the checks: %w", err)
	}
	return nil
}
