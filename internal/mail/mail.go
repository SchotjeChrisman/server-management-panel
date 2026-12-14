// Package mail holds the e-mail of the domains, in SQLite, and the jobs that have the root
// service write it into the files Exim and Dovecot read. A domain's whole mail is sent at once
// (write_mail_domain), so every change stores its rows first and then sends the description of
// the domain as the rows stand.
//
// Where what is:
//
//	mail.go            the tables, the service, the part of the root service it needs and the form fields
//	store.go           reading and writing the rows
//	description.go     what the root service is told about a domain, and whose mail this server takes
//	job.go             how a job of this package runs, and the sentence for each code of the root service
//	limits.go          counting against the limits of an account and of its reseller
//	mailboxes.go       what E-mail accounts lists, creates, changes and deletes
//	catchall.go        Catch-all e-mail
//	forwarders.go      what Forwarders lists, creates, changes and deletes
//	autoresponders.go  the same for Autoresponders
//	vacations.go       the same for Vacation messages
//	spam.go            the blocks and the adult filter of Spam filters
//	instep.go          the mail servers following domains, accounts, records, the hostname and the start
//	send.go            the mail the panel sends itself
//
// Every job runs under the one lock of sites. The passwords are in no table: the hash is only in
// the root service's file.
package mail

import (
	"context"
	"database/sql"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dns"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. Everything of a domain's
// mail goes with the domain's row. A domain without a row in mail_domains has the catch-all on
// "Fail" and the adult filter off. created is in Unix seconds, a vacation's start and end too.
const Schema = `
CREATE TABLE mailboxes (
	domain       TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	name         TEXT NOT NULL,
	size_mb      INTEGER NOT NULL,
	not_finished INTEGER NOT NULL,
	created      INTEGER NOT NULL,
	PRIMARY KEY (domain, name)
) STRICT;
CREATE TABLE mail_forwarders (
	domain      TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	name        TEXT NOT NULL,
	destination TEXT NOT NULL,
	PRIMARY KEY (domain, name)
) STRICT;
CREATE TABLE mail_autoresponders (
	domain TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	name   TEXT NOT NULL,
	text   TEXT NOT NULL,
	cc     TEXT NOT NULL,
	PRIMARY KEY (domain, name)
) STRICT;
CREATE TABLE mail_vacations (
	domain TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	name   TEXT NOT NULL,
	text   TEXT NOT NULL,
	start  INTEGER NOT NULL,
	end    INTEGER NOT NULL,
	PRIMARY KEY (domain, name)
) STRICT;
CREATE TABLE mail_domains (
	domain            TEXT PRIMARY KEY REFERENCES domains (name) ON DELETE CASCADE,
	catch_all_kind    TEXT NOT NULL CHECK (catch_all_kind IN ('fail', 'ignore', 'address')),
	catch_all_address TEXT NOT NULL,
	adult             INTEGER NOT NULL
) STRICT;
CREATE TABLE mail_blocks (
	number INTEGER PRIMARY KEY AUTOINCREMENT,
	domain TEXT NOT NULL REFERENCES domains (name) ON DELETE CASCADE,
	kind   TEXT NOT NULL,
	value  TEXT NOT NULL,
	UNIQUE (domain, kind, value)
) STRICT;
`

// RootService is the part of the root service the mail needs. Its errors are those of
// rootapi.Client: a *rootapi.RefusedError whose Reason is a code when the root service answered
// that it did not do this, anything else when no answer came.
type RootService interface {
	WriteMailServer(ctx context.Context, fields rootapi.MailServerFields) ([]string, error)
	WriteMailDomain(ctx context.Context, fields rootapi.MailDomainFields) ([]string, error)
	RemoveMailDomain(ctx context.Context, fields rootapi.DomainFields) ([]string, error)
	LockMainMailbox(ctx context.Context, fields rootapi.LockMainMailboxFields) ([]string, error)
	SetMailText(ctx context.Context, fields rootapi.MailTextFields) ([]string, error)
	SetMailPassword(ctx context.Context, fields rootapi.MailPasswordFields) ([]string, error)
	RemoveMailFolders(ctx context.Context, fields rootapi.MailFoldersFields) ([]string, error)
	ReadMailUsage(ctx context.Context, fields rootapi.DomainFields) (rootapi.MailUsage, error)
	SendMail(ctx context.Context, fields rootapi.MailMessageFields) ([]string, error)
}

// The form fields of the mail pages, as accounts.FieldError.Field carries them.
const (
	FieldName        = "name"
	FieldPassword    = "password"
	FieldSize        = "size"
	FieldCatchAll    = "catch_all"
	FieldAddress     = "address"
	FieldDestination = "destination"
	FieldText        = "text"
	FieldHasCC       = "has_cc"
	FieldCC          = "cc"
	FieldMailbox     = "mailbox"
	FieldStartPart   = "start_part"
	FieldStartDate   = "start_date"
	FieldEndPart     = "end_part"
	FieldEndDate     = "end_date"
	FieldBlockKind   = "kind"
	FieldBlockValue  = "value"
	FieldAdult       = "adult"
)

// Service keeps the mail of the domains. It reads the accounts and their creators from the account
// store, the domains, their pointers and the lock from sites, the address of an account from the
// IP manager, the MX records from dns and the hostname from the settings. It answers with the
// errors sites answers with: an *accounts.FieldError to show on the page, accounts.ErrNotAllowed,
// sites.ErrBusy, a *sites.FailedError, or anything else, which is a failure of the panel.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	sites       *sites.Service
	addresses   *ips.Service
	zones       *dns.Service
	settings    *settings.Store
	rootService RootService
	now         func() time.Time
	// usageWait is usageWait, shorter in tests.
	usageWait time.Duration
}

// New works on a database that holds the tables of Schema beside those of sites and dns. now is
// the clock a new mailbox is stamped with.
func New(database *sql.DB, accountStore *accounts.Store, domains *sites.Service, addresses *ips.Service, zones *dns.Service, settingsStore *settings.Store, rootService RootService, now func() time.Time) *Service {
	return &Service{
		database: database, accounts: accountStore, sites: domains, addresses: addresses, zones: zones,
		settings: settingsStore, rootService: rootService, now: now, usageWait: usageWait,
	}
}
