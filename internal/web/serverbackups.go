package web

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/serverbackups"
	"serverpanel/internal/settings"
)

// This file holds Backups of Admin level (032): the schedule with its Edit schedule, "Back up
// now", and the runs with "Show in Activity" and "Delete". A run backs up every account in the
// background as an Activity entry; the page lists how each one went.

var backupsPage = Link{Name: "Backups", Path: "/admin/backups"}

const (
	editSchedulePath  = "/admin/backups/schedule"
	backUpNowPath     = "/admin/backups/run"
	editScheduleTitle = "Edit schedule"
	// keyFileSentence is under the schedule: what no run holds and the owner keeps elsewhere.
	keyFileSentence = "Passwords and certificate keys inside backups can only be read with this server's key file " +
		"/etc/server-panel/backup-secrets.key. Keep a copy of it somewhere else."
)

func deleteRunPath(number string) string {
	return numberPath(backupsPage.Path, number) + "/delete"
}

func (site *site) addServerBackupRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler { return site.at(accounts.LevelAdmin, handler) }
	mux.Handle("GET "+backupsPage.Path, at(site.showServerBackups))
	mux.Handle("GET "+editSchedulePath, at(site.showEditSchedule))
	mux.Handle("POST "+editSchedulePath, at(site.saveSchedule))
	mux.Handle("POST "+backUpNowPath, at(site.backUpNow))
	mux.Handle("POST "+deleteRunPath(pathNumber), at(site.deleteRun))
}

// ServerBackupsPage is the data of the page "server-backups".
type ServerBackupsPage struct {
	Schedule    []Detail
	EditPath    string
	KeySentence string
	BackUpNow   string
	Toolbar     Toolbar
	Runs        Table
}

func (site *site) showServerBackups(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showServerBackupsWith(w, r, actor, notDone{status: http.StatusOK})
}

// showServerBackupsWith shows the page; why is the answer's status and what was not done.
func (site *site) showServerBackupsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, why notDone) {
	storages, err := site.serverBackups.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	runs, err := site.serverBackups.Runs(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	list := site.runList()
	shown := list.show(list.query(r), runs)
	table := Table{Label: "Runs", Columns: shown.Columns}
	for _, run := range shown.Items {
		table.Rows = append(table.Rows, Row{Cells: list.cells(run), Menu: runMenu(run)})
	}
	showInFrame(w, r, why.status, actor, accounts.LevelAdmin, "server-backups", Page{
		Title:      backupsPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Message:    why.message,
		Content: ServerBackupsPage{
			Schedule:    scheduleDetails(site.serverBackups.ScheduleNow(), storages),
			EditPath:    editSchedulePath,
			KeySentence: keyFileSentence,
			BackUpNow:   backUpNowPath,
			Toolbar:     Toolbar{Paging: shown.Paging},
			Runs:        table,
		},
	})
}

// scheduleDetails is the schedule as its card shows it.
func scheduleDetails(schedule serverbackups.Schedule, storages []serverbackups.Storage) []Detail {
	runs := "Off"
	if schedule.IsOn {
		runs = fmt.Sprintf("Every night at %02d:00", schedule.Hour)
	}
	storedAt := Cell{}
	for _, storage := range storages {
		if storage.Number != schedule.Storage {
			continue
		}
		storedAt.Text = storage.Name
		if storage.Kind == serverbackups.KindSFTP {
			storedAt = Cell{Text: storage.Name + " (SFTP)", Path: storagePath(storage.Number)}
		}
	}
	return []Detail{
		{Term: "Backs up", Value: Cell{Text: "All sites and all databases"}},
		{Term: "Runs", Value: Cell{Text: runs}},
		{Term: "Keeps", Value: Cell{Text: fmt.Sprintf("%d daily and %d weekly backups", schedule.DailyKept, schedule.WeeklyKept)}},
		{Term: "Stores them at", Value: storedAt},
	}
}

// runList describes the runs to the list view. They come newest first.
func (site *site) runList() list[serverbackups.Run] {
	now := site.now()
	return list[serverbackups.Run]{
		Path:     backupsPage.Path,
		SearchIn: func(run serverbackups.Run) string { return run.StorageName },
		Columns: []listColumn[serverbackups.Run]{
			{
				Key: "taken", Title: "Taken",
				Cell:    func(run serverbackups.Run) Cell { return Cell{Text: takenText(run.Started, now)} },
				Compare: func(a, b serverbackups.Run) int { return a.Started.Compare(b.Started) },
			},
			{Key: "contains", Title: "Contains", Cell: func(run serverbackups.Run) Cell { return Cell{Text: containsText(run)} }},
			{
				Key: "size", Title: "Size",
				Cell:    func(run serverbackups.Run) Cell { return Cell{Text: sizeText(run.Bytes)} },
				Compare: func(a, b serverbackups.Run) int { return cmp.Compare(a.Bytes, b.Bytes) },
			},
			{Key: "stored", Title: "Stored at", Cell: func(run serverbackups.Run) Cell { return Cell{Text: run.WhereStored()} }},
			{Key: "status", Title: "Status", Cell: func(run serverbackups.Run) Cell { return Cell{Status: backupRunStatus(run.State)} }},
		},
	}
}

// takenText is when a run started: "Today 03:00", "Yesterday 03:00" or "8 December 03:00".
func takenText(moment, now time.Time) string {
	moment, now = moment.In(time.Local), now.In(time.Local)
	year, month, day := now.Date()
	clock := moment.Format("15:04")
	switch moment.Format(time.DateOnly) {
	case time.Date(year, month, day, 0, 0, 0, 0, time.Local).Format(time.DateOnly):
		return "Today " + clock
	case time.Date(year, month, day-1, 0, 0, 0, 0, time.Local).Format(time.DateOnly):
		return "Yesterday " + clock
	}
	return momentText(moment)
}

func containsText(run serverbackups.Run) string {
	return countOf(run.Domains, "site", "sites") + ", " + countOf(run.Databases, "database", "databases")
}

func countOf(count int, one, many string) string {
	if count == 1 {
		return "1 " + one
	}
	return strconv.Itoa(count) + " " + many
}

func backupRunStatus(state serverbackups.RunState) Status {
	switch state {
	case serverbackups.RunRunning:
		return Running
	case serverbackups.RunComplete:
		return Complete
	case serverbackups.RunStopped:
		return Stopped
	}
	return Failed
}

// runMenu leads to the run's Activity entry, when it has one, and deletes it.
func runMenu(run serverbackups.Run) RowMenu {
	number := addressNumber(run.Number)
	var items []MenuItem
	if run.Entry != 0 {
		items = append(items, MenuItem{Label: "Show in Activity", Path: activityEntryPath(addressNumber(run.Entry))})
	}
	items = append(items, MenuItem{Label: "Delete", PostsTo: deleteRunPath(number), IsDanger: true})
	return RowMenu{ID: "row-menu-" + number, Label: "Actions for the run of " + momentText(run.Started), Items: items}
}

func (site *site) backUpNow(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return serverbackups.WhatBackup })
	err := site.serverBackups.Start(r.Context(), startedBy(sessionOf(r)), false, watcher)
	switch {
	case err == nil:
		sendOnWithNotice(w, r, backupsPage.Path, noticeBackupRunStarted)
	case errors.Is(err, serverbackups.ErrRunRuns):
		showBackupsBusy(w, err, Link{Name: "Back to " + backupsPage.Name, Path: backupsPage.Path})
	default:
		fail(w, err)
	}
}

func (site *site) deleteRun(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	run, err := site.serverBackups.RunNumbered(r.Context(), r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	err = site.serverBackups.DeleteRun(r.Context(), run.Number)
	switch {
	case err == nil:
		sendOnWithNotice(w, r, backupsPage.Path, noticeBackupRunDeleted)
	case errors.Is(err, serverbackups.ErrBusy):
		showBackupsBusy(w, err, Link{Name: "Back to " + backupsPage.Name, Path: backupsPage.Path})
	default:
		why, isForPage := whyServerChangeNotDone(w, err)
		if !isForPage {
			return
		}
		if why.fieldError != nil {
			why.message = Alert{Kind: Failure, Title: why.fieldError.Message}
		}
		site.showServerBackupsWith(w, r, actor, why)
	}
}

// scheduleForm is Edit schedule holding what shown holds.
func scheduleForm(shown shownSettings, storages []serverbackups.Storage) Form {
	hours := make([]Option, 24)
	for hour := range hours {
		hours[hour] = Option{Value: strconv.Itoa(hour), Label: fmt.Sprintf("%02d:00", hour)}
	}
	var storageOptions []Option
	for _, storage := range storages {
		storageOptions = append(storageOptions, Option{Value: strconv.FormatInt(storage.Number, 10), Label: storage.Name})
	}
	return Form{
		Action: editSchedulePath, Submit: "Save", CancelPath: backupsPage.Path,
		Fields: []Field{
			{Kind: Switch, Name: string(serverbackups.FieldScheduleOn), Label: "Back up every night", Checked: shown.isTicked(serverbackups.FieldScheduleOn)},
			{Kind: Select, Name: string(serverbackups.FieldHour), Label: "At", Value: shown.text(serverbackups.FieldHour), Options: hours, Help: "In the server's time."},
			{
				Kind: Text, Name: string(serverbackups.FieldDailyKept), Label: "Daily backups kept", Value: shown.text(serverbackups.FieldDailyKept),
				Required: true, Numeric: true, Help: "From 1 to 90: the newest that are complete.",
			},
			{
				Kind: Text, Name: string(serverbackups.FieldWeeklyKept), Label: "Weekly backups kept", Value: shown.text(serverbackups.FieldWeeklyKept),
				Required: true, Numeric: true, Help: "From 0 to 52: of the older ones, the newest of each week.",
			},
			{Kind: Select, Name: string(serverbackups.FieldStorage), Label: "Stores them at", Value: shown.text(serverbackups.FieldStorage), Options: storageOptions},
		},
	}
}

func (site *site) showEditSchedule(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showScheduleForm(w, r, actor, storedSettings(site.settings.Current()), nil)
}

func (site *site) saveSchedule(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	err := site.serverBackups.SaveSchedule(r.Context(), settingsOfForm(r))
	var fieldError *settings.FieldError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, backupsPage.Path, noticeScheduleSaved)
	case errors.As(err, &fieldError):
		site.showScheduleForm(w, r, actor, typedSettings(r), &accounts.FieldError{Field: string(fieldError.Field), Message: fieldError.Message})
	default:
		fail(w, err)
	}
}

// showScheduleForm shows Edit schedule; refused is why the form was refused, nil when it was not.
func (site *site) showScheduleForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, shown shownSettings, refused *accounts.FieldError) {
	storages, err := site.serverBackups.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	form, status := scheduleForm(shown, storages), http.StatusOK
	if refused != nil {
		form, status = form.withError(refused), statusRefusedForm
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "one-form", Page{
		Title:       editScheduleTitle,
		Description: "The runs back up every account. What is kept is worked out after each scheduled run; runs of Back up now stay until they are deleted.",
		Breadcrumb:  []Link{AdminLevel, backupsPage},
		Content:     form,
	})
}
