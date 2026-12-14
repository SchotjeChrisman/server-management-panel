// Package serverbackups holds the backups of the server in SQLite: the places they are sent to,
// Backup storage (038), and the runs that back up every account, their schedule and what is kept
// of them, Backups (032). "This server" is storage 1, always there and without fields; every other
// storage is an SFTP server the panel signs in to with a key of its own, which the root service
// makes and keeps. Every change of the rows runs under the one lock of this package, so two adds
// at one moment cannot take one number, a check cannot store the status of a storage that an edit
// changed meanwhile, and a storage cannot be deleted while a run is started that names it.
//
// Where what is:
//
//	serverbackups.go  the tables, the service, what it needs of the root service and the accounts
//	storages.go       a storage and its rules; storagechanges.go and storagecheck.go change them
//	runs.go           a run as its row holds it, and the start of the panel
//	runner.go         a run in the background: every account, the sends, the busy ones asked again
//	rundelete.go      the delete of a run, here and at its storage
//	schedule.go       the schedule and whether a run is due
//	keep.go           which scheduled runs are kept
package serverbackups

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backups"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// Schema holds the tables of this package with storage 1, for accounts.UpgradeSchemaTo. Moments
// are in UnixNano. Of a storage, checked is the moment of the last check, 0 before the first,
// and reachable what it found. Of a run, ended is 0 while it runs, the sums are those of the
// files it made, and entry is its Activity entry, 0 without one. A run's file lies at the storage
// its row names once it was sent, else on this server, storage 1; the account it is of may be
// gone, and the file stays until its run goes.
const Schema = `
CREATE TABLE backup_storages (
	number     INTEGER PRIMARY KEY,
	name       TEXT NOT NULL UNIQUE,
	kind       TEXT NOT NULL CHECK (kind IN ('server', 'sftp')),
	host       TEXT NOT NULL,
	port       INTEGER NOT NULL,
	user       TEXT NOT NULL,
	folder     TEXT NOT NULL,
	key_lines  TEXT NOT NULL,
	public_key TEXT NOT NULL,
	reachable  INTEGER NOT NULL,
	checked    INTEGER NOT NULL
) STRICT;
INSERT INTO backup_storages VALUES (1, 'This server', 'server', '', 0, '', '', '', '', 0, 0);

CREATE TABLE backup_runs (
	number     INTEGER PRIMARY KEY,
	run        TEXT NOT NULL UNIQUE,
	scheduled  INTEGER NOT NULL CHECK (scheduled IN (0, 1)),
	started    INTEGER NOT NULL,
	ended      INTEGER NOT NULL,
	started_by TEXT NOT NULL,
	storage    INTEGER NOT NULL REFERENCES backup_storages (number),
	state      TEXT NOT NULL CHECK (state IN ('running', 'complete', 'failed', 'stopped')),
	domains    INTEGER NOT NULL,
	databases  INTEGER NOT NULL,
	bytes      INTEGER NOT NULL,
	entry      INTEGER NOT NULL
) STRICT;

CREATE TABLE backup_run_files (
	run      INTEGER NOT NULL REFERENCES backup_runs (number) ON DELETE CASCADE,
	username TEXT NOT NULL,
	bytes    INTEGER NOT NULL,
	storage  INTEGER NOT NULL REFERENCES backup_storages (number),
	PRIMARY KEY (run, username)
) STRICT;
`

// RootService is the part of the root service the storages and the runs need. Its errors are
// those of rootapi.Client.
type RootService interface {
	MakeStorageKey(ctx context.Context, fields rootapi.StorageKeyFields) (rootapi.DeployKey, []string, error)
	RemoveStorageKey(ctx context.Context, fields rootapi.StorageNumberFields) ([]string, error)
	CheckStorage(ctx context.Context, fields rootapi.StorageFields) ([]string, error)
	SendBackup(ctx context.Context, fields rootapi.SendBackupFields) ([]string, error)
	RemoveStored(ctx context.Context, fields rootapi.RemoveStoredFields) ([]string, error)
	RemoveRun(ctx context.Context, fields rootapi.RunFields) ([]string, error)
}

// AccountBackups writes the backup of one account into a run; package backups does.
type AccountBackups interface {
	BackUpForRun(ctx context.Context, username, run string, isStopAsked func() bool) (backups.RunBackup, error)
}

// Watcher follows a run as its Activity entry, says whether an admin asked it to stop, ends the
// entry as stopped, and names the entry once it was begun, 0 without one.
type Watcher interface {
	backups.Watcher
	Entry() int64
}

// ErrBusy refuses a check while another transfer runs, such as a run's send.
var ErrBusy = errors.New("Another backup, restore or deployment is running. Try again in a moment.")

// Service keeps the storages and runs the server's backups. It answers with an
// *accounts.FieldError or a *settings.FieldError to show on the page, accounts.ErrNotAllowed,
// ErrBusy, ErrRunRuns, a *sites.FailedError, or anything else, which is a failure of the panel.
type Service struct {
	database       *sql.DB
	accounts       *accounts.Store
	settings       *settings.Store
	rootService    RootService
	accountBackups AccountBackups
	now            func() time.Time
	// busyPause and sendBusyPause stand in for the constants in the tests.
	busyPause     time.Duration
	sendBusyPause time.Duration

	// changes is held by every change of the rows, by every check, and while a run is started.
	changes sync.Mutex
	// running counts the runs whose end is not stored yet.
	running sync.WaitGroup
}

// New works on a database that holds the tables of Schema beside those of accounts and settings.
// now is the clock of a check's moment and of the runs; the schedule reads it in the server's
// time zone.
func New(database *sql.DB, accountStore *accounts.Store, settingsStore *settings.Store, rootService RootService, accountBackups AccountBackups, now func() time.Time) *Service {
	return &Service{
		database: database, accounts: accountStore, settings: settingsStore, rootService: rootService, accountBackups: accountBackups, now: now,
		busyPause: busyPause, sendBusyPause: sendBusyPause,
	}
}

// Wait returns when every run that was started has its end stored.
func (service *Service) Wait() {
	service.running.Wait()
}

// alone runs a change under the lock. The context it hands on does not end with the browser's
// request: what the root service did is stored.
func (service *Service) alone(ctx context.Context, change func(ctx context.Context) error) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	return change(context.WithoutCancel(ctx))
}
