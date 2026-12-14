// Package ftp holds the FTP accounts of the domains, in SQLite, and the jobs that have the root
// service write them into the FTP server's account file. Every account also has the FTP
// account named after it, which has no row: the root service keeps its line alone.
//
// Where what is:
//
//	ftp.go       the tables, the service, the part of the root service it needs and the form fields
//	store.go     reading and writing the rows
//	limits.go    counting the FTP accounts against the limits of an account and of its reseller
//	accounts.go  what FTP accounts lists, creates, modifies and deletes
//	anonymous.go what Anonymous FTP settings shows and saves, and what the FTP server is sent
//	instep.go    what keeps the FTP server and the account file in step with the settings, the
//	             suspension of accounts and domains, and the start of the panel
//	removal.go   what goes when a domain or an account is deleted
//
// Every job runs under the one lock of sites. The passwords are in no table: the hash is only in
// the root service's file, so the rows and the lines of that file are kept in step one for one.
package ftp

import (
	"context"
	"database/sql"
	"io"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. An FTP account of a
// domain and the domain's anonymous FTP go with the domain's row. A row of anonymous_ftp means
// anonymous access is on.
const Schema = `
CREATE TABLE ftp_accounts (
	domain TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	local  TEXT NOT NULL,
	access TEXT NOT NULL,
	PRIMARY KEY (domain, local)
) STRICT;
CREATE TABLE anonymous_ftp (
	domain TEXT PRIMARY KEY REFERENCES domains (name) ON DELETE CASCADE,
	upload INTEGER NOT NULL
) STRICT;
`

// RootService is the part of the root service the FTP accounts need. Its errors are those of
// rootapi.Client: a *rootapi.RefusedError when the root service answered that it will not do
// this, anything else when no answer came.
type RootService interface {
	SetFTPAccount(ctx context.Context, fields rootapi.FTPAccountFields) ([]string, error)
	RemoveFTPAccounts(ctx context.Context, fields rootapi.FTPAccountsFields) ([]string, error)
	RemoveEmptyFolder(ctx context.Context, fields rootapi.PathFields) error
	MakeAnonymousFolders(ctx context.Context, fields rootapi.AnonymousFoldersFields) error
	ReadFile(ctx context.Context, fields rootapi.ReadFileFields) (rootapi.FileHeader, io.ReadCloser, error)
	WriteFile(ctx context.Context, fields rootapi.WriteFileFields, content io.Reader) error
	DeleteEntries(ctx context.Context, fields rootapi.EntriesFields) (rootapi.Outcome, error)
	WriteFTPServer(ctx context.Context, fields rootapi.FTPServerFields) ([]string, error)
	RemoveAllFTP(ctx context.Context, fields rootapi.DomainFields) ([]string, error)
	LockFTP(ctx context.Context, fields rootapi.LockFTPFields) ([]string, error)
	EndAccountProcesses(ctx context.Context, fields rootapi.UserFields) ([]string, error)
}

// The form fields of FTP accounts, as accounts.FieldError.Field carries them.
const (
	FieldLocal    = "local"
	FieldPassword = "password"
	FieldAccess   = "access"
	FieldWelcome  = "welcome"
)

// Service keeps the FTP accounts and the anonymous FTP of the domains. It reads the accounts and
// their creators from the account store, the domains, their subdomains and the lock from sites,
// the address of an account from the IP manager, and the Timeout and Max file upload size
// settings. It answers with the errors sites answers with: an *accounts.FieldError to show on
// the page, accounts.ErrNotAllowed, sites.ErrBusy, a *sites.FailedError, or anything else, which
// is a failure of the panel.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	sites       *sites.Service
	addresses   *ips.Service
	settings    *settings.Store
	rootService RootService
}

// New works on a database that holds the tables of Schema beside those of sites.
func New(database *sql.DB, accountStore *accounts.Store, domains *sites.Service, addresses *ips.Service, settingsStore *settings.Store, rootService RootService) *Service {
	return &Service{database: database, accounts: accountStore, sites: domains, addresses: addresses, settings: settingsStore, rootService: rootService}
}
