// Package databases holds the MySQL databases of the accounts and their users, in SQLite, and the
// jobs that have the root service make and remove them in MariaDB. A row names what the panel
// made; the passwords and their hashes are in no table, only in MariaDB.
//
// Where what is:
//
//	databases.go    the tables, the service, the part of the root service it needs and the form fields
//	store.go        reading and writing the rows
//	job.go          how a job of this package runs, and the sentence for each code of the root service
//	create.go       what Create new database (108) does
//	limits.go       counting the databases against the limits of an account and of its reseller
//	delete.go       the ticked databases of MySQL databases (107), and deleting them
//	list.go         what MySQL databases and the page of one database (109) list
//	users.go        the users of a database, and what Create new database user (110) does
//	password.go     a new password for a database user
//	deleteusers.go  the ticked users of one database (109), and deleting them
//	sizes.go        the sizes MariaDB reports, kept per account, with one read per account at a time
//	instep.go       locking the database users of a kept-out account, and the start of the panel
//	removal.go      the databases of an account that is being deleted, and the look before it
//	serverstatus.go MariaDB's own figures, its statements and sizes, and the stop of a statement
//
// Every job runs under the one lock of sites.
package databases

import (
	"context"
	"database/sql"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. The databases of an
// account go through the delete steps before the account does, so its row is not removed under
// them. A user belongs to one database and goes with it.
const Schema = `
CREATE TABLE databases (
	name         TEXT PRIMARY KEY,
	username     TEXT NOT NULL REFERENCES accounts (username),
	not_finished INTEGER NOT NULL
) STRICT;
CREATE TABLE database_users (
	name         TEXT PRIMARY KEY,
	database     TEXT NOT NULL REFERENCES databases (name) ON DELETE CASCADE,
	not_finished INTEGER NOT NULL
) STRICT;
`

// RootService is the part of the root service the databases need. Its errors are those of
// rootapi.Client: a *rootapi.RefusedError whose Reason is a code when the root service answered
// that it did not do this, anything else when no answer came.
type RootService interface {
	CreateDatabase(ctx context.Context, fields rootapi.DatabaseUserFields) ([]string, error)
	CreateDatabaseUser(ctx context.Context, fields rootapi.DatabaseUserFields) ([]string, error)
	SetDatabasePassword(ctx context.Context, fields rootapi.DatabasePasswordFields) ([]string, error)
	RemoveDatabaseUsers(ctx context.Context, fields rootapi.DatabaseUsersFields) ([]string, error)
	RemoveDatabase(ctx context.Context, fields rootapi.RemoveDatabaseFields) ([]string, error)
	LockDatabaseUsers(ctx context.Context, fields rootapi.LockDatabaseUsersFields) ([]string, error)
	ReadDatabases(ctx context.Context, fields rootapi.DatabasesFields) (rootapi.DatabaseSizes, error)
	CheckDatabaseLeftovers(ctx context.Context, fields rootapi.DatabaseLeftoversFields) ([]string, error)
	CloseDatabaseDoors(ctx context.Context, fields rootapi.UserFields) ([]string, error)
	ReadDatabaseStatus(ctx context.Context, fields rootapi.DatabaseStatusFields) (rootapi.DatabaseStatus, error)
	StopDatabaseQuery(ctx context.Context, fields rootapi.StopDatabaseQueryFields) ([]string, error)
}

// The form fields of the database pages, as accounts.FieldError.Field carries them. Each name
// field takes only the part of the name after the account's prefix.
const (
	FieldName     = "name"
	FieldUser     = "user"
	FieldPassword = "password"
)

// Service keeps the databases of the accounts and their users. It reads the accounts and their
// creators from the account store and borrows the lock of sites. It answers with the errors sites
// answers with: an *accounts.FieldError to show on the page, accounts.ErrNotAllowed, sites.ErrBusy,
// a *sites.FailedError, or anything else, which is a failure of the panel.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	sites       *sites.Service
	rootService RootService
	sizes       *keptSizes
	server      serverReads
	now         func() time.Time
}

// New works on a database that holds the tables of Schema beside those of accounts. now is the
// clock the kept sizes age by.
func New(database *sql.DB, accountStore *accounts.Store, domains *sites.Service, rootService RootService, now func() time.Time) *Service {
	return &Service{
		database: database, accounts: accountStore, sites: domains, rootService: rootService,
		sizes: newKeptSizes(rootService, now), now: now,
	}
}
