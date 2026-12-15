package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func scheduleFields(storage string) url.Values {
	return url.Values{"backup_schedule_on": {"on"}, "backup_hour": {"4"}, "backup_daily_kept": {"7"}, "backup_weekly_kept": {"2"}, "backup_storage": {storage}}
}

// Backups as 032 becomes: the schedule with the key file's sentence, Edit schedule, "Back up
// now", and the runs with "Show in Activity" and "Delete".
func TestServerBackups(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantInOrder(t, boss.get("/admin").Body.String(), sidebarGroup("Server care"), sidebarLink("/admin/php", "PHP versions"), sidebarLink("/admin/backups", "Backups"))
	wantInOrder(t, boss.get(backupsPage.Path).Body.String(),
		"Backups", "Schedule", `href="/admin/backups/schedule"`, "Edit schedule",
		"Backs up", "All sites and all databases", "Runs", "Off", "Keeps", "14 daily and 8 weekly backups", "Stores them at", "This server",
		"can only be read with this server&#39;s key file /etc/server-panel/backup-secrets.key. Keep a copy of it somewhere else.",
		`action="/admin/backups/run"`, "Back up now",
		"Taken", "Contains", "Size", "Stored at", "Status",
	)

	wantRedirect(t, boss.post(backUpNowPath, nil), "/admin/backups?notice=backup-run-started")
	panel.serverBackups.Wait()
	page := boss.get(backupsPage.Path + "?notice=backup-run-started").Body.String()
	wantAll(t, page, "Backup started")
	wantInOrder(t, page, "1 - 1 of 1", "Today ", " sites, ", " databases", "This server", "Complete", "Show in Activity", "Delete")
	runs, err := panel.serverBackups.Runs(t.Context())
	if err != nil || len(runs) != 1 || runs[0].Entry == 0 {
		t.Fatalf("the runs are %+v, %v", runs, err)
	}
	wantAll(t, page, `href="/admin/activity/`+strconv.FormatInt(runs[0].Entry, 10)+`"`)
	wantInOrder(t, boss.get(activityEntryPath(strconv.FormatInt(runs[0].Entry, 10))).Body.String(), "Backup", "Server", "boss", "Back up ")

	asked := panel.rootService.requests()
	wantRedirect(t, boss.post(deleteRunPath(strconv.FormatInt(runs[0].Number, 10)), nil), "/admin/backups?notice=backup-run-deleted")
	if since := panel.askedSince(asked); since != "remove run "+runs[0].Name {
		t.Errorf("the delete asked the root service %q", since)
	}
	wantAll(t, boss.get(backupsPage.Path+"?notice=backup-run-deleted").Body.String(), "Backup deleted")
	wantStatus(t, boss.post(deleteRunPath(strconv.FormatInt(runs[0].Number, 10)), nil), http.StatusForbidden)
	wantStatus(t, boss.post(deleteRunPath("+1"), nil), http.StatusForbidden)
}

// Rule: the schedule takes only a storage of the list, and its card shows what was saved.
func TestEditSchedule(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantInOrder(t, boss.get(editSchedulePath).Body.String(),
		"Edit schedule", `name="backup_schedule_on"`, "Back up every night", `name="backup_hour"`, `value="3" selected`, "03:00",
		`name="backup_daily_kept"`, `value="14"`, `name="backup_weekly_kept"`, `value="8"`, `name="backup_storage"`, "This server", "Save", "Cancel")

	refused := boss.post(editSchedulePath, scheduleFields("2"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "Choose one from the list.")

	wantRedirect(t, boss.post(backupStoragePage.Path+"/add", storageFields("Storage Box")), "/admin/backup-storage/2?notice=storage-added")
	wantRedirect(t, boss.post(editSchedulePath, scheduleFields("2")), "/admin/backups?notice=schedule-saved")
	saved := boss.get(backupsPage.Path + "?notice=schedule-saved").Body.String()
	wantAll(t, saved, "Schedule saved")
	wantInOrder(t, saved,
		"Every night at 04:00", "7 daily and 2 weekly backups", `<a href="/admin/backup-storage/2">Storage Box (SFTP)</a>`)

	refused = boss.post(storagePath(2)+"/delete", nil)
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "The schedule sends its runs to this storage.")
	wantStatus(t, panel.visitorAs("hostco").get(editSchedulePath), http.StatusForbidden)
}

// Rule: "Back up now" during a run is refused with 503 and Retry-After.
func TestBackUpNowDuringARun(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	panel.backupRoot.hold = make(chan struct{})
	wantRedirect(t, boss.post(backUpNowPath, nil), "/admin/backups?notice=backup-run-started")
	second := boss.post(backUpNowPath, nil)
	wantStatus(t, second, http.StatusServiceUnavailable)
	if second.Header().Get("Retry-After") != "10" || !strings.Contains(second.Body.String(), "A backup of the server is running.") {
		t.Errorf("Retry-After is %q, the page says %s", second.Header().Get("Retry-After"), second.Body.String())
	}
	wantAll(t, boss.get(backupsPage.Path).Body.String(), "Running")
	close(panel.backupRoot.hold)
	panel.serverBackups.Wait()
}
