package panelupdate

import (
	"context"
	"log"
	"time"

	"serverpanel/internal/rootapi"
)

// From the moment the root service has the release, the panel-web that asked for it reads the
// update's result every 5 seconds, and closes the entry from the first ended result that names
// it. When the update unit stops that panel-web, the one that starts next carries on: at its start
// it sends read_panel_update with its own version, its proof of life for the unit's watch, keeps
// the entry the result names out of the start's rule that fails every running entry, and follows
// the result the same way. Whoever closes the entry tells every admin how the update went, so each
// update is told once.

// panelUpdatesPath is where an admin sees how an update went.
const panelUpdatesPath = "/admin/panel"

// KeptEntry is the entry of the update a result read at start names, which the start leaves
// running for FollowFromStart to close. A stale result reads as ended at start already and still
// has its entry closed, with its message; closing an entry that is not running changes nothing.
func KeptEntry(atStart rootapi.PanelUpdate) int64 {
	if atStart.Result == nil {
		return 0
	}
	return atStart.Result.Entry
}

// FollowFromStart empties the update folder and follows the update read at start to its end.
func (service *Service) FollowFromStart(ctx context.Context, atStart rootapi.PanelUpdate) {
	if err := service.emptyFolder(); err != nil {
		log.Printf("the update folder was not emptied: %v", err)
	}
	result := atStart.Result
	if result == nil {
		return
	}
	if result.HasEnded() {
		service.close(ctx, atStart)
		return
	}
	service.setRunning(Running{Version: result.To, Entry: result.Entry})
	service.jobs.Add(1)
	defer service.jobs.Done()
	service.followToEnd(ctx, result.Entry)
}

// followToEnd reads the result every few seconds until it has ended, and closes the entry. A
// result that never ends is made stale by the root service once the update unit stops.
func (service *Service) followToEnd(ctx context.Context, entry int64) {
	isLogged := false
	for {
		update, err := service.LastUpdate(ctx)
		switch {
		case err != nil:
			if !isLogged {
				log.Printf("the result of the panel's update is not read yet: %v", err)
				isLogged = true
			}
		case update.Result == nil || update.Result.Entry != entry:
			service.closeLost(ctx, entry)
			return
		case update.Result.HasEnded():
			service.close(ctx, update)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(service.pollPause):
		}
	}
}

// close ends the entry the result names: done when the update was done and this panel-web runs the
// new version, failed with the reason and the journal's lines otherwise. Only the closing that
// found the entry running sends the message.
func (service *Service) close(ctx context.Context, update rootapi.PanelUpdate) {
	result := *update.Result
	isDone := result.State == rootapi.UpdateDone && result.To == service.reach.Own.Version
	wasRunning, err := service.entries.Close(ctx, result.Entry, restartStep, closingLines(result, update.Output, isDone), !isDone)
	service.setRunning(Running{})
	if err != nil {
		log.Print(err)
		return
	}
	if !wasRunning {
		return
	}
	subject := messageSubject(result, isDone)
	if subject == "" {
		return
	}
	text := subject + ". Panel updates shows how it went: " + panelUpdatesPath
	if err := service.reach.TellAdmins(ctx, subject, text); err != nil {
		log.Printf("the admins were not told how the panel's update went: %v", err)
	}
}

// closeLost fails an entry whose result is gone or names another update, which only a hand that
// removed the result file can bring about.
func (service *Service) closeLost(ctx context.Context, entry int64) {
	if _, err := service.entries.Close(ctx, entry, restartStep, []string{"The update's result is gone."}, true); err != nil {
		log.Print(err)
	}
	service.setRunning(Running{})
}

// closingLines is what the last step of the entry says.
func closingLines(result rootapi.UpdateResult, output []string, isDone bool) []string {
	switch {
	case isDone:
		return []string{"Updated from " + result.From + " to " + result.To + "."}
	case result.State == rootapi.UpdateDone:
		return []string{"The update to " + result.To + " was done, but this panel does not run it."}
	case result.State == rootapi.UpdateNotPutBack:
		return append([]string{result.From + " could not be put back: " + result.Reason}, output...)
	}
	return append([]string{result.Reason}, output...)
}

// messageSubject is the message every admin gets, without its link; empty: none. "runs again" is
// said only for a failed result, which the unit writes only after the old pair held its watch.
func messageSubject(result rootapi.UpdateResult, isDone bool) string {
	switch {
	case isDone:
		return "The panel was updated to " + result.To
	case result.State == rootapi.UpdateFailed:
		return "The panel could not be updated to " + result.To + ". " + result.From + " runs again"
	case result.State == rootapi.UpdateNotPutBack:
		return "The panel could not be updated to " + result.To + ", and " + result.From + " could not be put back"
	}
	return ""
}
