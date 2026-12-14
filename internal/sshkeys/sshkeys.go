// Package sshkeys holds the SSH keys the panel gives root and the accounts (030), whether an
// account has shell access, and the lock of a kept-out account's system user. The root service
// writes the key files and the panel's part of the SSH server's configuration from what this
// package sends, each key parsed anew, so nothing an admin types reaches a file as it was typed.
//
// Where what is:
//
//	sshkeys.go  the table, the service, the part of the root service it needs and the lock
//	keys.go     adding and deleting keys, and the steps that write a login's key file
//	access.go   shell access, the lock of a kept-out account, what follows a change of an
//	            account, and the start of the panel
//	server.go   the switch of password logins and what SSH keys shows
//
// Every write runs under the one lock of this package: the rows are read, a login's whole key
// list is sent, and only then is the change stored, so the rows say what the key files hold.
package sshkeys

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// Schema holds the table of this package, for accounts.UpgradeSchemaTo. A key's login is
// RootLogin or a username; it refers to no account, and the account's delete step clears its
// rows. key is the decoded key, added in seconds since 1970.
const Schema = `
CREATE TABLE ssh_keys (
	number      INTEGER PRIMARY KEY AUTOINCREMENT,
	login       TEXT NOT NULL,
	name        TEXT NOT NULL,
	type        TEXT NOT NULL,
	key         BLOB NOT NULL,
	fingerprint TEXT NOT NULL,
	added       INTEGER NOT NULL,
	UNIQUE (login, fingerprint)
) STRICT;
`

// RootLogin is the login of the keys the panel gives root.
const RootLogin = "root"

// RootService is the part of the root service the SSH keys need. Its errors are those of
// rootapi.Client.
type RootService interface {
	ReadSSH(ctx context.Context) (rootapi.SSHServer, error)
	WriteSSHServer(ctx context.Context, fields rootapi.SSHServerFields) ([]string, error)
	WriteRootKeys(ctx context.Context, fields rootapi.RootKeysFields) ([]string, error)
	WriteAccountSSH(ctx context.Context, fields rootapi.AccountSSHFields) ([]string, error)
	LockSystemUser(ctx context.Context, fields rootapi.LockSystemUserFields) ([]string, error)
}

// Service keeps the SSH keys and the shell access of the accounts. It answers with an
// *accounts.FieldError to show at a field, accounts.ErrNotAllowed for a key that does not exist,
// a *steps.FailedError when the root service did not take a file, or anything else, which is a
// failure of the panel.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	rootService RootService
	settings    *settings.Store
	now         func() time.Time

	// changes is held by every write of a key file, of the SSH server's file and of a lock.
	changes sync.Mutex
}

// New builds the service. now is the clock a new key's moment is read from.
func New(database *sql.DB, accountStore *accounts.Store, rootService RootService, settingsStore *settings.Store, now func() time.Time) *Service {
	return &Service{database: database, accounts: accountStore, rootService: rootService, settings: settingsStore, now: now}
}

// alone runs a change under the lock. The context it hands on does not end with the browser's
// request: a key file that is written has its rows stored.
func (service *Service) alone(ctx context.Context, change func(ctx context.Context) error) error {
	service.changes.Lock()
	defer service.changes.Unlock()
	return change(context.WithoutCancel(ctx))
}

// isNoSSHServer says whether the root service answered that the server has no SSH server.
func isNoSSHServer(err error) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable
}
