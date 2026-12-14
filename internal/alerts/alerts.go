// Package alerts keeps the alert rules and the alerts they open: the thirteen seeded rules and
// those admins add, the look that opens an alert when a rule's condition holds and closes it when
// the condition is gone, what happened to each alert, the notifications it sends through notify,
// acknowledging and muting, and the bell's list.
//
// Where what is:
//
//	alerts.go     the tables, the seed, the service and what it reaches through the program
//	rules.go      a rule: its sentence, its form, adding, changing, switching and deleting
//	findings.go   what each watch finds of its subjects, as holds, gone or not known
//	look.go       the look after each minute look: opening, closing and reminding
//	alert.go      an alert: the lists, its events, acknowledging and muting, the bell
//	notifying.go  the notifications of an alert and the events their outcomes write
//	old.go        what the count at 00:10 throws away
//
// The package knows no other feature: for each thing a rule can watch, the program hands it a
// function that answers what that thing is now, so every rule here tests with a clock and handed-in
// figures.
package alerts

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"sync"
	"time"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/notify"
)

// Schema holds the tables of the alerts, for milestone 11's step. A rule of the seed carries the
// seed's key and cannot be deleted. An alert's subject is never NULL: a rule without subjects of
// its own stores the empty text, so that the unique index holds two looks to one open alert. An
// alert and its events go with their rule.
const Schema = `
CREATE TABLE alert_rules (
	number         INTEGER PRIMARY KEY AUTOINCREMENT,
	seed           TEXT UNIQUE,
	name           TEXT    NOT NULL,
	watch          TEXT    NOT NULL,
	comparison     TEXT    NOT NULL,
	value          INTEGER NOT NULL,
	minutes        INTEGER NOT NULL,
	severity       TEXT    NOT NULL CHECK (severity IN ('warning', 'critical')),
	mail           INTEGER NOT NULL,
	webhook        INTEGER NOT NULL,
	remind_seconds INTEGER NOT NULL,
	tell_when_over INTEGER NOT NULL,
	is_on          INTEGER NOT NULL
) STRICT;

CREATE TABLE alerts (
	number          INTEGER PRIMARY KEY AUTOINCREMENT,
	rule            INTEGER NOT NULL REFERENCES alert_rules (number) ON DELETE CASCADE,
	subject         TEXT    NOT NULL,
	title           TEXT    NOT NULL,
	severity        TEXT    NOT NULL,
	began           INTEGER NOT NULL,
	ended           INTEGER,
	acknowledged_by TEXT    NOT NULL DEFAULT '',
	acknowledged_at INTEGER NOT NULL DEFAULT 0,
	muted_until     INTEGER NOT NULL DEFAULT 0,
	last_notified   INTEGER NOT NULL
) STRICT;
CREATE UNIQUE INDEX alerts_open ON alerts (rule, subject) WHERE ended IS NULL;
CREATE INDEX alerts_by_began ON alerts (began);

CREATE TABLE alert_events (
	alert  INTEGER NOT NULL REFERENCES alerts (number) ON DELETE CASCADE,
	moment INTEGER NOT NULL,
	text   TEXT    NOT NULL
) STRICT;
CREATE INDEX alert_events_by_alert ON alert_events (alert);
`

// seededRule is one of the thirteen drawn rules.
type seededRule struct {
	key, name  string
	watch      monitorrules.Watch
	comparison monitorrules.Comparison
	value      int64
	minutes    int
	severity   monitorrules.Severity
	byWebhook  bool
	isOn       bool
}

// seedRules are the drawn rules, in the drawn order. Each notifies by mail, reminds every hour and
// tells when it is over; the Load rule's value is the number of processors.
func seedRules(processors int) []seededRule {
	const share = monitorrules.HundredthsPerUnit
	critical, warning := monitorrules.SeverityCritical, monitorrules.SeverityWarning
	above := monitorrules.ComparisonAbove
	return []seededRule{
		{"load", "Load", monitorrules.WatchLoad, above, int64(processors) * share, 10, warning, false, true},
		{"memory", "Memory", monitorrules.WatchMemory, above, 90 * share, 10, warning, false, true},
		{"swap", "Swap", monitorrules.WatchSwap, above, 50 * share, 10, warning, false, false},
		{"disk_full", "Disk full", monitorrules.WatchFileSystem, above, 90 * share, 0, critical, true, true},
		{"disk_full_soon", "Disk full soon", monitorrules.WatchDiskFullSoon, "", 0, 0, warning, false, true},
		{"disk_health", "Disk health", monitorrules.WatchDiskHealth, "", 0, 0, critical, true, true},
		{"service_stops", "Service stops", monitorrules.WatchService, monitorrules.ComparisonNotRunning, 0, 1, critical, true, true},
		{"site_check_fails", "Site check fails", monitorrules.WatchSiteCheck, "", 0, 0, critical, true, true},
		{"certificate", "Certificate", monitorrules.WatchCertificate, "", 0, 0, warning, false, true},
		{"mail_queue", "Mail queue", monitorrules.WatchMailQueue, above, 500, 15, warning, false, true},
		{"failed_sign_ins", "Failed sign-ins", monitorrules.WatchFailedSignIns, above, 1000, 0, warning, false, false},
		{"backup", "Backup", monitorrules.WatchBackups, above, 26, 0, critical, true, true},
		{"updates", "Updates", monitorrules.WatchUpdates, "", 0, 0, warning, false, true},
	}
}

// SeedStatement adds the drawn rules, for milestone 11's step, with the Load rule above the
// number of processors.
func SeedStatement(processors int) string {
	var values []string
	for _, rule := range seedRules(processors) {
		values = append(values, "("+strings.Join([]string{
			quoted(rule.key), quoted(rule.name), quoted(string(rule.watch)), quoted(string(rule.comparison)),
			strconv.FormatInt(rule.value, 10), strconv.Itoa(rule.minutes), quoted(string(rule.severity)),
			"1", flag(rule.byWebhook), "3600", "1", flag(rule.isOn),
		}, ", ")+")")
	}
	return "INSERT INTO alert_rules (seed, name, watch, comparison, value, minutes, severity, mail, webhook, remind_seconds, tell_when_over, is_on) VALUES\n\t" +
		strings.Join(values, ",\n\t") + ";\n"
}

// quoted is a fixed text of the seed as an SQL text; none holds a quote.
func quoted(text string) string {
	return "'" + text + "'"
}

func flag(isSet bool) string {
	if isSet {
		return "1"
	}
	return "0"
}

// MinuteRow is a minute row of the server with the figures the rules compare, in the unit each is
// stored in: processor, memory and swap as shares in hundredths of a per cent, the load in
// hundredths, the mail queue in messages. A figure that was not measured is missing.
type MinuteRow struct {
	Moment time.Time
	Values map[monitorrules.Watch]int64
}

// FileSystem is a mounted file system with its growth per day over the last week; HasGrowth is
// false while there is none to tell.
type FileSystem struct {
	MountPoint     string
	UsedBytes      uint64
	AvailableBytes uint64
	GrowthPerDay   int64
	HasGrowth      bool
}

// Disk is what a disk's own figures say of it.
type Disk struct {
	Name       string
	IsGood     bool
	BadSectors int64
}

// Unit is what the services' look found of a watched unit: how many looks in a row found it down,
// and whether that is known at all, which it is not while the unit starts.
type Unit struct {
	Unit      string
	Name      string
	LooksDown int
	IsKnown   bool
}

// Check is a site check of the Admin level that is not paused.
type Check struct {
	Number int64
	Name   string
	Host   string
	IsDown bool
	// FailuresInRow and LastFailure say what the last runs saw: how many failed one after the
	// other, and the last failure in words.
	FailuresInRow      int
	LastFailure        string
	WarnsOfCertificate bool
	// CertificateEnds is the end of the certificate the last https run saw; zero: none.
	CertificateEnds time.Time
}

// Certificate is a certificate the server serves: its name, its end, and whether the last try to
// renew it failed.
type Certificate struct {
	Name             string
	Ends             time.Time
	HasRenewalFailed bool
}

// Backup is how the nightly runs of the server's backups stand: whether the last one that ended
// failed, and when the last complete one ended.
type Backup struct {
	HasLastFailed   bool
	HasComplete     bool
	LastCompleteEnd time.Time
}

// Reach is what the package reaches through the program.
type Reach struct {
	// MinuteRows reads the server's minute rows from a moment on, the oldest first.
	MinuteRows func(ctx context.Context, from time.Time) ([]MinuteRow, error)
	// FileSystems reads the mounted file systems with their growth.
	FileSystems func(ctx context.Context) ([]FileSystem, error)
	// Disks reads what the disks said at the last hourly look.
	Disks func(ctx context.Context) ([]Disk, error)
	// Units answers what the services' last look found of every watched unit.
	Units func(ctx context.Context) ([]Unit, error)
	// Checks reads the site checks of the Admin level that are not paused.
	Checks func(ctx context.Context) ([]Check, error)
	// Certificates reads the certificates the domains and the panel serve.
	Certificates func(ctx context.Context) ([]Certificate, error)
	// FailedSignInsSince adds up the failed sign-ins of every service from a moment on.
	FailedSignInsSince func(ctx context.Context, moment time.Time) (int64, error)
	// Backup reads how the nightly runs of the server's backups stand.
	Backup func(ctx context.Context) (Backup, error)
	// SecurityUpdateSince is when the count at 00:10 first found security updates waiting; zero
	// while none wait.
	SecurityUpdateSince func() time.Time
	// QueueAlert hands a notification to notify, which sends it later.
	QueueAlert func(notify.AlertNotification)
	// PanelAddress is the server's hostname and the panel's address on it, both empty while the
	// panel has no hostname.
	PanelAddress func() (hostname, address string)
}

// Service keeps the rules and the alerts.
type Service struct {
	database *sql.DB
	reach    Reach
	now      func() time.Time

	// heldLock guards heldSince: since which look the state of each rule and subject has been so
	// at every look, counted in memory, so that a restart begins the time anew.
	heldLock  sync.Mutex
	heldSince map[subjectKey]time.Time
	// lookLock lets one look run at a time.
	lookLock sync.Mutex
}

// subjectKey names one subject of one rule.
type subjectKey struct {
	rule    int64
	subject string
}

// New returns the service.
func New(database *sql.DB, reach Reach, now func() time.Time) *Service {
	return &Service{database: database, reach: reach, now: now, heldSince: map[subjectKey]time.Time{}}
}
