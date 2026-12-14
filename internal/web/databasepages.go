package web

import (
	"cmp"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/databases"
	"serverpanel/internal/files"
	"serverpanel/internal/sites"
)

// This file holds MySQL databases of User level (107) with its typed confirmation, and Create new
// database (108). The Last backup of each database is the backups' (databasejobs.go). The databases are those of the session's account; a reseller or an admin works
// on a user's databases by signing in as it. The forms take only what follows the account's
// prefix, which the panel puts in front.

var databasesPage = Link{Name: "MySQL databases", Path: "/user/databases"}

const (
	createDatabaseTitle = "Create new database"
	createDatabasePath  = "/user/databases/create"
	deleteDatabasesPath = "/user/databases/delete"

	// sizesNotAnswered is the line under a list whose sizes did not come in time.
	sizesNotAnswered = "The database server did not answer."
)

// databasePath is the page of one database (109). Every database name holds a "_", so it is never
// "create" or "delete".
func databasePath(database string) string {
	return databasesPage.Path + "/" + database
}

// addDatabaseRoutes registers the pages.
//
//	GET       /user/databases           the account's databases
//	GET POST  /user/databases/create    create one with its first user
//	POST      /user/databases/delete    delete the ticked ones, after the typed word
func (site *site) addDatabaseRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+databasesPage.Path, site.at(accounts.LevelUser, site.showDatabases))
	mux.Handle("GET "+createDatabasePath, site.at(accounts.LevelUser, site.createDatabaseForm))
	mux.Handle("POST "+createDatabasePath, site.at(accounts.LevelUser, site.createDatabase))
	mux.Handle("POST "+deleteDatabasesPath, site.at(accounts.LevelUser, site.deleteDatabases))
}

// What the Activity entries of the jobs are called, from the database's name.
func whatCreatesDatabase(database string) string { return "Create database " + database }
func whatDeletesDatabase(database string) string { return "Delete database " + database }

// prefixLine is the line under the title of 107.
func prefixLine(username string) string {
	return "Database and user names start with the account name: " + username + "_"
}

func (site *site) showDatabases(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showDatabasesWith(w, r, actor, http.StatusOK, nil, Alert{}, TypedConfirm{})
}

// showDatabasesWith shows the list. After a request that was refused or failed, ticked holds the
// rows that were ticked and message says what happened. In answer to "Delete selected", ticked
// holds the rows to delete and asking is the question about them.
func (site *site) showDatabasesWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert, asking TypedConfirm) {
	listing, err := site.databases.List(r.Context(), actor)
	if err != nil {
		fail(w, err)
		return
	}
	lastBackups, err := site.backups.LastBackups(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	list := databasesList(listing.HasSizes, lastBackups)
	shown := list.show(list.query(r), listing.Databases)
	table := Table{Label: databasesPage.Name, Form: tickedRowsForm, Columns: shown.Columns}
	for _, database := range shown.Items {
		table.Rows = append(table.Rows, Row{Key: database.Name, Ticked: slices.Contains(ticked, database.Name), Cells: list.cells(database)})
	}
	toolbar := Toolbar{
		Form: tickedRowsForm,
		Buttons: []ToolbarButton{
			{Label: createDatabaseTitle, Path: createDatabasePath},
			{Label: "Delete selected", PostsTo: deleteDatabasesPath},
		},
		Paging: shown.Paging,
	}
	content := TickedList{Toolbar: toolbar, Table: table, Asking: asking}
	if !listing.HasSizes {
		content.Below = sizesNotAnswered
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "ticked-list", Page{
		Title:       databasesPage.Name,
		Description: prefixLine(actor.Username),
		Breadcrumb:  []Link{UserLevel},
		Message:     message,
		Content:     content,
	})
}

func databasesList(hasSizes bool, lastBackups map[string]time.Time) list[databases.Listed] {
	return list[databases.Listed]{
		Path:     databasesPage.Path,
		SearchIn: func(database databases.Listed) string { return database.Name },
		Columns: []listColumn[databases.Listed]{
			{Key: "database", Title: "Database", Cell: func(database databases.Listed) Cell {
				if database.NotFinished {
					return Cell{Text: database.Name}
				}
				return Cell{Text: database.Name, Path: databasePath(database.Name)}
			}},
			{
				Key: "users", Title: "Number of users",
				Cell:    func(database databases.Listed) Cell { return Cell{Text: strconv.Itoa(database.Users)} },
				Compare: func(a, b databases.Listed) int { return cmp.Compare(a.Users, b.Users) },
			},
			{
				Key: "size", Title: "Size",
				Cell:    func(database databases.Listed) Cell { return databaseSizeCell(database, hasSizes) },
				Compare: func(a, b databases.Listed) int { return cmp.Compare(a.Bytes, b.Bytes) },
			},
			{
				Key: "backup", Title: "Last backup",
				Cell: func(database databases.Listed) Cell { return Cell{Text: lastBackupText(lastBackups, database.Name)} },
				Compare: func(a, b databases.Listed) int {
					return lastBackups[a.Name].Compare(lastBackups[b.Name])
				},
			},
		},
	}
}

// databaseSizeCell is the Size of a database: what MariaDB reports for its tables, or the label of one
// that is not finished or that MariaDB does not have; empty when the server did not answer.
func databaseSizeCell(database databases.Listed, hasSizes bool) Cell {
	switch {
	case database.NotFinished:
		return Cell{Status: NotFinished}
	case !hasSizes:
		return Cell{}
	case database.IsMissing:
		return Cell{Status: Missing}
	}
	return Cell{Text: databaseSizeText(database.Bytes, database.Tables)}
}

// databaseSizeText writes a database's size as a file's is written, with its tables: "184 MB in 14
// tables".
func databaseSizeText(bytes, tables int64) string {
	return files.SizeText(bytes) + " in " + counted(int(tables), "table")
}

func (site *site) createDatabaseForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showCreateDatabaseForm(w, r, actor, http.StatusOK, newDatabaseForm(actor.Username, databases.Typed{}), Alert{})
}

// newDatabaseForm is the form of 108: empty, or after a refused request the names that were
// typed. The password is never shown again.
func newDatabaseForm(username string, typed databases.Typed) Form {
	prefix := username + "_"
	return Form{
		Action: createDatabasePath, Submit: "Create", CancelPath: databasesPage.Path,
		Fields: []Field{
			{Kind: Text, Name: databases.FieldName, Label: "Database name", Value: typed.Name, Before: prefix, Required: true, Autocomplete: "off"},
			{Kind: Text, Name: databases.FieldUser, Label: "Database username", Value: typed.User, Before: prefix, Required: true, Autocomplete: "off", Help: "May be the same as the database name."},
			{Kind: Password, Name: databases.FieldPassword, Label: "Username password", Required: true, Autocomplete: "new-password", Help: "Not the password of the panel."},
		},
	}
}

func (site *site) showCreateDatabaseForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, form Form, message Alert) {
	showInFrame(w, r, status, actor, accounts.LevelUser, "one-form", Page{
		Title:      createDatabaseTitle,
		Breadcrumb: []Link{UserLevel, databasesPage},
		Message:    message,
		Content:    form,
	})
}

func (site *site) createDatabase(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := databases.Typed{
		Name: r.PostFormValue(databases.FieldName), User: r.PostFormValue(databases.FieldUser), Password: r.PostFormValue(databases.FieldPassword),
	}
	database, err := site.databases.Create(r.Context(), actor, typed, site.watchJobs(r, actor.Username, whatCreatesDatabase))
	if err == nil {
		sendOnWithNotice(w, r, databasePath(database), noticeDatabaseCreated)
		return
	}
	form := newDatabaseForm(actor.Username, typed)
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		log.Printf("a database of %s was not created: %v", actor.Username, err)
		message := Alert{Kind: Failure, Title: "The database could not be created", Text: failed.Reason}
		site.showCreateDatabaseForm(w, r, actor, http.StatusInternalServerError, form, message)
		return
	}
	if fieldError := errorForForm(w, err); fieldError != nil {
		site.showCreateDatabaseForm(w, r, actor, statusRefusedForm, form.withError(fieldError), Alert{})
	}
}

// deleteDatabases answers "Delete selected" with the question about the ticked rows, and deletes
// them when the request carries the word the question asks for.
func (site *site) deleteDatabases(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, databasesPage.Path, http.StatusSeeOther)
		return
	}
	going, err := site.databases.Named(r.Context(), actor, ticked)
	if err != nil {
		site.answerDatabasesRefusal(w, r, actor, ticked, err)
		return
	}
	isConfirmed, question, status := deleteDatabasesQuestion(going).answeredBy(r)
	if !isConfirmed {
		site.showDatabasesWith(w, r, actor, status, ticked, Alert{}, question)
		return
	}
	err = site.databases.Delete(r.Context(), actor, ticked, site.watchJobs(r, actor.Username, whatDeletesDatabase))
	if err != nil {
		site.answerDatabasesRefusal(w, r, actor, ticked, err)
		return
	}
	sendOnWithNotice(w, r, databasesPage.Path, noticeDatabasesDeleted)
}

// answerDatabasesRefusal answers a delete that was not done: the list again with the ticked rows
// and the reason, or a refusal or failure of its own.
func (site *site) answerDatabasesRefusal(w http.ResponseWriter, r *http.Request, actor accounts.Account, ticked []string, err error) {
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		log.Printf("a delete of databases of %s failed: %v", actor.Username, err)
		message := Alert{Kind: Failure, Title: "The server did not do this", Text: failed.Reason}
		site.showDatabasesWith(w, r, actor, http.StatusInternalServerError, ticked, message, TypedConfirm{})
		return
	}
	if fieldError := errorForForm(w, err); fieldError != nil {
		site.showDatabasesWith(w, r, actor, statusRefusedForm, ticked, refusalMessage(fieldError), TypedConfirm{})
	}
}

// deleteDatabasesQuestion is the question asked before these databases are deleted.
func deleteDatabasesQuestion(going []databases.Database) TypedConfirm {
	names := make([]string, len(going))
	users := 0
	for position, database := range going {
		names[position] = database.Name
		users += database.Users
	}
	question := TypedConfirm{
		Title:    "Delete database " + names[0] + "?",
		Text:     "Deletes the database, its " + counted(users, "user") + " and everything stored in it. This cannot be undone.",
		Word:     accounts.ConfirmationWord(names),
		Confirm:  "Delete database",
		PostsTo:  deleteDatabasesPath,
		Ticked:   names,
		ListPath: databasesPage.Path,
	}
	if len(names) > 1 {
		question.Title = "Delete " + counted(len(names), "database") + "?"
		question.Text = "Deletes the " + counted(len(names), "database") + ", their " + counted(users, "user") + " and everything stored in them. This cannot be undone."
		question.Confirm += "s"
	}
	return question
}
