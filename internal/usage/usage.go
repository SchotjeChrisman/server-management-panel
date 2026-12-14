// Package usage counts what each account uses and keeps the figures the pages show: the bytes of
// its sites, FTP and mail per day from the logs, the disk space of its home and its databases,
// the bytes the server's network interface carried this month, and the server's file systems.
//
// Where what is:
//
//	usage.go        the tables, the service and what it reaches through the program
//	count.go        the count at 00:10, the days it catches up on, and the old rows it removes
//	bandwidth.go    the step "Read the logs": the root service's keys given to the accounts
//	disk.go         the step "Count disk space"
//	figures.go      the figures of the running month as the pages show them
//	limits.go       the step "Apply the limits": suspensions for bandwidth and the next month
//	marks.go        the warnings at the marks and the mark of an account over its disk limit
//	handingout.go   overselling: what a reseller may hand out to its users
//	network.go      the look every minute at the network counters
//	filesystems.go  the server's file systems and how full each is
//	partitions.go   the look every hour at how full the partitions are
//
// It reads accounts itself and reaches domains, database sizes, settings, messages, mail and the
// suspension of an account through the functions of Reach, so it imports none of those packages.
package usage

import (
	"context"
	"database/sql"
	"io/fs"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. A day is written as
// 2026-12-10 and a month as 2026-12, in the server's time zone, so that they sort as text; a
// moment is in seconds since 1970.
//
// usage_days has a row per day whose logs were read: logs_read says its bandwidth rows stand,
// counted that its whole count ended. A bandwidth row's domain is empty for bytes that count for
// the account alone.
//
// usage_marks holds what the count found of an account at its limits: the highest warning mark
// of its bandwidth it was sent in month, that of its disk space since it was last below the
// first mark, and whether it is at or over its disk space limit. bandwidth_suspensions has a row
// per account the count suspended for its bandwidth, with the month it went over in; lifted says
// a person let it in again before that month ended. partition_warnings has a row per partition
// the admins were warned of, until a check finds it below the setting's per cent.
const Schema = `
CREATE TABLE usage_days (
	day       TEXT PRIMARY KEY,
	logs_read INTEGER NOT NULL,
	counted   INTEGER NOT NULL
) STRICT;

CREATE TABLE bandwidth_days (
	username TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	domain   TEXT NOT NULL,
	source   TEXT NOT NULL CHECK (source IN ('web', 'ftp', 'mail')),
	day      TEXT NOT NULL,
	bytes    INTEGER NOT NULL,
	PRIMARY KEY (username, domain, source, day)
) STRICT;
CREATE INDEX bandwidth_days_by_day ON bandwidth_days (day);

CREATE TABLE disk_usage (
	username       TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	counted        INTEGER NOT NULL,
	at_least       INTEGER NOT NULL,
	home_bytes     INTEGER NOT NULL,
	mail_bytes     INTEGER NOT NULL,
	database_bytes INTEGER NOT NULL
) STRICT;

CREATE TABLE disk_usage_domains (
	username TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	domain   TEXT NOT NULL,
	bytes    INTEGER NOT NULL,
	PRIMARY KEY (username, domain)
) STRICT;

CREATE TABLE usage_marks (
	username       TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	month          TEXT NOT NULL,
	bandwidth_mark INTEGER NOT NULL,
	disk_mark      INTEGER NOT NULL,
	over_disk      INTEGER NOT NULL
) STRICT;

CREATE TABLE bandwidth_suspensions (
	username TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	month    TEXT NOT NULL,
	lifted   INTEGER NOT NULL
) STRICT;

CREATE TABLE partition_warnings (
	mount_point TEXT PRIMARY KEY
) STRICT;

CREATE TABLE network_months (
	month         TEXT NOT NULL,
	interface     TEXT NOT NULL,
	received      INTEGER NOT NULL,
	sent          INTEGER NOT NULL,
	last_received INTEGER NOT NULL,
	last_sent     INTEGER NOT NULL,
	PRIMARY KEY (month, interface)
) STRICT;
`

// RootService is the part of the root service this package needs. Its errors are those of
// rootapi.Client.
type RootService interface {
	ReadBandwidth(ctx context.Context, fields rootapi.BandwidthFields) (rootapi.Bandwidth, error)
	CountDiskUsage(ctx context.Context, fields rootapi.UserFields) (rootapi.DiskUsage, error)
	ReadFileSystems(ctx context.Context) (rootapi.FileSystems, error)
}

// Owner is the account a domain or a pointer belongs to, and the domain of the site its bytes
// count for: the domain itself, or the one a pointer points at.
type Owner struct {
	Username string
	Domain   string
}

// Reach is what the package reaches through the program.
type Reach struct {
	// NameOwners returns the owner of every domain and pointer at this moment, by its name.
	NameOwners func(ctx context.Context) (map[string]Owner, error)
	// DatabaseBytes returns the bytes of an account's databases, read anew.
	DatabaseBytes func(ctx context.Context, username string) (int64, error)
	// NetworkInterface names the interface whose bytes are counted; empty: there is none.
	NetworkInterface func(ctx context.Context) (string, error)
	// Machine is the machine's files from the root folder on, so that /proc/net/dev is
	// "proc/net/dev".
	Machine fs.FS

	// SetSuspended suspends an account, or lets it in, as a person does, started by the panel.
	// hasChanged is false for an account that had that mark already.
	SetSuspended func(ctx context.Context, username string, suspended bool) (hasChanged bool, err error)
	// SendMessage stores a message from "The server" for each receiver, by username.
	SendMessage func(ctx context.Context, receivers []string, subject, text string) error
	// TellAdmins stores a message from "The server" for every admin.
	TellAdmins func(ctx context.Context, subject, text string) error
	// SendMail mails a message of the panel to an address, and does nothing while the server
	// sends no mail.
	SendMail func(ctx context.Context, to, subject, text string) error
	// IsSuspendingResellers says whether a reseller over its bandwidth limit is suspended
	// (Administrator settings).
	IsSuspendingResellers func() bool
	// IsOverselling says whether resellers may hand out more than they have (Administrator
	// settings).
	IsOverselling func() bool
	// PartitionWarning is the per cent at which the admins are warned of a full partition and
	// how long the looks wait between two checks (Server settings).
	PartitionWarning func() (percent int, every time.Duration)
}

// Watch returns the watcher of a job the panel starts by itself, which Activity names what.
type Watch func(what string) steps.Watcher

// Service counts and keeps the usage.
type Service struct {
	database    *sql.DB
	accounts    *accounts.Store
	rootService RootService
	reach       Reach
	now         func() time.Time

	countLock sync.Mutex
	// lastTried is the newest day a count was started for since the panel started, so that a
	// count that failed is tried again at the next start or the next night, not every minute.
	lastTried time.Time

	partitionLock sync.Mutex
	// lastPartitionCheck is when the partitions were last checked since the panel started.
	lastPartitionCheck time.Time
}

// New builds the service on a database that holds the tables of Schema beside those of accounts.
// now is the clock; its time zone is the server's.
func New(database *sql.DB, accountStore *accounts.Store, rootService RootService, reach Reach, now func() time.Time) *Service {
	return &Service{database: database, accounts: accountStore, rootService: rootService, reach: reach, now: now}
}

// dayKey and monthKey write a day and a month as the tables keep them.
func dayKey(day time.Time) string {
	return day.Format(time.DateOnly)
}

const monthLayout = "2006-01"

func monthKey(moment time.Time) string {
	return moment.Format(monthLayout)
}

// startOfMonth returns the midnight that begins the moment's month, in its time zone.
func startOfMonth(moment time.Time) time.Time {
	year, month, _ := moment.Date()
	return time.Date(year, month, 1, 0, 0, 0, 0, moment.Location())
}

// startOfDay returns the midnight that begins the moment's day, in its time zone.
func startOfDay(moment time.Time) time.Time {
	year, month, day := moment.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, moment.Location())
}
