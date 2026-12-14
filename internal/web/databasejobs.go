package web

import (
	"errors"
	"net/http"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/backups"
	"serverpanel/internal/databases"
)

// This file holds Export and Import of a database (109) and "Last backup" of 107 and 109. An
// export writes the database's dump into /backups and an import reads a file of the home into
// the database; each is a long job of the account, as a backup is, signed in as one of the
// database's own users. While one of the database runs its page says so and loads again; then
// its card says how it ended.

const (
	importTitle = "Import"
	// neverBackedUp is the Last backup of a database that has none.
	neverBackedUp = "Never"
)

func databaseExportPath(database string) string {
	return databasePath(database) + "/export"
}

func databaseImportPath(database string) string {
	return databasePath(database) + "/import"
}

// addDatabaseJobRoutes registers the routes.
//
//	POST      /user/databases/{database}/export   export the database into /backups
//	GET POST  /user/databases/{database}/import   import a file of the home into it
func (site *site) addDatabaseJobRoutes(mux *http.ServeMux) {
	one := databasesPage.Path + "/{database}"
	mux.Handle("POST "+one+"/export", site.atDatabase(site.exportDatabase))
	mux.Handle("GET "+one+"/import", site.atDatabase(site.importDatabaseForm))
	mux.Handle("POST "+one+"/import", site.atDatabase(site.importDatabase))
}

// What the Activity entries of the jobs are called, from the database's name.
func whatExportsDatabase(database string) string { return "Export database " + database }
func whatImportsDatabase(database string) string { return "Import into database " + database }

func (site *site) exportDatabase(w http.ResponseWriter, r *http.Request, actor accounts.Account, database databases.Database) {
	watcher := site.watchJobs(r, actor.Username, whatExportsDatabase)
	err := site.backups.Export(r.Context(), backupSessionOf(r, actor), database.Name, watcher)
	if err == nil {
		sendOnWithNotice(w, r, databasePath(database.Name), noticeExportStarted)
		return
	}
	site.answerDatabaseJobRefusal(w, r, actor, database.Name, err)
}

func (site *site) importDatabaseForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, database databases.Database) {
	if !site.mayUseBackups(w, r, actor) {
		return
	}
	site.showImportForm(w, r, actor, http.StatusOK, database.Name, importForm(database.Name, ""))
}

// importForm is the form of Import: empty, or after a refused request the path that was typed.
func importForm(database, path string) Form {
	return Form{
		Action: databaseImportPath(database), Submit: importTitle, CancelPath: databasePath(database),
		Fields: []Field{{Kind: Text, Name: backups.FieldPath, Label: "File in your home folder", Value: path, Required: true, Autocomplete: "off"}},
	}
}

func (site *site) showImportForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, database string, form Form) {
	showInFrame(w, r, status, actor, accounts.LevelUser, "one-form", Page{
		Title:       importTitle,
		Description: "Tables in the file replace tables of the same name.",
		Breadcrumb:  databaseUserBreadcrumb(database),
		Content:     form,
	})
}

func (site *site) importDatabase(w http.ResponseWriter, r *http.Request, actor accounts.Account, database databases.Database) {
	path := r.PostFormValue(backups.FieldPath)
	watcher := site.watchJobs(r, actor.Username, whatImportsDatabase)
	err := site.backups.Import(r.Context(), backupSessionOf(r, actor), database.Name, path, watcher)
	var fieldError *accounts.FieldError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, databasePath(database.Name), noticeImportStarted)
	case errors.As(err, &fieldError):
		site.showImportForm(w, r, actor, statusRefusedForm, database.Name, importForm(database.Name, path).withError(fieldError))
	default:
		site.answerDatabaseJobRefusal(w, r, actor, database.Name, err)
	}
}

// answerDatabaseJobRefusal answers an export or an import that did not start: busy, the reseller
// setting of 023, a database without a user, or a refusal or failure of its own.
func (site *site) answerDatabaseJobRefusal(w http.ResponseWriter, r *http.Request, actor accounts.Account, database string, err error) {
	switch {
	case errors.Is(err, backups.ErrBusy):
		showBackupsBusy(w, err, Link{Name: "Back to " + database, Path: databasePath(database)})
	case errors.Is(err, backups.ErrResellersNotAllowed):
		showResellersNotAllowed(w, err)
	case errors.Is(err, backups.ErrNoDatabaseUser):
		site.showDatabaseWith(w, r, actor, database, statusRefusedForm, nil, Alert{Kind: Failure, Title: err.Error()})
	default:
		answerServiceError(w, err)
	}
}

// lastBackupText is the Last backup of a database: the moment its last backup finished, or Never.
func lastBackupText(lastBackups map[string]time.Time, database string) string {
	moment, isBackedUp := lastBackups[database]
	if !isBackedUp {
		return neverBackedUp
	}
	return momentText(moment)
}

// databaseJobCard is what 109 shows of the account's last long job when it is an export or an
// import of this database: whether it runs, else how it ended. Any other job shows nothing.
func databaseJobCard(job backups.Job, isFound bool, database string) (isRunning bool, card BackupResultCard) {
	if !isFound || !job.IsAbout(database) {
		return false, BackupResultCard{}
	}
	if job.State == backups.Running {
		return true, BackupResultCard{}
	}
	return false, BackupResultCard{State: jobStatus(job.State), Lines: job.ResultLines()}
}

// exportsFolder is where the notice of an export leads: the folder of backups in the file manager.
var exportsFolder = Link{Name: "Open /" + backuprules.Folder, Path: folderPath(backuprules.Folder)}
