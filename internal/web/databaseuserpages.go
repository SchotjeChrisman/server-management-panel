package web

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/databases"
	"serverpanel/internal/sites"
)

// This file holds the page of one database of User level (109) with deleting its users, Create
// new database user (110), and Change password of a database user, which is 110's form without
// the name. The database in the address must be one of the session's account, and the user one of
// that database; anything else is refused like a name nobody has.

const (
	createDatabaseUserTitle = "Create new database user"
	// databaseUserHost is where every database user signs in from.
	databaseUserHost = "localhost"
)

// DatabasePage is the data of the page "database": the card of one database with Export and
// Import, the line of an export or import of it that runs or the card of how the last one ended,
// then its users with the button that creates one and the one that deletes the ticked ones.
type DatabasePage struct {
	Details    []Detail
	ExportPath string
	ImportPath string
	// IsRunning says an export or import of the database runs: the page says so and loads again.
	IsRunning bool
	// LastResult is the card of the last export or import of the database; no Lines: none.
	LastResult     BackupResultCard
	CreateUserPath string
	Users          Table
	Confirm        ConfirmDialog
}

func createDatabaseUserPath(database string) string {
	return databasePath(database) + "/users/create"
}

func databaseUserPasswordPath(database, user string) string {
	return databasePath(database) + "/users/" + user + "/password"
}

func deleteDatabaseUsersPath(database string) string {
	return databasePath(database) + "/users/delete"
}

// addDatabaseUserRoutes registers the pages.
//
//	GET       /user/databases/{database}                         the database and its users
//	GET POST  /user/databases/{database}/users/create            create a user
//	GET POST  /user/databases/{database}/users/{user}/password   a new password for a user
//	POST      /user/databases/{database}/users/delete            delete the ticked users
func (site *site) addDatabaseUserRoutes(mux *http.ServeMux) {
	one := databasesPage.Path + "/{database}"
	mux.Handle("GET "+one, site.at(accounts.LevelUser, site.showDatabase))
	mux.Handle("GET "+one+"/users/create", site.atDatabase(site.createDatabaseUserForm))
	mux.Handle("POST "+one+"/users/create", site.atDatabase(site.createDatabaseUser))
	mux.Handle("GET "+one+"/users/{user}/password", site.atDatabaseUser(site.databasePasswordForm))
	mux.Handle("POST "+one+"/users/{user}/password", site.atDatabaseUser(site.setDatabasePassword))
	mux.Handle("POST "+one+"/users/delete", site.atDatabase(site.deleteDatabaseUsers))
}

// What the Activity entries of the jobs are called, from the user's or the database's name.
func whatCreatesDatabaseUser(user string) string { return "Create database user " + user }
func whatChangesDatabasePassword(user string) string {
	return "Change password of database user " + user
}
func whatDeletesDatabaseUsers(database string) string { return "Delete database users of " + database }

// databaseHandler handles a request about one database of the session's account.
type databaseHandler func(w http.ResponseWriter, r *http.Request, actor accounts.Account, database databases.Database)

// atDatabase guards a route about one database: a session of User level, and in the address a
// database of its account.
func (site *site) atDatabase(handler databaseHandler) http.Handler {
	return site.at(accounts.LevelUser, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		named, err := site.databases.Named(r.Context(), actor, []string{r.PathValue("database")})
		if err != nil {
			answerServiceError(w, err)
			return
		}
		handler(w, r, actor, named[0])
	})
}

// databaseUserHandler handles a request about one finished user of a database of the session's
// account.
type databaseUserHandler func(w http.ResponseWriter, r *http.Request, actor accounts.Account, database, user string)

// atDatabaseUser guards a route about one user: a session of User level, and in the address a
// database of its account and a finished user of that database.
func (site *site) atDatabaseUser(handler databaseUserHandler) http.Handler {
	return site.at(accounts.LevelUser, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		database := r.PathValue("database")
		user, err := site.databases.FinishedUser(r.Context(), actor, database, r.PathValue("user"))
		if err != nil {
			answerServiceError(w, err)
			return
		}
		handler(w, r, actor, database, user.Name)
	})
}

func (site *site) showDatabase(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showDatabaseWith(w, r, actor, r.PathValue("database"), http.StatusOK, nil, Alert{})
}

// showDatabaseWith shows the page of a database. After a delete that was refused or failed,
// ticked holds the users that were ticked and message says what happened.
func (site *site) showDatabaseWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, name string, status int, ticked []string, message Alert) {
	database, err := site.databases.One(r.Context(), actor, name)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	users := Table{
		Label: "Users", Form: tickedRowsForm,
		Columns: []Column{{Title: "User"}, {Title: "Password"}},
	}
	for _, user := range database.Users {
		password := Cell{Text: "modify", Path: databaseUserPasswordPath(name, user.Name)}
		if user.NotFinished {
			password = Cell{Status: NotFinished}
		}
		users.Rows = append(users.Rows, Row{Key: user.Name, Ticked: slices.Contains(ticked, user.Name), Cells: []Cell{{Text: user.Name}, password}})
	}
	lastBackups, err := site.backups.LastBackups(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	job, isFound, err := site.backups.Job(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	isRunning, lastResult := databaseJobCard(job, isFound, name)
	if isRunning {
		w.Header().Set("Refresh", secondsBetweenReloads)
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "database", Page{
		Title:      name,
		Breadcrumb: []Link{UserLevel, databasesPage},
		Message:    message,
		Content: DatabasePage{
			Details: []Detail{
				{Term: "Engine", Value: Cell{Text: engineText(database.Version)}},
				{Term: "Size", Value: oneDatabaseSizeCell(database)},
				{Term: "Hostname", Value: Cell{Text: databaseUserHost}},
				{Term: "Database name", Value: Cell{Text: name}},
				{Term: "Last backup", Value: Cell{Text: lastBackupText(lastBackups, name)}},
			},
			ExportPath:     databaseExportPath(name),
			ImportPath:     databaseImportPath(name),
			IsRunning:      isRunning,
			LastResult:     lastResult,
			CreateUserPath: createDatabaseUserPath(name),
			Users:          users,
			Confirm: ConfirmDialog{
				ID: confirmDelete, Form: tickedRowsForm, PostsTo: deleteDatabaseUsersPath(name),
				Title:   "Delete the ticked database users?",
				Text:    "Programs that sign in with them stop working.",
				Confirm: "Delete selected",
			},
		},
	})
}

// engineText is the Engine of a database: MariaDB with the first two numbers of the version it
// reported ("MariaDB 11.8"), or MariaDB alone when it reported none.
func engineText(version string) string {
	if version == "" {
		return "MariaDB"
	}
	numbers := strings.SplitN(version, ".", 3)
	return "MariaDB " + strings.Join(numbers[:min(2, len(numbers))], ".")
}

// oneDatabaseSizeCell is the Size of the page of a database: as the list writes it, or the line
// that the database server did not answer.
func oneDatabaseSizeCell(database databases.OneDatabase) Cell {
	if !database.HasSizes && !database.NotFinished {
		return Cell{Text: sizesNotAnswered}
	}
	return databaseSizeCell(database.Listed, database.HasSizes)
}

// databaseUserBreadcrumb is the breadcrumb of the forms about the users of a database.
func databaseUserBreadcrumb(database string) []Link {
	return []Link{UserLevel, databasesPage, {Name: database, Path: databasePath(database)}}
}

func (site *site) showDatabaseUserForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, database, title string, form Form, message Alert) {
	showInFrame(w, r, status, actor, accounts.LevelUser, "one-form", Page{
		Title:      title,
		Breadcrumb: databaseUserBreadcrumb(database),
		Message:    message,
		Content:    form,
	})
}

// answerDatabaseUserRefusal answers a change of a database user that was not made: the form
// again, as it was sent without the password, with the reason under its field or above the
// form, or with failedTitle and the reason when the server did not do it.
func (site *site) answerDatabaseUserRefusal(w http.ResponseWriter, r *http.Request, actor accounts.Account, database, title, failedTitle string, form Form, err error) {
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		log.Printf("a change of a user of the database %s of %s failed: %v", database, actor.Username, err)
		message := Alert{Kind: Failure, Title: failedTitle, Text: failed.Reason}
		site.showDatabaseUserForm(w, r, actor, http.StatusInternalServerError, database, title, form, message)
		return
	}
	if fieldError := errorForForm(w, err); fieldError != nil {
		site.showDatabaseUserForm(w, r, actor, statusRefusedForm, database, title, form.withError(fieldError), Alert{})
	}
}

func databasePasswordField() Field {
	return Field{Kind: Password, Name: databases.FieldPassword, Label: "Username password", Required: true, Autocomplete: "new-password"}
}

func (site *site) createDatabaseUserForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, database databases.Database) {
	site.showDatabaseUserForm(w, r, actor, http.StatusOK, database.Name, createDatabaseUserTitle, newDatabaseUserForm(actor.Username, database.Name, ""), Alert{})
}

// newDatabaseUserForm is the form of 110: empty, or after a refused request the name that was
// typed. The password is never shown again.
func newDatabaseUserForm(username, database, typedUser string) Form {
	return Form{
		Action: createDatabaseUserPath(database), Submit: "Create", CancelPath: databasePath(database),
		Fields: []Field{
			{Kind: Text, Name: databases.FieldUser, Label: "Database username", Value: typedUser, Before: username + "_", Required: true, Autocomplete: "off"},
			databasePasswordField(),
		},
	}
}

func (site *site) createDatabaseUser(w http.ResponseWriter, r *http.Request, actor accounts.Account, database databases.Database) {
	typed := databases.TypedUser{User: r.PostFormValue(databases.FieldUser), Password: r.PostFormValue(databases.FieldPassword)}
	_, err := site.databases.CreateUser(r.Context(), actor, database.Name, typed, site.watchJobs(r, actor.Username, whatCreatesDatabaseUser))
	if err == nil {
		sendOnWithNotice(w, r, databasePath(database.Name), noticeDatabaseUserCreated)
		return
	}
	form := newDatabaseUserForm(actor.Username, database.Name, typed.User)
	site.answerDatabaseUserRefusal(w, r, actor, database.Name, createDatabaseUserTitle, "The database user could not be created", form, err)
}

func databasePasswordTitle(user string) string {
	return "Change password of " + user
}

// databasePasswordForm is the form that sets a new password for a user: 110's form without the
// name.
func databasePasswordForm(database, user string) Form {
	return Form{
		Action: databaseUserPasswordPath(database, user), Submit: "Save", CancelPath: databasePath(database),
		Fields: []Field{databasePasswordField()},
	}
}

func (site *site) databasePasswordForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, database, user string) {
	site.showDatabaseUserForm(w, r, actor, http.StatusOK, database, databasePasswordTitle(user), databasePasswordForm(database, user), Alert{})
}

func (site *site) setDatabasePassword(w http.ResponseWriter, r *http.Request, actor accounts.Account, database, user string) {
	password := r.PostFormValue(databases.FieldPassword)
	err := site.databases.SetPassword(r.Context(), actor, database, user, password, site.watchJobs(r, actor.Username, whatChangesDatabasePassword))
	if err == nil {
		sendOnWithNotice(w, r, databasePath(database), noticeDatabasePasswordChanged)
		return
	}
	site.answerDatabaseUserRefusal(w, r, actor, database, databasePasswordTitle(user), "The password could not be changed", databasePasswordForm(database, user), err)
}

func (site *site) deleteDatabaseUsers(w http.ResponseWriter, r *http.Request, actor accounts.Account, database databases.Database) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, databasePath(database.Name), http.StatusSeeOther)
		return
	}
	err := site.databases.DeleteUsers(r.Context(), actor, database.Name, ticked, site.watchJobs(r, actor.Username, whatDeletesDatabaseUsers))
	if err == nil {
		sendOnWithNotice(w, r, databasePath(database.Name), noticeDatabaseUsersDeleted)
		return
	}
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		log.Printf("a delete of users of the database %s of %s failed: %v", database.Name, actor.Username, err)
		message := Alert{Kind: Failure, Title: "The server did not do this", Text: failed.Reason}
		site.showDatabaseWith(w, r, actor, database.Name, http.StatusInternalServerError, ticked, message)
		return
	}
	if fieldError := errorForForm(w, err); fieldError != nil {
		site.showDatabaseWith(w, r, actor, database.Name, statusRefusedForm, ticked, refusalMessage(fieldError))
	}
}
