// Package figures keeps what the panel measures of the server: once a minute, at the start of a
// minute of the clock, a look reads the machine and writes one row of figures; the ended hours
// are kept as the average and the highest of their minutes; the pages read both back as the
// history of a period.
//
// Where what is:
//
//	figures.go   the figures, the tables, the service and what it reaches through the program
//	machine.go   the read of /proc and /sys
//	look.go      the look every minute, the growth of the counters and the hour rows
//	accounts.go  the accounts' rows and the busy processes the look writes, and their reads
//	sites.go     the sites' day rows from their logs, the minutes their PHP pools were at the limit
//	visitlogs.go the read of the sites' access logs since the place stored for each
//	servers.go   the figures of the web server and the database server
//	disks.go     the hourly look's day rows of the file systems and the disks' health
//	mail.go      the mail the accounts sent and that bounced, and the accounts at the daily limit
//	signins.go   the sign-ins in the journal, and the hand-over of the failed sign-ins
//	history.go   the history of a period: its points, its peak and the figure of now
//	values.go    the values a chart draws of a row's figures
//	old.go       the rows older than they are kept, which the count at 00:10 removes
//
// The clock, the machine's files, the network counters, the logs' list, the two servers' reads, the
// reads of the file systems and the disks, the mail's read and hold, the journal's read of the
// sign-ins with where they go, and the timer come in through New, so every rule here tests
// without a machine.
package figures

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/mailqueue"
	"serverpanel/internal/processes"
	"serverpanel/internal/rootapi"
)

// Figure names one of the figures a look writes, in the unit it is stored in. Every figure is a
// whole number, and one that could not be read in a look is stored as empty.
type Figure int

const (
	// Processor is the share of the processors' time spent working since the look before, in
	// hundredths of a per cent; DiskWait the share spent waiting for the disk.
	Processor Figure = iota
	DiskWait
	// Load is the first figure of /proc/loadavg in hundredths.
	Load
	MemoryUsed
	MemoryTotal
	SwapUsed
	SwapTotal
	// DiskRead, DiskWritten, NetworkReceived and NetworkSent are bytes in a minute: the growth
	// since the look before, by the minutes between the two.
	DiskRead
	DiskWritten
	NetworkReceived
	NetworkSent
	// Requests to the sites in the minute, those answered with an error, the microseconds their
	// answers took and the number of requests that had a time.
	Requests
	Errors
	AnswerMicroseconds
	RequestsWithTime
	BusyWorkers
	IdleWorkers
	DatabaseConnections
	Queries
	SlowQueries
	MailWaiting
	MailFrozen
	MailSent
	MailBounced
	Processes
	figureCount
)

// columnOf is each figure's column in server_minutes. server_hours has two of each, the average
// and the highest, by averageColumn and highestColumn.
var columnOf = [figureCount]string{
	Processor: "processor", DiskWait: "disk_wait", Load: "load",
	MemoryUsed: "memory_used", MemoryTotal: "memory_total", SwapUsed: "swap_used", SwapTotal: "swap_total",
	DiskRead: "disk_read", DiskWritten: "disk_written", NetworkReceived: "network_received", NetworkSent: "network_sent",
	Requests: "requests", Errors: "errors", AnswerMicroseconds: "answer_microseconds", RequestsWithTime: "requests_with_time",
	BusyWorkers: "busy_workers", IdleWorkers: "idle_workers",
	DatabaseConnections: "database_connections", Queries: "queries", SlowQueries: "slow_queries",
	MailWaiting: "mail_waiting", MailFrozen: "mail_frozen", MailSent: "mail_sent", MailBounced: "mail_bounced",
	Processes: "processes",
}

func minuteColumn(figure Figure) string  { return columnOf[figure] }
func averageColumn(figure Figure) string { return columnOf[figure] + "_average" }
func highestColumn(figure Figure) string { return columnOf[figure] + "_highest" }

// columnsOf names a column of every figure, in the order of Figure.
func columnsOf(columnOfFigure func(Figure) string) []string {
	columns := make([]string, 0, figureCount)
	for figure := range figureCount {
		columns = append(columns, columnOfFigure(figure))
	}
	return columns
}

// Figures are the figures of one row; an empty one was not measured.
type Figures [figureCount]sql.NullInt64

// Schema holds the tables of this package, for accounts.UpgradeSchemaTo. A moment is the start
// of its minute or its hour, in seconds since 1970. server_minutes has a row per look, with every
// figure of Figure; server_hours a row per ended hour that had looks, with the average and the
// highest of each figure over its minutes. The tables of the accounts and the events, those of
// the sites, those of the disks and that of the mail follow.
var Schema = tableOf("server_minutes", columnsOf(minuteColumn)) +
	tableOf("server_hours", append(columnsOf(averageColumn), columnsOf(highestColumn)...)) +
	accountSchema + siteSchema + diskSchema + mailSchema

// tableOf is the statement that makes a table of figures: the moment as its key, and every
// column an INTEGER that may be empty.
func tableOf(name string, columns []string) string {
	return "CREATE TABLE " + name + " (\n\tmoment INTEGER PRIMARY KEY,\n\t" +
		strings.Join(columns, " INTEGER,\n\t") + " INTEGER\n) STRICT, WITHOUT ROWID;\n"
}

// Counters are the bytes the server's network interface received and sent since the server
// started.
type Counters struct {
	Received int64
	Sent     int64
}

// Reach is what the package reaches through the program.
type Reach struct {
	// Machine is the machine's files from the root folder on, so that /proc/stat is "proc/stat".
	Machine fs.FS
	// InterfaceCounters reads the counters of the interface that carries the server's address;
	// isThere is false when the server has no such interface.
	InterfaceCounters func(ctx context.Context) (counters Counters, isThere bool, err error)
	// Processors is the number of processors the server has.
	Processors int
	// After waits as time.After does; the look waits with it for the start of the next minute.
	After func(time.Duration) <-chan time.Time
	// LookAtProcesses reads what runs on the server for the look at the moment.
	LookAtProcesses func(ctx context.Context, moment time.Time) (processes.Look, error)
	// VisitLogs lists the access logs of every finished domain and subdomain.
	VisitLogs func(ctx context.Context) ([]VisitLog, error)
	// WebWorkers reads the web server's busy and idle workers from its status page.
	WebWorkers func(ctx context.Context) (logparse.WebWorkers, error)
	// ReadDatabaseStatus reads the database server's figures, without its queries or sizes; a
	// *rootapi.RefusedError of rootapi.CodeUnreachable says it is not installed.
	ReadDatabaseStatus func(ctx context.Context) (rootapi.DatabaseStatus, error)
	// FileSystems reads the mounted file systems on the server's disks, for the hourly look.
	FileSystems func(ctx context.Context) ([]rootapi.FileSystem, error)
	// ReadDiskHealth has every disk say how it is, for the hourly look; a *rootapi.RefusedError
	// of rootapi.CodeUnreachable says smartctl is not installed.
	ReadDiskHealth func(ctx context.Context) (rootapi.DiskHealth, error)
	// LookAtMail reads the mail queue's counts and Exim's log on from the place, and what the
	// accounts sent and what bounced in it.
	LookAtMail func(ctx context.Context, from rootapi.MailLogFields) (mailqueue.Look, error)
	// HoldMail hands over the accounts at the daily limit of mail, by name, after every look
	// that wrote, and those of them that reached it at that look.
	HoldMail func(ctx context.Context, held, newlyHeld []string) error
	// ReadSignIns reads the sign-ins of SSH or of the mailboxes from the journal after a moment;
	// a *rootapi.RefusedError of rootapi.CodeUnreachable says the service is not installed.
	ReadSignIns func(ctx context.Context, fields rootapi.SignInsFields) (rootapi.SignIns, error)
	// NoteSignInFailures hands over failed sign-ins of rootapi.SignInsOfSSH,
	// rootapi.SignInsOfMailboxes or SignInsOfSMTP after the look stored where it stopped.
	NoteSignInFailures func(ctx context.Context, service string, failures []rootapi.SignInFailure) error
	// NoteMailboxSignIns hands over the mailboxes' newest sign-ins that succeeded.
	NoteMailboxSignIns func(ctx context.Context, signedIn []rootapi.SignedIn) error
}

// Service is the look every minute and the history of what it wrote.
type Service struct {
	database *sql.DB
	reach    Reach
	now      func() time.Time
	// lastReading and lastDatabase are what the looks before read of the machine and of the
	// database server; only the goroutine of the look uses them.
	lastReading  machineReading
	lastDatabase *databaseReading
}

// New returns the service.
func New(database *sql.DB, reach Reach, now func() time.Time) *Service {
	return &Service{database: database, reach: reach, now: now}
}

// Processors is the number of processors the server has, which a load is measured against.
func (service *Service) Processors() int {
	return service.reach.Processors
}
