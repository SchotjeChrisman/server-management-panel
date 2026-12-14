package checks

import (
	"context"
	"log"
	"time"

	"serverpanel/internal/monitorrules"
)

// runnerLook is the time from one look of the runner for due checks to the next.
const runnerLook = 10 * time.Second

// RunWhenDue starts the checks that are due until ctx ends, then waits for the runs it started.
func (service *Service) RunWhenDue(ctx context.Context) {
	defer service.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-service.reach.After(runnerLook):
			if err := service.startDue(ctx); err != nil {
				log.Printf("Site checks: %v", err)
			}
		}
	}
}

// startDue starts the checks whose "Every" has passed since their last start, those of Admin
// level first, then the users', the one longest due first, while there is room: 20 at a moment,
// of them 10 users' and 2 of one account. A check that still runs, or finds no room, waits for
// a later look; when it starts, the starts it missed are skipped and the server's log counts
// them. A check of a site served as suspended is not run.
func (service *Service) startDue(ctx context.Context) error {
	now := service.now()
	due, err := service.query(ctx, "SELECT "+checkColumns+` FROM checks
		WHERE NOT paused AND last_start + every <= ? ORDER BY username IS NOT NULL, last_start + every, number`, now.Unix())
	if err != nil || len(due) == 0 {
		return err
	}
	sites, err := service.reach.Sites(ctx)
	if err != nil {
		return err
	}
	service.runLock.Lock()
	defer service.runLock.Unlock()
	skipped := 0
	for _, check := range due {
		if service.running[check.Number] || !service.hasRoomFor(check.Owner) || isOfSuspendedSite(check, sites) {
			continue
		}
		missed, start := startOf(check, now)
		if _, err := service.database.ExecContext(ctx, "UPDATE checks SET last_start = ? WHERE number = ?", start.Unix(), check.Number); err != nil {
			return err
		}
		skipped += missed
		service.holdRoom(check)
		service.runs.Add(1)
		go service.runAndRecord(ctx, check, sites, now)
	}
	if skipped > 0 {
		log.Printf("Site checks: %d runs were skipped because their checks still ran or found no room", skipped)
	}
	return nil
}

// startOf is how many starts a check missed since it was last due and the start to note: the
// moment it was due when it missed none, so that its pace stays, else now.
func startOf(check Check, now time.Time) (missed int, start time.Time) {
	if check.State.LastStart.IsZero() {
		return 0, now
	}
	every := time.Duration(check.Every) * time.Second
	due := check.State.LastStart.Add(every)
	missed = int(now.Sub(due) / every)
	if missed == 0 {
		return 0, due
	}
	return missed, now
}

func isOfSuspendedSite(check Check, sites map[string]Site) bool {
	if !check.Owner.IsUser() {
		return false
	}
	site, isSite := sites[check.Owner.Domain]
	return !isSite || site.IsSuspended
}

// hasRoomFor says whether a check of the owner may start now. runLock is held.
func (service *Service) hasRoomFor(owner Owner) bool {
	if len(service.running) >= monitorrules.MaxRunningChecks {
		return false
	}
	return !owner.IsUser() || (service.runningOfUsers < monitorrules.MaxRunningUserChecks &&
		service.runningOfOwners[owner.Username] < monitorrules.MaxRunningChecksPerAccount)
}

// holdRoom notes a check as running. runLock is held.
func (service *Service) holdRoom(check Check) {
	service.running[check.Number] = true
	if check.Owner.IsUser() {
		service.runningOfUsers++
		service.runningOfOwners[check.Owner.Username]++
	}
}

// giveRoom notes that a check no longer runs.
func (service *Service) giveRoom(check Check) {
	service.runLock.Lock()
	defer service.runLock.Unlock()
	delete(service.running, check.Number)
	if check.Owner.IsUser() {
		service.runningOfUsers--
		service.runningOfOwners[check.Owner.Username]--
		if service.runningOfOwners[check.Owner.Username] == 0 {
			delete(service.runningOfOwners, check.Owner.Username)
		}
	}
}

// runAndRecord runs a check once and writes down what it found.
func (service *Service) runAndRecord(ctx context.Context, check Check, sites map[string]Site, started time.Time) {
	defer service.runs.Done()
	defer service.giveRoom(check)
	result := service.ask(ctx, check, sites)
	if err := service.record(ctx, check.Number, started, result); err != nil {
		log.Printf("Site checks: %v", err)
	}
}
