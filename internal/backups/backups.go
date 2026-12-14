// Package backups holds an account's backups as panel-web runs them (111): who may make one, the
// manifest, the long job that writes the file, the export and the import of a database (109), the
// moment each database was last backed up, and the row that says how the account's last long job
// went. A long job runs in the background on a connection of its own to the root service; one
// runs per account at a time.
//
// It imports none of the packages that keep what a backup holds: cmd/panel-web hands in a Reader
// filled with their functions.
//
// Where what is:
//
//	backups.go   the table, the service, what it needs of the root service and of the others
//	allowed.go   who may back up: the two settings of 023
//	create.go    Create backup: the manifest and the start of the job
//	run.go       the job in the background, its end, and the start of the panel
//	store.go     reading and writing the row
//	sentences.go what the page says of the last job
//	restore.go   Restore selected items: the long job of a restore and its four steps
//	settings.go  the restore of settings, row by row through Settings
//	restorelines.go what the page says of a restore
//	databasejobs.go Export and Import of one database
//	lastbackup.go   when each database was last backed up
package backups

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/steps"
)

// Schema holds the table of this package, for accounts.UpgradeSchemaTo: per account its last long
// job, which goes with the account. result is the JSON of a Result.
const Schema = `
CREATE TABLE account_jobs (
	username TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	kind     TEXT NOT NULL CHECK (kind IN ('backup', 'restore', 'export', 'import')),
	state    TEXT NOT NULL CHECK (state IN ('running', 'done', 'failed', 'stopped')),
	started  INTEGER NOT NULL,
	ended    INTEGER NOT NULL,
	file     TEXT NOT NULL,
	result   TEXT NOT NULL
) STRICT;
`

// RootService is the part of the root service the backups need. Its errors are those of
// rootapi.Client: a *rootapi.RefusedError when the root service answered, anything else when it
// did not.
type RootService interface {
	StartCreateBackup(ctx context.Context, fields rootapi.CreateBackupFields) (BackupRun, error)
	ReadBackupManifest(ctx context.Context, fields rootapi.BackupFileFields) ([]byte, error)
	StartRestoreBackup(ctx context.Context, fields rootapi.RestoreBackupFields) (RestoreRun, error)
	CloseDatabaseDoors(ctx context.Context, fields rootapi.UserFields) ([]string, error)
	StartExportDatabase(ctx context.Context, fields rootapi.DatabaseJobFields) (DatabaseJobRun, error)
	StartImportDatabase(ctx context.Context, fields rootapi.DatabaseJobFields) (DatabaseJobRun, error)
}

// BackupRun is a backup the root service took.
type BackupRun interface {
	FinishBackup(ctx context.Context, manifest []byte, onProgress func(rootapi.BackupProgress) error) (rootapi.BackupResult, []string, error)
}

// RestoreRun is a restore the root service took.
type RestoreRun interface {
	FinishRestore(ctx context.Context, onProgress func(rootapi.BackupProgress) error) (rootapi.RestoreResult, []string, error)
}

// DatabaseJobRun is an export or an import the root service took.
type DatabaseJobRun interface {
	FinishDatabaseJob(ctx context.Context, onProgress func(rootapi.BackupProgress) error) (rootapi.DatabaseJobResult, []string, error)
}

// RootServiceOf is the root service as rootapi.Client reaches it.
func RootServiceOf(client rootapi.Client) RootService {
	return rootClient{client: client}
}

type rootClient struct {
	client rootapi.Client
}

func (root rootClient) StartCreateBackup(ctx context.Context, fields rootapi.CreateBackupFields) (BackupRun, error) {
	run, err := root.client.StartCreateBackup(ctx, fields)
	if err != nil {
		return nil, err
	}
	return run, nil
}

func (root rootClient) ReadBackupManifest(ctx context.Context, fields rootapi.BackupFileFields) ([]byte, error) {
	return root.client.ReadBackupManifest(ctx, fields)
}

func (root rootClient) StartRestoreBackup(ctx context.Context, fields rootapi.RestoreBackupFields) (RestoreRun, error) {
	run, err := root.client.StartRestoreBackup(ctx, fields)
	if err != nil {
		return nil, err
	}
	return run, nil
}

func (root rootClient) CloseDatabaseDoors(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	return root.client.CloseDatabaseDoors(ctx, fields)
}

func (root rootClient) StartExportDatabase(ctx context.Context, fields rootapi.DatabaseJobFields) (DatabaseJobRun, error) {
	run, err := root.client.StartExportDatabase(ctx, fields)
	if err != nil {
		return nil, err
	}
	return run, nil
}

func (root rootClient) StartImportDatabase(ctx context.Context, fields rootapi.DatabaseJobFields) (DatabaseJobRun, error) {
	run, err := root.client.StartImportDatabase(ctx, fields)
	if err != nil {
		return nil, err
	}
	return run, nil
}

// Reader reads what a backup holds of an account from the packages that keep it.
type Reader interface {
	// Domains are the account's finished domains by name, and those whose certificate was pasted.
	Domains(ctx context.Context, username string) (domains, pasted []string, err error)
	// Databases are the account's databases by name, each with the names of its users by name.
	Databases(ctx context.Context, username string) ([]backupfile.Database, error)
	// Rows fills the members of the manifest's ticked parts that are made of rows, for its
	// username and domains.
	Rows(ctx context.Context, manifest *backupfile.Manifest) error
}

// Watcher follows a long job as its Activity entry, says whether an admin asked it to stop while
// a step runs, and ends the entry as stopped when the job ended for it.
type Watcher interface {
	steps.Watcher
	IsStopAsked(ctx context.Context) bool
	EndStopped(ctx context.Context)
}

// Kind is what a long job does.
type Kind string

const (
	KindBackup  Kind = "backup"
	KindRestore Kind = "restore"
	KindExport  Kind = "export"
	KindImport  Kind = "import"
)

// State is how far a long job is.
type State string

const (
	Running State = "running"
	Done    State = "done"
	Failed  State = "failed"
	Stopped State = "stopped"
)

// Job is the last long job of an account, as its row holds it.
type Job struct {
	Kind    Kind
	State   State
	Started time.Time
	Ended   time.Time
	// File is the backup or export the job wrote, once it wrote one, the backup a restore read,
	// or the file of the home an import read.
	File   string
	Result Result
}

// Result is what a job did: what the root service answered for a backup, what a restore did as
// far as it came, the database an export or an import was about with the export's file, and the
// sentence of why the job did not end well.
type Result struct {
	Backup   rootapi.BackupResult      `json:"backup,omitzero"`
	Restore  RestoreSummary            `json:"restore,omitzero"`
	Database string                    `json:"database,omitzero"`
	Export   rootapi.DatabaseJobResult `json:"export,omitzero"`
	Problem  string                    `json:"problem,omitzero"`
}

var (
	// ErrBusy refuses a long job while another of the account runs, or the server's room is full.
	ErrBusy = errors.New("Another backup, restore or deployment is running. Try again in a moment.")
	// ErrResellersNotAllowed refuses every backup route to a reseller acting as one of its users
	// while 023 does not let resellers back up their users.
	ErrResellersNotAllowed = errors.New("The administrator does not let resellers back up or restore their users.")
	// ErrBackupsOff refuses Create backup to a user while 023's threshold is 0.
	ErrBackupsOff = errors.New("The administrator has turned backups by users off.")
	// ErrManifestTooLarge refuses a backup whose manifest would be over its cap.
	ErrManifestTooLarge = errors.New("The account has more settings than one backup holds.")
)

// FieldParts is the form field of the ticked parts, as accounts.FieldError.Field carries it.
const FieldParts = "parts"

// doorRetry is how long a job whose answer never came waits before it asks again that the doors
// of the account be closed.
const doorRetry = 60 * time.Second

// Service runs the backups of the accounts. It answers with an *accounts.FieldError to show on
// the page, ErrBusy, ErrResellersNotAllowed, ErrBackupsOff, ErrManifestTooLarge, or anything else,
// which is a failure of the panel.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	settings    *settings.Store
	rootService RootService
	reader      Reader
	now         func() time.Time
	// diskBytes is the disk space of an account as the last count found it.
	diskBytes func(ctx context.Context, username string) (int64, error)
	// doorRetry stands in for the constant in the tests.
	doorRetry time.Duration

	// jobs is held while a long job is checked against the row and started.
	jobs sync.Mutex
	// running counts the jobs whose end is not stored yet.
	running sync.WaitGroup
}

// New works on a database that holds the table of Schema beside those of accounts. now is the
// clock of the rows and of the manifest.
func New(database *sql.DB, accountStore *accounts.Store, settingsStore *settings.Store, rootService RootService, reader Reader, now func() time.Time) *Service {
	return &Service{
		database: database, accounts: accountStore, settings: settingsStore, rootService: rootService, reader: reader, now: now,
		doorRetry: doorRetry,
	}
}

// CallToReadDiskSpace gives the service the count of disk space that the threshold of 023 reads.
// It is called once, before the first request: the count is made after the backups are.
func (service *Service) CallToReadDiskSpace(diskBytes func(ctx context.Context, username string) (int64, error)) {
	service.diskBytes = diskBytes
}

// Wait returns when every long job that was started has its end stored.
func (service *Service) Wait() {
	service.running.Wait()
}
