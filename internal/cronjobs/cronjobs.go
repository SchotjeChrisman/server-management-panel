// Package cronjobs holds the cron jobs of the accounts, in SQLite, and has the root service write
// each account's crontab whole from its rows: after an add and a delete on Cron jobs (135), when
// the account is kept out or let in again, before it is deleted, and at the start of the panel.
// cron runs the jobs as the account's system user.
//
// Where what is:
//
//	cronjobs.go  the table, the service, the part of the root service it needs and the form fields
//	store.go     reading and writing the rows
//	change.go    adding a job and deleting the ticked ones
//	instep.go    the crontab of an account kept out or let in, deleted, and the start of the panel
//
// Every change runs under the one lock of this package, for all accounts: the rows are read, the
// cap and the double checked, the crontab written and the change stored, so two adds at one
// moment cannot each write a file without the other's job.
package cronjobs

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/cronrules"
	"serverpanel/internal/rootapi"
)

// Schema holds the table of this package, for accounts.UpgradeSchemaTo. The jobs of an account go
// with its row; its crontab is removed before that.
const Schema = `
CREATE TABLE cron_jobs (
	number   INTEGER PRIMARY KEY,
	username TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	minute   TEXT NOT NULL,
	hour     TEXT NOT NULL,
	day      TEXT NOT NULL,
	month    TEXT NOT NULL,
	weekday  TEXT NOT NULL,
	command  TEXT NOT NULL,
	added    INTEGER NOT NULL
) STRICT;
CREATE INDEX cron_jobs_by_username ON cron_jobs (username);
`

// RootService is the part of the root service the cron jobs need. Its errors are those of
// rootapi.Client: a *rootapi.RefusedError whose Reason is a code when the root service answered
// that it did not do this, anything else when no answer came.
type RootService interface {
	WriteCrontab(ctx context.Context, fields rootapi.CrontabFields) ([]string, error)
	RemoveCrontab(ctx context.Context, fields rootapi.UserFields) ([]string, error)
}

// The form fields of Cron jobs, as accounts.FieldError.Field carries them.
const (
	FieldMinute  = "minute"
	FieldHour    = "hour"
	FieldDay     = "day"
	FieldMonth   = "month"
	FieldWeekday = "weekday"
	FieldCommand = "command"
)

// Job is a cron job of an account as its row holds it.
type Job struct {
	Number int64
	cronrules.Job
}

// Service keeps the cron jobs of the accounts. It reads the accounts and their creators from the
// account store. It answers with an *accounts.FieldError to show on the page,
// accounts.ErrNotAllowed, a *sites.FailedError, or anything else, which is a failure of the panel.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	rootService RootService
	now         func() time.Time

	// changes is held by every change of the rows and of a crontab.
	changes sync.Mutex
}

// New works on a database that holds the table of Schema beside those of accounts. now is the
// clock a new row's moment is read from.
func New(database *sql.DB, accountStore *accounts.Store, rootService RootService, now func() time.Time) *Service {
	return &Service{database: database, accounts: accountStore, rootService: rootService, now: now}
}

// alone runs a change under the lock. The context it hands on does not end with the browser's
// request: a crontab that is written has its rows stored.
func (service *Service) alone(ctx context.Context, change func(ctx context.Context) error) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	return change(context.WithoutCancel(ctx))
}
