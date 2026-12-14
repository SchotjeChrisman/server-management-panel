// Package firewall holds the firewall the panel writes for nftables (028, 149): whether it is on,
// the rules that allow, the addresses it blocks, and the failed sign-ins blocks are made after.
// The root service writes the whole firewall file from the description this package sends and
// has the firewall unit load it.
//
// Where what is:
//
//	firewall.go  the tables, the service, the part of the root service it needs and the lock
//	write.go     the description, the write as an Activity entry, the start of the panel, the page
//	rules.go     adding and deleting rules
//	switch.go    turning the firewall on and off
//	blocks.go    blocks by hand and after failed sign-ins, unblocking, the cap
//	failures.go  the failed sign-ins of the five services, and the look every minute
//	signins.go   the panel's sign-ins and what Sign-in attempts (056) shows
//
// Every change runs under the one lock of this package: the rows are read, the whole firewall is
// written and only then is the change stored, so the rows always say what the kernel has. A
// change an admin makes waits for the lock as long as sites.LockWait; one the panel makes by
// itself waits as long as it takes.
package firewall

import (
	"context"
	"database/sql"
	"net/netip"
	"sync"
	"time"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo, with the rules for the
// ports the services of the earlier milestones need. They are ordinary rows an admin deletes when
// the server does not need them; MariaDB needs none, as it listens on 127.0.0.1 only.
//
// A block's address is in the form carerules.ParseBlockedAddress returns; until is in seconds
// since 1970. A failed sign-in's address is carerules.AddressKey's, its moment in seconds since
// 1970.
const Schema = `
CREATE TABLE firewall_rules (
	number   INTEGER PRIMARY KEY AUTOINCREMENT,
	ports    TEXT NOT NULL,
	protocol TEXT NOT NULL CHECK (protocol IN ('tcp', 'udp', 'both')),
	source   TEXT NOT NULL,
	note     TEXT NOT NULL
) STRICT;
INSERT INTO firewall_rules (ports, protocol, source, note) VALUES
	('22', 'tcp', '', 'SSH'),
	('80, 443', 'tcp', '', 'Web'),
	('53', 'both', '', 'DNS'),
	('21, 49152-65534', 'tcp', '', 'FTP'),
	('25, 587, 143, 993, 110, 995', 'tcp', '', 'Mail');

CREATE TABLE blocked_addresses (
	address    TEXT PRIMARY KEY,
	kind       TEXT NOT NULL CHECK (kind IN ('hand', 'panel', 'ftp')),
	blocked_by TEXT NOT NULL,
	until      INTEGER NOT NULL
) STRICT;

CREATE TABLE sign_in_failures (
	service TEXT NOT NULL CHECK (service IN ('panel', 'ftp')),
	address TEXT NOT NULL,
	moment  INTEGER NOT NULL
) STRICT;
CREATE INDEX sign_in_failures_by_address ON sign_in_failures (address, service, moment);
CREATE INDEX sign_in_failures_by_moment ON sign_in_failures (moment);
`

// MonitoringSchema is the step of milestone 11, for accounts.UpgradeSchemaTo after Schema ran.
// SQLite cannot change a table's CHECK, so blocked_addresses and sign_in_failures are built again
// for the five services, their rows copied over and the two indexes made again. A failed sign-in
// gains the name typed when it is a name of this server (else empty) and the tries its line
// counts. panel_sign_ins holds the panel's sign-ins that succeeded: the moment in seconds since
// 1970 and whether the second step was asked.
const MonitoringSchema = `
CREATE TABLE blocked_addresses_rebuilt (
	address    TEXT PRIMARY KEY,
	kind       TEXT NOT NULL CHECK (kind IN ('hand', 'panel', 'ftp', 'ssh', 'mailboxes', 'smtp')),
	blocked_by TEXT NOT NULL,
	until      INTEGER NOT NULL
) STRICT;
INSERT INTO blocked_addresses_rebuilt (address, kind, blocked_by, until)
	SELECT address, kind, blocked_by, until FROM blocked_addresses;
DROP TABLE blocked_addresses;
ALTER TABLE blocked_addresses_rebuilt RENAME TO blocked_addresses;

CREATE TABLE sign_in_failures_rebuilt (
	service TEXT    NOT NULL CHECK (service IN ('panel', 'ftp', 'ssh', 'mailboxes', 'smtp')),
	address TEXT    NOT NULL,
	moment  INTEGER NOT NULL,
	name    TEXT    NOT NULL,
	tries   INTEGER NOT NULL CHECK (tries >= 1)
) STRICT;
INSERT INTO sign_in_failures_rebuilt (service, address, moment, name, tries)
	SELECT service, address, moment, '', 1 FROM sign_in_failures ORDER BY rowid;
DROP TABLE sign_in_failures;
ALTER TABLE sign_in_failures_rebuilt RENAME TO sign_in_failures;
CREATE INDEX sign_in_failures_by_address ON sign_in_failures (address, service, moment);
CREATE INDEX sign_in_failures_by_moment ON sign_in_failures (moment);

CREATE TABLE panel_sign_ins (
	moment      INTEGER NOT NULL,
	username    TEXT    NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	second_step INTEGER NOT NULL CHECK (second_step IN (0, 1))
) STRICT;
CREATE INDEX panel_sign_ins_by_moment ON panel_sign_ins (moment);
`

// RootService is the part of the root service the firewall needs. Its errors are those of
// rootapi.Client.
type RootService interface {
	WriteFirewall(ctx context.Context, fields rootapi.FirewallFields) ([]string, error)
	ReadFTPSignInFailures(ctx context.Context, fields rootapi.FTPSignInFailuresFields) (rootapi.FTPSignInFailures, error)
	ReadSSH(ctx context.Context) (rootapi.SSHServer, error)
}

// ServerAddresses returns the addresses the server carries: the panel's address list and those
// of its network interfaces. None of them can be blocked by hand.
type ServerAddresses func(ctx context.Context) ([]netip.Addr, error)

// IsServerName says whether a name is, at this moment, a username, an FTP account's or a
// mailbox's sign-in name of this server: only such a name typed at a failed sign-in is kept.
type IsServerName func(ctx context.Context, name string) (bool, error)

// Watch returns the watcher of a job the panel starts by itself, an Activity entry with this phrase.
type Watch func(what string) steps.Watcher

// Service keeps the firewall. It answers with an *accounts.FieldError to show at a field or above
// the form, accounts.ErrNotAllowed for a row that does not exist, sites.ErrBusy, a
// *steps.FailedError when the root service did not take the firewall, or anything else, which is
// a failure of the panel.
type Service struct {
	database        *sql.DB
	rootService     RootService
	settings        *settings.Store
	panelPort       int
	serverAddresses ServerAddresses
	// forgetPanelFailures has the sign-in brake forget an address, so that unblocking a panel
	// block lets the address sign in again at once.
	forgetPanelFailures func(address netip.Addr)
	isServerName        IsServerName
	now                 func() time.Time

	// running holds one change at a time; lockWait is sites.LockWait, shorter in tests.
	running  chan struct{}
	lockWait time.Duration

	installedLock sync.Mutex
	// isNotInstalled is what the last write said: the server lacks nft or the firewall unit.
	isNotInstalled bool
}

// New builds the service. panelPort is the port panel-web listens on, open whenever the firewall
// is on. now is the clock.
func New(database *sql.DB, rootService RootService, settingsStore *settings.Store, panelPort int, serverAddresses ServerAddresses, forgetPanelFailures func(netip.Addr), isServerName IsServerName, now func() time.Time) *Service {
	return &Service{
		database: database, rootService: rootService, settings: settingsStore, panelPort: panelPort,
		serverAddresses: serverAddresses, forgetPanelFailures: forgetPanelFailures, isServerName: isServerName, now: now,
		running: make(chan struct{}, 1), lockWait: sites.LockWait,
	}
}

// changeAsAdmin runs a change an admin asked for under the lock, or answers sites.ErrBusy when
// another change held it for the whole wait. A change that has begun runs to its end, whatever
// the browser does.
func (service *Service) changeAsAdmin(ctx context.Context, change func(ctx context.Context) error) error {
	wait := time.NewTimer(service.lockWait)
	defer wait.Stop()
	select {
	case service.running <- struct{}{}:
	case <-wait.C:
		return sites.ErrBusy
	}
	defer func() { <-service.running }()
	return change(context.WithoutCancel(ctx))
}

// changeAsPanel runs a change the panel makes by itself under the lock, however long it waits.
func (service *Service) changeAsPanel(ctx context.Context, change func(ctx context.Context) error) error {
	select {
	case service.running <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-service.running }()
	return change(ctx)
}

func (service *Service) isOn() bool {
	return service.settings.Current().IsOn(settings.FirewallOn)
}
