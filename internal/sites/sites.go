// Package sites holds the domains: which account has which, the checks a new name must pass
// across the whole server, the limits, and the jobs that make the root service bring the web
// server and PHP in step with them. A domain is a real site: its folders, its PHP pool and its
// web server configuration exist once it is finished.
//
// Where what is:
//
//	sites.go         the tables, a domain, the service and its errors
//	store.go         reading and writing the domains
//	rows.go          reading and writing what hangs on a domain
//	names.go         what a new name must not collide with
//	limits.go        counting against the limits of an account and of its reseller
//	description.go   what the root service is told about a domain
//	job.go           one job at a time for the whole server, and the steps a job is made of
//	add.go, suspend.go, delete.go   what Domain setup does
//	sitechange.go    how every change of a finished domain goes, and how its rows are deleted
//	subdomains.go, pointers.go, redirects.go, mimetypes.go, handlers.go   what hangs on a domain
//	protected.go     the folders of a site that ask for a password, and their users
//	folders.go       the folders of a site, as Find a directory lists them
//	errorpages.go    the pages a site shows on an error
//	php.go           the PHP settings of a domain
//	pointsat.go      where DNS says a pointer leads
//	certificate.go   what the certificates ask of the domains: their names, and the job of a change of pair
//	accountsites.go  what follows a change of an account: its sites written again, or removed
//	startup.go       bringing the web server in step when the panel starts
//	zones.go         what the domains ask of their zones on the name server, which package dns keeps
//	ftp.go           what the domains ask of the FTP accounts, which package ftp keeps
//	mail.go          what the domains ask of the mail, which package mail keeps
//
// Add, Suspend, Delete and BringInStep take a steps.Watcher, which is told of every step and
// can stop the job between two of them. The pages hand in the one of the Activity log, so this
// package does not know the log; nil means nobody follows the job.
package sites

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/settings"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. A domain does not go
// with its account by itself: RemoveSitesOf takes an account's domains off the server before
// its row is removed. What hangs on a domain goes with the domain's row.
const Schema = `
CREATE TABLE domains (
	name         TEXT PRIMARY KEY,
	username     TEXT NOT NULL REFERENCES accounts (username),
	suspended    INTEGER NOT NULL,
	not_finished INTEGER NOT NULL,
	memory_mb    INTEGER NOT NULL,
	upload_mb    INTEGER NOT NULL,
	run_seconds  INTEGER NOT NULL,
	opcache      INTEGER NOT NULL,
	show_errors  INTEGER NOT NULL
) STRICT;
CREATE INDEX domains_by_username ON domains (username);
CREATE TABLE php_extra (
	domain TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	name   TEXT NOT NULL,
	value  TEXT NOT NULL,
	PRIMARY KEY (domain, name)
) STRICT;
CREATE TABLE subdomains (
	domain TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	label  TEXT NOT NULL,
	PRIMARY KEY (domain, label)
) STRICT;
CREATE TABLE pointers (
	name   TEXT PRIMARY KEY,
	domain TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	alias  INTEGER NOT NULL
) STRICT;
CREATE INDEX pointers_by_domain ON pointers (domain);
CREATE TABLE redirects (
	domain      TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	path        TEXT NOT NULL,
	destination TEXT NOT NULL,
	code        INTEGER NOT NULL,
	PRIMARY KEY (domain, path)
) STRICT;
CREATE TABLE mime_types (
	domain     TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	type       TEXT NOT NULL,
	extensions TEXT NOT NULL,
	PRIMARY KEY (domain, type)
) STRICT;
CREATE TABLE handlers (
	domain     TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	handler    TEXT NOT NULL,
	extensions TEXT NOT NULL,
	PRIMARY KEY (domain, handler)
) STRICT;
CREATE TABLE protected_directories (
	number INTEGER PRIMARY KEY AUTOINCREMENT,
	domain TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	path   TEXT NOT NULL,
	prompt TEXT NOT NULL,
	UNIQUE (domain, path)
) STRICT;
CREATE TABLE directory_users (
	number INTEGER NOT NULL REFERENCES protected_directories (number) ON DELETE CASCADE,
	name   TEXT NOT NULL,
	PRIMARY KEY (number, name)
) STRICT;
`

// CertificateSchema is what milestone 8 adds to the domains, for accounts.UpgradeSchemaTo: the
// pair a domain's sites on port 443 serve, the server's or its own, and the redirect of its whole
// site from http to https (0, 301 or 302).
const CertificateSchema = `
ALTER TABLE domains ADD COLUMN certificate TEXT NOT NULL DEFAULT 'server' CHECK (certificate IN ('server', 'own'));
ALTER TABLE domains ADD COLUMN https_redirect INTEGER NOT NULL DEFAULT 0 CHECK (https_redirect IN (0, 301, 302));
`

// Domain is one domain of an account.
type Domain struct {
	Name     string
	Username string
	// Suspended is the domain's own mark. Its site also answers as suspended while its account
	// is kept out of the panel.
	Suspended bool
	// NotFinished is set from the moment the row is written until the site answers, and again
	// from the moment a delete begins. Such a domain can only be deleted.
	NotFinished bool
	PHP         PHPSettings
	// Certificate is the pair its site names for port 443: rootapi.CertificateServer, or
	// rootapi.CertificateOwn once the web server has loaded the site with a pair of its own.
	Certificate string
	// HTTPSRedirect is the code of the row of Site redirection that sends the whole site from
	// http to https, 301 or 302, and 0 while it has none.
	HTTPSRedirect int
}

// PHPSettings are the settings of a domain's PHP pool that its row holds. Its extra php.ini
// lines are rows of their own.
type PHPSettings struct {
	MemoryMB   int
	UploadMB   int
	RunSeconds int
	OPcache    bool
	ShowErrors bool
}

// The form fields of this package, as accounts.FieldError.Field carries them.
const (
	FieldDomain    = "domain"
	FieldSubdomain = "subdomain"
	FieldPointer   = "pointer"
	// FieldPath is the path of a redirect, and the folder that Protect a directory works on.
	FieldPath              = "path"
	FieldDestination       = "destination"
	FieldCode              = "code"
	FieldMimeType          = "mime_type"
	FieldHandler           = "handler"
	FieldExtensions        = "extensions"
	FieldPrompt            = "prompt"
	FieldDirectoryUser     = "user"
	FieldDirectoryPassword = "password"
	FieldErrorPageText     = "text"
	FieldPHPVersion        = "php_version"
	FieldMemoryLimit       = "memory_limit"
	FieldUploadLimit       = "upload_limit"
	FieldRunSeconds        = "run_seconds"
	FieldExtraLines        = "extra_lines"
)

// LockWait is how long a change waits for the job that runs before it gives up with ErrBusy.
const LockWait = 10 * time.Second

// ErrBusy means another job held the server for the whole wait. Nothing was written and no job
// was started; the same request can be sent again.
var ErrBusy = errors.New("the server is busy with another change")

// FailedError is a job that stopped because the root service refused a step or did not
// answer, or because an admin stopped it in Activity. What the job did before that step stays
// done.
type FailedError struct {
	// Reason is a sentence for the page: words of the panel, or the root service's own about
	// this request.
	Reason string
	// cause names the step and carries the root service's output, which can name files of any
	// account. It is for the server's log and never for a page.
	cause error
}

// Failed returns the failure of a change whose reason is all that is known of it: the reason the
// API answered to a page that called it.
func Failed(reason string) *FailedError {
	return &FailedError{Reason: reason, cause: errors.New(reason)}
}

func (failed *FailedError) Error() string {
	return failed.cause.Error()
}

func (failed *FailedError) Unwrap() error {
	return failed.cause
}

// Service is what the pages, the create forms and the account service's two hooks call. It
// answers with one of five kinds of error: an *accounts.FieldError to show on the page,
// accounts.ErrNotAllowed (also for a domain that is not the account's), ErrBusy, a *FailedError,
// or anything else, which is a failure of the panel.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	addresses   *ips.Service
	settings    *settings.Store
	rootService RootService
	zones       Zones
	ftp         FTP
	mail        Mail
	names       *nameLookup

	// running holds one token while a job runs: one job at a time for the whole server.
	running chan struct{}
	// lockWait is LockWait, shorter in tests.
	lockWait time.Duration
}

// New works on a database that holds the tables of Schema. lookUp asks DNS for the IPv4
// addresses of a name, and now is the clock that says how old its answer is.
func New(database *sql.DB, accountStore *accounts.Store, addresses *ips.Service, settingsStore *settings.Store, rootService RootService, lookUp LookUp, now func() time.Time) *Service {
	return &Service{
		database: database, accounts: accountStore, addresses: addresses, settings: settingsStore, rootService: rootService,
		names:   &nameLookup{lookUp: lookUp, now: now, answers: map[string]dnsAnswer{}},
		running: make(chan struct{}, 1), lockWait: LockWait,
	}
}

// Of lists the domains of one account by name, unfinished ones included.
func (service *Service) Of(ctx context.Context, username string) ([]Domain, error) {
	return domainsWhere(ctx, service.database, "username = ?", username)
}

// Counts returns how many domains each account has, unfinished ones included. An account
// without domains is not in it.
func (service *Service) Counts(ctx context.Context) (map[string]int, error) {
	all, err := service.All(ctx)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, domain := range all {
		counts[domain.Username]++
	}
	return counts, nil
}

// Answers says whether a site of any account answers on this name. The panel takes no hostname
// that one does.
func (service *Service) Answers(ctx context.Context, name string) (bool, error) {
	hosted, err := service.hosted(ctx)
	if err != nil {
		return false, err
	}
	return hosted.answered[name], nil
}

// AnyExists says whether the server has a domain, of any account and finished or not. It is a
// function on the database so that the IP manager can ask it without knowing this package.
func AnyExists(ctx context.Context, database *sql.DB) (bool, error) {
	all, err := domainsWhere(ctx, database, "1")
	return len(all) > 0, err
}
