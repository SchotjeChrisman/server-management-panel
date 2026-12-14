// Package certificates is the web part's side of the certificates: the server's two pairs for
// the hostname, which the root service keeps, and what each domain has of its own, which an
// account makes or pastes on SSL certificates. Every key stays with the root service; this
// package keeps the rows that describe the store, and the jobs that change it.
//
// Where what is:
//
//	certificates.go  the tables, the service, the part of the root service it needs and the form fields
//	rows.go          a domain's row and the facts of a certificate, read and written
//	server.go        the server's two pairs, and bringing the rows in step when the panel starts
//	status.go        what a page says about the pair a domain serves
//	subject.go       the fields of "Create a certificate", checked
//	change.go        the step that stores something for a domain, and what its refusal means
//	making.go        a self-signed certificate and a certificate request
//	pasting.go       a pasted certificate and key, and its CA certificates
//	serverspair.go   going back to the server's certificate
//	letsencrypt.go   a certificate from Let's Encrypt for a domain
//	hostname.go      the server's two pairs from Let's Encrypt, and what Administrator settings says of them
//	look.go          the hourly look: the hostname's pairs and the domains' renewals
//	tries.go         the tries of Let's Encrypt the panel counts, and the brakes on people
//	listing.go       the one list of Certificates (057)
//	renewals.go      "Renew selected" of Certificates
//
// Every job of a domain runs under the one lock of sites, which also writes its site; a job of
// Let's Encrypt takes that lock only for the site, under a lock of its own.
package certificates

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. What a domain has of its
// own goes with the domain's row. source says where the pair came from, and is empty while only a
// request or a failed try is noted. A row's moments are in Unix seconds, its names one per line.
// No key and no pasted text is in any of them.
const Schema = `
CREATE TABLE certificates (
	domain          TEXT PRIMARY KEY REFERENCES domains (name) ON DELETE CASCADE,
	source          TEXT NOT NULL CHECK (source IN ('', 'lets_encrypt', 'self_signed', 'pasted')),
	fingerprint     TEXT NOT NULL,
	issued_by       TEXT NOT NULL,
	names           TEXT NOT NULL,
	valid_from      INTEGER NOT NULL,
	valid_until     INTEGER NOT NULL,
	self_signed     INTEGER NOT NULL,
	authority_count INTEGER NOT NULL,
	left_out        TEXT NOT NULL DEFAULT '',
	request_text    TEXT NOT NULL,
	request_made    INTEGER NOT NULL,
	tried           INTEGER NOT NULL DEFAULT 0,
	try_failed      INTEGER NOT NULL DEFAULT 0,
	try_output      TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE TABLE server_certificate (
	pair            TEXT PRIMARY KEY CHECK (pair IN ('server', 'panel')),
	fingerprint     TEXT NOT NULL,
	issued_by       TEXT NOT NULL,
	names           TEXT NOT NULL,
	valid_from      INTEGER NOT NULL,
	valid_until     INTEGER NOT NULL,
	self_signed     INTEGER NOT NULL,
	authority_count INTEGER NOT NULL,
	tried           INTEGER NOT NULL DEFAULT 0,
	try_failed      INTEGER NOT NULL DEFAULT 0,
	try_output      TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE TABLE certificate_tries (
	domain    TEXT NOT NULL,
	username  TEXT NOT NULL,
	tried     INTEGER NOT NULL,
	by_person INTEGER NOT NULL
) STRICT;
`

// RootService is what this package asks of the root service. Its errors are those of
// rootapi.Client.
type RootService interface {
	KeepServerCertificate(ctx context.Context, fields rootapi.ServerCertificateFields) (rootapi.ServerCertificates, []string, error)
	MakeSelfSignedCertificate(ctx context.Context, fields rootapi.SubjectFields) (rootapi.CertificateFacts, []string, error)
	MakeCertificateRequest(ctx context.Context, fields rootapi.SubjectFields) (rootapi.CertificateRequest, []string, error)
	StoreCertificate(ctx context.Context, fields rootapi.CertificateTextFields) (rootapi.StoredCertificate, []string, error)
	StoreCACertificates(ctx context.Context, fields rootapi.CertificateTextFields) (rootapi.CertificateFacts, []string, error)
	RemoveCertificate(ctx context.Context, fields rootapi.RemoveCertificateFields) ([]string, error)
	ReadCertificate(ctx context.Context, fields rootapi.DomainFields) (rootapi.SiteCertificate, error)
	RequestCertificate(ctx context.Context, fields rootapi.RequestCertificateFields) (rootapi.CertificateFacts, []string, error)
	RequestServerCertificate(ctx context.Context, fields rootapi.RequestServerCertificateFields) (rootapi.CertificateFacts, []string, error)
	ReloadWebServer(ctx context.Context) ([]string, error)
}

// Domains is what this package asks of package sites, whose lock every job of a domain runs
// under. The errors are those of sites.Service.
type Domains interface {
	Finished(ctx context.Context, owner accounts.Account, name string) (sites.Domain, error)
	NamesOf(ctx context.Context, domain sites.Domain) ([]string, error)
	RunAlone(ctx context.Context, job func(ctx context.Context) error) error
	ChangePair(ctx context.Context, watcher steps.Watcher, domain sites.Domain, certificate string, before, after []steps.Step) error
	ForgetOwnPair(ctx context.Context, name string) error
	NamesPointingHere(ctx context.Context, owner accounts.Account, names []string) (here []string, address string, err error)
	ServeOwnPairAfter(ctx context.Context, watcher steps.Watcher, owner accounts.Account, name string, before []steps.Step) error
	PointsAtServer(ctx context.Context, name string) (bool, error)
	HTTPSOwner(ctx context.Context, username string) (owner accounts.Account, isServed bool, err error)
}

// The form fields of this package, as accounts.FieldError.Field carries them.
const (
	FieldCountry    = "country"
	FieldState      = "state"
	FieldCity       = "city"
	FieldCompany    = "company"
	FieldDivision   = "division"
	FieldCommonName = "common_name"
	FieldEmail      = "email"
	// FieldText is the box of a pasted certificate and key, and of the pasted CA certificates.
	FieldText = "text"
)

// ErrAuthoritiesWithoutPaste refuses CA certificates for a domain whose pair was not pasted.
var ErrAuthoritiesWithoutPaste = &accounts.FieldError{Message: "A CA certificate belongs to a pasted certificate. Paste a certificate and key first."}

// Service keeps the server's two pairs and the rows of what each domain has of its own. Its jobs
// answer with the errors of package sites: an *accounts.FieldError to show on the page,
// accounts.ErrNotAllowed, sites.ErrBusy, a *sites.FailedError, or a failure of the panel.
type Service struct {
	database    *sql.DB
	rootService RootService
	settings    *settings.Store
	domains     Domains
	now         func() time.Time
	// readPanelPair has panel-web read its copy of the panel's pair again.
	readPanelPair func() error
	// letsEncryptRunning holds one token while a job of Let's Encrypt runs.
	letsEncryptRunning chan struct{}
	// lockWait is sites.LockWait, shorter in tests.
	lockWait time.Duration
	// renewing counts the runs of "Renew selected" that have not ended.
	renewing sync.WaitGroup
}

// New works on a database that holds the tables of Schema.
func New(database *sql.DB, rootService RootService, settingsStore *settings.Store, domains Domains, now func() time.Time, readPanelPair func() error) *Service {
	return &Service{
		database: database, rootService: rootService, settings: settingsStore, domains: domains, now: now, readPanelPair: readPanelPair,
		letsEncryptRunning: make(chan struct{}, 1), lockWait: sites.LockWait,
	}
}

// isNoAnswer says whether a call of the root service failed without its answer, so that what it
// was to change may have been changed all the same.
func isNoAnswer(err error) bool {
	var refused *rootapi.RefusedError
	return err != nil && !errors.As(err, &refused)
}
