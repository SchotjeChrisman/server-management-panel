// Package checks keeps the site checks: what admins ask of sites, ports, hosts and DNS names and
// what users ask of their own sites, each once in a while from this server; the reach rule that
// decides which addresses a check may touch; the runner that starts the checks that are due; the
// runs and the outages they make; and the mail a user gets when a check of its own goes down and
// answers again, under a brake of its own.
//
// Where what is:
//
//	checks.go   the service, what it reaches through the program, and the tables
//	check.go    a check as stored, and how it is written for people
//	form.go     a check's form: its fields per kind and their rules
//	store.go    adding, changing, pausing and deleting checks, and the caps
//	ask.go      one run of a check under the reach rule
//	failure.go  why a run failed, as one of fixed phrases
//	runner.go   starting the checks that are due, 20 at a time
//	record.go   a run's result: the run's row, down and up, the outages
//	mail.go     the user's mail at down and up, and its brake
//	trynow.go   "Test now", under its caps
//	figures.go  what the pages show of a check: uptime, answer times, outages
//	old.go      what the count at 00:10 throws away
package checks

import (
	"context"
	"crypto/x509"
	"database/sql"
	"net"
	"net/netip"
	"sync"
	"time"
)

// Schema holds the tables of the checks, for milestone 11's step. A check of Admin level has
// neither username nor domain; a user's check has both and goes with either. Runs and outages go
// with their check. A row of check_mail_off says the account wants no mail about its checks.
const Schema = `
CREATE TABLE checks (
	number               INTEGER PRIMARY KEY AUTOINCREMENT,
	username             TEXT REFERENCES accounts (username) ON DELETE CASCADE,
	domain               TEXT REFERENCES domains (name) ON DELETE CASCADE,
	name                 TEXT    NOT NULL,
	kind                 TEXT    NOT NULL CHECK (kind IN ('web', 'port', 'ping', 'dns')),
	scheme               TEXT    NOT NULL,
	host                 TEXT    NOT NULL,
	port                 INTEGER NOT NULL,
	path                 TEXT    NOT NULL,
	record_type          TEXT    NOT NULL,
	expected_answer      TEXT    NOT NULL,
	expected_status      INTEGER NOT NULL,
	page_text            TEXT    NOT NULL,
	seconds              INTEGER NOT NULL,
	every                INTEGER NOT NULL,
	failures_for_down    INTEGER NOT NULL,
	warns_of_certificate INTEGER NOT NULL,
	paused               INTEGER NOT NULL DEFAULT 0,
	made                 INTEGER NOT NULL,
	last_start           INTEGER NOT NULL DEFAULT 0,
	failures_in_row      INTEGER NOT NULL DEFAULT 0,
	down_since           INTEGER NOT NULL DEFAULT 0,
	last_milliseconds    INTEGER,
	last_failure         TEXT    NOT NULL DEFAULT '',
	last_failure_first   INTEGER NOT NULL DEFAULT 0,
	last_failure_second  INTEGER NOT NULL DEFAULT 0,
	certificate_ends     INTEGER NOT NULL DEFAULT 0,
	mail_held_at         INTEGER NOT NULL DEFAULT 0,
	mail_held_was_down   INTEGER NOT NULL DEFAULT 0,
	CHECK ((username IS NULL) = (domain IS NULL))
) STRICT;
CREATE INDEX checks_by_domain ON checks (domain);

CREATE TABLE check_runs (
	check_number INTEGER NOT NULL REFERENCES checks (number) ON DELETE CASCADE,
	moment       INTEGER NOT NULL,
	milliseconds INTEGER,
	failure      TEXT    NOT NULL,
	PRIMARY KEY (check_number, moment)
) STRICT, WITHOUT ROWID;

CREATE TABLE check_outages (
	check_number  INTEGER NOT NULL REFERENCES checks (number) ON DELETE CASCADE,
	began         INTEGER NOT NULL,
	ended         INTEGER,
	reason        TEXT    NOT NULL,
	reason_first  INTEGER NOT NULL,
	reason_second INTEGER NOT NULL,
	PRIMARY KEY (check_number, began)
) STRICT, WITHOUT ROWID;

CREATE TABLE check_mail_off (
	username TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE
) STRICT;
`

// Site is a name a finished site of this server answers on: the domain it belongs to, its
// account, the address the panel holds for the site, and whether the site is served as
// suspended.
type Site struct {
	Domain      string
	Username    string
	Address     netip.Addr
	IsSuspended bool
}

// Resolver looks names up as the server itself does: *net.Resolver with /etc/resolv.conf.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
	LookupCNAME(ctx context.Context, host string) (string, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupNS(ctx context.Context, name string) ([]*net.NS, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// Reach is what the package reaches through the program. Every connection a check makes goes
// through Dial to an address this package chose, so the reach rule holds whatever the resolver
// answers.
type Reach struct {
	// OwnNames are the panel's own hostname and its previous one, which no check may ask.
	OwnNames func() []string
	// Sites answers every name a finished site of this server answers on.
	Sites func(ctx context.Context) (map[string]Site, error)
	// Resolver looks the names of checks up.
	Resolver Resolver
	// Dial connects to an address given as digits and a port.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
	// Authorities are those a certificate is checked against; nil: the system's.
	Authorities *x509.CertPool
	// Ping sends one ICMP echo to the address and waits for its answer until ctx ends.
	Ping func(ctx context.Context, address netip.Addr) error
	// MayPing says whether the server lets the panel open its socket for pings.
	MayPing func() bool
	// SendMail mails an account's own address.
	SendMail func(ctx context.Context, username, subject, text string) error
	// After waits for the runner's next look.
	After func(time.Duration) <-chan time.Time
}

// Service keeps the checks and runs them.
type Service struct {
	database *sql.DB
	reach    Reach
	now      func() time.Time

	// runLock guards what runs now: the checks by number, and how many of them are users'
	// and each account's.
	runLock         sync.Mutex
	running         map[int64]bool
	runningOfUsers  int
	runningOfOwners map[string]int
	// runs lets Wait wait for the runs that were started.
	runs sync.WaitGroup

	mails *mailCounts
	tests *testCounts
}

// New returns the service.
func New(database *sql.DB, reach Reach, now func() time.Time) *Service {
	return &Service{
		database: database, reach: reach, now: now,
		running: map[int64]bool{}, runningOfOwners: map[string]int{},
		mails: newMailCounts(), tests: newTestCounts(),
	}
}

// Wait waits for the runs that were started to end and be written down.
func (service *Service) Wait() {
	service.runs.Wait()
}
