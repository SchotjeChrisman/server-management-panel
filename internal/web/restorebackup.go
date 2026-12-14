package web

import (
	"errors"
	"net/http"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/backups"
)

// This file holds Select restore options of User level (112): the parts a backup of /backups
// holds, to tick, and the start of the restore, which runs in the background like a backup and
// ends on 111's card "Last result".

const (
	restoreTitle       = "Select restore options"
	restorePath        = backupsPath + "/restore"
	restoreDescription = "What is restored replaces what the account has now. Files that were added since the backup stay."
)

// RestorePage is the data of the page "backup-restore".
type RestorePage struct {
	File  string
	Parts []Field
	// PartsError is why the form was refused; nil when it was not.
	PartsError  *Alert
	RestorePath string
	CancelPath  string
}

// whatRestores names the Activity entry of a restore of the account the subject names. The
// file's name is text the account chose and stays out of it.
func whatRestores(username string) string {
	return "Restore " + username + " from a backup"
}

func (site *site) showRestore(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if !site.mayUseBackups(w, r, actor) {
		return
	}
	site.showRestoreWith(w, r, actor, r.URL.Query().Get(fieldBackupFile), notDone{status: http.StatusOK}, nil)
}

// showRestoreWith shows the parts the backup's manifest names, every one ticked unless ticked
// says otherwise. A file that is no backup of this account is said on 111.
func (site *site) showRestoreWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, file string, why notDone, ticked []string) {
	if !site.isListedBackup(w, r, actor, file) {
		return
	}
	manifest, err := site.backups.Manifest(r.Context(), actor.Username, file)
	var foreign backupfile.ForeignBackupError
	if errors.Is(err, backupfile.ErrNotBackup) || errors.As(err, &foreign) {
		site.showBackupsWith(w, r, actor, notDone{status: statusRefusedForm, message: Alert{Kind: Failure, Title: err.Error()}}, nil)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	content := RestorePage{File: file, Parts: partFields(manifest.KnownParts(), ticked), RestorePath: restorePath, CancelPath: backupsPath}
	if why.fieldError != nil {
		content.PartsError = &Alert{Kind: Failure, Title: why.fieldError.Message}
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "backup-restore", Page{
		Title: restoreTitle, Description: restoreDescription, Breadcrumb: []Link{UserLevel, backupsLink}, Message: why.message, Content: content,
	})
}

// isListedBackup answers the request itself unless the file is one of the backups 111 lists at
// this moment.
func (site *site) isListedBackup(w http.ResponseWriter, r *http.Request, actor accounts.Account, file string) bool {
	listed, _, err := site.listedBackups(r, actor)
	if err != nil {
		fail(w, err)
		return false
	}
	if !slices.ContainsFunc(listed, func(backup backups.Backup) bool { return backup.Name == file }) {
		refuse(w)
		return false
	}
	return true
}

func (site *site) restoreBackup(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	file := r.PostFormValue(fieldBackupFile)
	if !site.mayUseBackups(w, r, actor) || !site.isListedBackup(w, r, actor, file) {
		return
	}
	watcher := site.watchJobs(r, actor.Username, whatRestores)
	err := site.backups.Restore(r.Context(), backupSessionOf(r, actor), file, tickedPartsOf(r), watcher, site.restoreSettingsFor(r, actor))
	var fieldError *accounts.FieldError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, backupsPath, noticeRestoreStarted)
	case errors.Is(err, backups.ErrBusy):
		showBackupsBusy(w, err, backupsLink)
	case errors.As(err, &fieldError):
		site.showRestoreWith(w, r, actor, file, notDone{status: statusRefusedForm, fieldError: fieldError}, []string{})
	default:
		answerServiceError(w, err)
	}
}

// showBackupsBusy answers a long job that another long job of the account, or the server's room,
// keeps from starting; back is the page it was started from.
func showBackupsBusy(w http.ResponseWriter, err error, back Link) {
	w.Header().Set("Retry-After", backupBusyRetrySeconds)
	showProblem(w, http.StatusServiceUnavailable, Problem{Title: "The server is busy", Text: err.Error(), Back: back})
}
