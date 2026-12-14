package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/backups"
	"serverpanel/internal/files"
)

// This file holds Create / restore backups of User level (111): the parts to back up, the
// choice of a backup to restore, and the account's backups in /backups. A backup runs in the
// background; while it runs the page says so and loads again every 2 seconds, and afterwards a
// card says what the last one did. The restore card leads to 112 (restorebackup.go).

const (
	backupsTitle = "Create / restore backups"
	backupsPath  = "/user/backups"
	// fieldBackupFile is the backup a row or the restore card names.
	fieldBackupFile = "file"
	// backupBusyRetrySeconds is when the browser may ask again after a backup was refused
	// because another long job runs.
	backupBusyRetrySeconds = "10"
)

var backupsLink = Link{Name: backupsTitle, Path: backupsPath}

// backupPartGroups are the parts of a backup in the groups and the order drawn, by their form
// names.
var backupPartGroups = []struct {
	title string
	parts []string
}{
	{"Website data", []string{backupfile.PartDomainsDirectory, backupfile.PartSubdomainLists}},
	{"E-mail", []string{
		backupfile.PartPOPAccounts, backupfile.PartForwarders, backupfile.PartAutoresponders,
		backupfile.PartVacationMessages, backupfile.PartEmailSettings,
	}},
	{"FTP", []string{backupfile.PartFTPAccounts, backupfile.PartFTPSettings}},
	{"Databases", []string{backupfile.PartDatabases}},
}

func (site *site) addBackupRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+backupsPath, site.at(accounts.LevelUser, site.showBackups))
	mux.Handle("POST "+backupsPath+"/create", site.at(accounts.LevelUser, site.createBackup))
	mux.Handle("POST "+backupsPath+"/delete", site.at(accounts.LevelUser, site.deleteBackup))
	mux.Handle("GET "+restorePath, site.at(accounts.LevelUser, site.showRestore))
	mux.Handle("POST "+restorePath, site.at(accounts.LevelUser, site.restoreBackup))
}

// BackupsPage is the data of the page "backups".
type BackupsPage struct {
	// IsRunning says a long job of the account runs: the page says so and loads again.
	IsRunning bool
	// LastResult is the card of the last job that ended; no Lines: none.
	LastResult BackupResultCard
	CreatePath string
	Parts      []Field
	// PartsError is why the form was refused; nil when it was not.
	PartsError *Alert
	// RestorePath is 112, which takes the chosen file; Restore is its list of files.
	RestorePath string
	Restore     Field
	UploadPath  string
	MaxUpload   string
	Backups     Table
	// HasMore says the folder holds more backups than the table shows.
	HasMore bool
}

// BackupResultCard is what the last job of the account did.
type BackupResultCard struct {
	State Status
	Lines []string
}

func (site *site) showBackups(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if !site.mayUseBackups(w, r, actor) {
		return
	}
	site.showBackupsWith(w, r, actor, notDone{status: http.StatusOK}, nil)
}

// mayUseBackups answers the request itself when 023 keeps the session from the backups.
func (site *site) mayUseBackups(w http.ResponseWriter, r *http.Request, actor accounts.Account) bool {
	err := site.backups.CheckSession(r.Context(), backupSessionOf(r, actor))
	if errors.Is(err, backups.ErrResellersNotAllowed) {
		showResellersNotAllowed(w, err)
		return false
	}
	if err != nil {
		answerServiceError(w, err)
		return false
	}
	return true
}

// showResellersNotAllowed answers a reseller acting as its user while 023 does not let it back
// up its users.
func showResellersNotAllowed(w http.ResponseWriter, err error) {
	showProblem(w, http.StatusForbidden, Problem{Title: "Not allowed", Text: err.Error(), Back: Link{Name: "Back to User level", Path: UserLevel.Path}})
}

func backupSessionOf(r *http.Request, actor accounts.Account) backups.Session {
	return backups.Session{Account: actor, ActingFor: sessionOf(r).ActingFor}
}

// showBackupsWith shows the page; why is the answer's status and what was not done, and ticked
// the parts as a refused form had them, nil for all.
func (site *site) showBackupsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, why notDone, ticked []string) {
	listed, hasMore, err := site.listedBackups(r, actor)
	if err != nil {
		fail(w, err)
		return
	}
	job, found, err := site.backups.Job(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	content := BackupsPage{
		IsRunning:   found && job.State == backups.Running,
		CreatePath:  backupsPath + "/create",
		Parts:       backupPartFields(ticked),
		RestorePath: restorePath,
		Restore:     restoreChoice(listed),
		UploadPath:  uploadFormPath(backuprules.Folder),
		MaxUpload:   files.SizeText(site.maxUploadBytes()),
		Backups:     backupsTable(listed),
		HasMore:     hasMore,
	}
	if why.fieldError != nil {
		content.PartsError = &Alert{Kind: Failure, Title: why.fieldError.Message}
	}
	if found && !content.IsRunning {
		content.LastResult = BackupResultCard{State: jobStatus(job.State), Lines: job.ResultLines()}
	}
	if content.IsRunning {
		w.Header().Set("Refresh", secondsBetweenReloads)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "backups", Page{
		Title: backupsTitle, Breadcrumb: []Link{UserLevel}, Message: why.message, Content: content,
	})
}

// listedBackups are the backups the page lists; a folder that is not there yet holds none.
func (site *site) listedBackups(r *http.Request, actor accounts.Account) ([]backups.Backup, bool, error) {
	folder, err := site.files.List(r.Context(), actor.Username, backuprules.Folder)
	var notFound *files.NotFoundError
	if errors.As(err, &notFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	listed, hasMore := backups.Listed(folder)
	return listed, hasMore, nil
}

// backupPartFields are the four groups of tick boxes, every box ticked on the first view.
func backupPartFields(ticked []string) []Field {
	return partFields(backupfile.Parts, ticked)
}

// partFields are the groups of tick boxes of the offered parts, a group without any left out;
// ticked nil ticks every box.
func partFields(offered, ticked []string) []Field {
	var fields []Field
	for index, group := range backupPartGroups {
		var ticks []Tick
		for _, part := range group.parts {
			if slices.Contains(offered, part) {
				ticks = append(ticks, Tick{Name: part, Label: backups.PartLabel(part), Checked: ticked == nil || slices.Contains(ticked, part)})
			}
		}
		if len(ticks) > 0 {
			fields = append(fields, Field{Kind: Checkboxes, Name: "parts-" + strconv.Itoa(index+1), Label: group.title, Ticks: ticks})
		}
	}
	return fields
}

func restoreChoice(listed []backups.Backup) Field {
	choice := Field{Kind: Select, Name: fieldBackupFile, Label: "Backup file", Required: true}
	for _, backup := range listed {
		choice.Options = append(choice.Options, Option{Value: backup.Name, Label: backup.Name})
	}
	return choice
}

func backupsTable(listed []backups.Backup) Table {
	table := Table{Label: "Your current backups", Columns: []Column{{Title: "File"}, {Title: "Created"}, {Title: "Size"}}}
	for _, backup := range listed {
		table.Rows = append(table.Rows, Row{
			Key: backup.Name,
			Menu: RowMenu{ID: "backup-" + backup.Name, Label: "Actions for " + backup.Name, Items: []MenuItem{
				{Label: "Download", Path: downloadFilePath(backuprules.Folder + "/" + backup.Name)},
				{Label: "Delete", PostsTo: backupsPath + "/delete", Field: fieldBackupFile, Value: backup.Name, IsDanger: true},
			}},
			Cells: []Cell{{Text: backup.Name}, {Text: momentText(backup.Created)}, {Text: files.SizeText(backup.Size)}},
		})
	}
	return table
}

// whatBacksUp names the Activity entry of a backup of the account the subject names.
func whatBacksUp(username string) string {
	return "Back up " + username
}

func jobStatus(state backups.State) Status {
	switch state {
	case backups.Done:
		return Done
	case backups.Stopped:
		return Stopped
	}
	return Failed
}

// tickedPartsOf are the parts the form ticked.
func tickedPartsOf(r *http.Request) []string {
	var ticked []string
	for _, part := range backupfile.Parts {
		if r.PostFormValue(part) == "on" {
			ticked = append(ticked, part)
		}
	}
	return ticked
}

func (site *site) createBackup(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := tickedPartsOf(r)
	watcher := site.watchJobs(r, actor.Username, whatBacksUp)
	err := site.backups.Create(r.Context(), backupSessionOf(r, actor), ticked, watcher)
	var fieldError *accounts.FieldError
	var overThreshold *backups.OverThresholdError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, backupsPath, noticeBackupStarted)
	case errors.Is(err, backups.ErrBusy):
		showBackupsBusy(w, err, backupsLink)
	case errors.Is(err, backups.ErrResellersNotAllowed):
		showProblem(w, http.StatusForbidden, Problem{Title: "Not allowed", Text: err.Error(), Back: Link{Name: "Back to User level", Path: UserLevel.Path}})
	case errors.As(err, &fieldError):
		site.showBackupsWith(w, r, actor, notDone{status: statusRefusedForm, fieldError: fieldError}, []string{})
	case errors.Is(err, backups.ErrBackupsOff), errors.Is(err, backups.ErrManifestTooLarge), errors.As(err, &overThreshold):
		site.showBackupsWith(w, r, actor, notDone{status: statusRefusedForm, message: Alert{Kind: Failure, Title: err.Error()}}, ticked)
	default:
		answerServiceError(w, err)
	}
}

// deleteBackup deletes one backup the page lists; any other name is refused.
func (site *site) deleteBackup(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if !site.mayUseBackups(w, r, actor) {
		return
	}
	file := r.PostFormValue(fieldBackupFile)
	if !site.isListedBackup(w, r, actor, file) {
		return
	}
	report, err := site.files.Delete(r.Context(), actor.Username, backuprules.Folder, []string{file})
	var refused *files.RefusedError
	switch {
	case errors.As(err, &refused):
		site.showBackupsWith(w, r, actor, notDone{status: statusRefusedForm, message: Alert{Kind: Failure, Title: refused.Sentence}}, nil)
	case err != nil:
		fail(w, err)
	case !report.IsWhole:
		site.showBackupsWith(w, r, actor, notDone{status: statusRefusedForm, message: Alert{Kind: Failure, Title: report.Text}}, nil)
	default:
		sendOnWithNotice(w, r, backupsPath, noticeBackupDeleted)
	}
}
