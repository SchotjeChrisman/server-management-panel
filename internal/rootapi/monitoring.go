package rootapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"
)

// The operations of monitoring read what only root may read: every process, MariaDB's figures,
// Exim's queue and main log, the journal's sign-ins and the disks' own reports. Four change: a
// process stopped, a query stopped, queued mail sent on or removed, and the accounts held from
// sending. One of them that is not done answers with a code alone in Error and the reason in
// Output: CodeInvalid, CodeMissing for a process, query or message that is not there,
// CodeUnreachable for a service that is not installed, CodeBusy when a read of the same kind runs
// already, and CodeFailed.
//
// read_processes and read_mail_queue are conversations, as read_bandwidth is: the request;
// {"ok":true} once the read may run, or a refusal; then {"processes":[...]} or {"messages":[...]}
// lines of at most MaxEntriesPerLine entries and MaxListBytes bytes of entries; last
// {"ok":true,"end":true,"result":<ProcessCount or MailQueueCount>}, or a refusal.
//
// The other reads answer in one line. Each of their lists has a cap of entries, and the read stops
// adding entries before the one that would take its lists together past MaxListBytes of JSON, so
// an answer stays far below MaxAnswerBytes.

const (
	// MaxListBytes bounds the entries of one line: the lists of a one-line answer together, or the
	// entries of one line of a conversation.
	MaxListBytes = 100000
	// MaxEntriesPerLine bounds the processes or messages of one line of a conversation.
	MaxEntriesPerLine = 200
)

// MonitoringReadWait is how long the web part waits for one of the reads, or for each line of the
// two that are conversations.
const MonitoringReadWait = 20 * time.Second

// DiskHealthAnswerWait is how long the web part waits for read_disk_health: it starts the smart
// unit of up to 16 disks one after the other and gives each 30 seconds.
const DiskHealthAnswerWait = 500 * time.Second

// ProcessEntry is one process of read_processes. User is the system user's name when it follows
// the rule of the Processes page and empty otherwise; Command is the command line cut at
// MaxCommandBytes with every byte that is not printable ASCII written "?".
type ProcessEntry struct {
	ID             int64  `json:"id"`
	Start          int64  `json:"start"`
	Uid            uint32 `json:"uid"`
	User           string `json:"user"`
	IsPanelAccount bool   `json:"is_panel_account"`
	Ticks          int64  `json:"ticks"`
	ResidentBytes  int64  `json:"resident_bytes"`
	WrittenBytes   int64  `json:"written_bytes"`
	Command        string `json:"command"`
}

// MaxCommandBytes bounds a process's command line in an entry.
const MaxCommandBytes = 200

// ProcessCount is the result that ends read_processes: how many processes were counted, whether
// the time for the count ran out first, and the count per real uid, the most first, for at most
// MaxCountedUids uids.
type ProcessCount struct {
	Counted    int        `json:"counted"`
	IsCountCut bool       `json:"is_count_cut"`
	PerUid     []UidCount `json:"per_uid"`
}

// MaxCountedUids bounds the counts per uid of read_processes.
const MaxCountedUids = 2000

// UidCount is how many processes run as one real uid.
type UidCount struct {
	Uid       uint32 `json:"uid"`
	Processes int    `json:"processes"`
}

// Processes is what ReadProcesses read.
type Processes struct {
	Entries []ProcessEntry
	ProcessCount
}

// ReadProcesses reads every process of the server: all are counted, the
// monitorrules.MaxListedProcesses with the most processor time are listed.
func (client Client) ReadProcesses(ctx context.Context) (Processes, error) {
	var processes Processes
	result, err := client.waiting(MonitoringReadWait).listing(ctx, ReadProcesses, NoFields{}, func(line Line) bool {
		if !line.IsProcesses() {
			return false
		}
		processes.Entries = append(processes.Entries, line.Processes...)
		return true
	})
	if err != nil {
		return Processes{}, err
	}
	if err := json.Unmarshal(result, &processes.ProcessCount); err != nil {
		return Processes{}, fmt.Errorf("read the root service's result: %w", err)
	}
	return processes, nil
}

// StopProcessFields are the fields of stop_process: a process of the account, by its pid and its
// start.
type StopProcessFields struct {
	Username string `json:"username"`
	ID       int64  `json:"pid"`
	Start    int64  `json:"start"`
}

// StopProcess sends the process SIGTERM and, when it is still there 5 seconds later, SIGKILL, as
// the account.
func (client Client) StopProcess(ctx context.Context, fields StopProcessFields) ([]string, error) {
	return client.change(ctx, StopProcess, fields)
}

// DatabaseStatusFields are the fields of read_database_status: with Sizes the databases' sizes
// are read in place of the queries that run.
type DatabaseStatusFields struct {
	Sizes bool `json:"sizes"`
}

// DatabaseStatus is the result of read_database_status: MariaDB's figures, and either the queries
// that run (the longest running first, at most MaxRunningQueries, and how many ran in all) or the
// sizes of the databases whose names pass the name rule (the largest first, at most
// MaxDatabaseSizes).
type DatabaseStatus struct {
	ThreadsConnected      int64          `json:"threads_connected"`
	Questions             int64          `json:"questions"`
	SlowQueries           int64          `json:"slow_queries"`
	UptimeSeconds         int64          `json:"uptime_seconds"`
	MaxConnections        int64          `json:"max_connections"`
	LongQueryMicroseconds int64          `json:"long_query_microseconds"`
	Queries               []RunningQuery `json:"queries"`
	QueriesRunning        int            `json:"queries_running"`
	Sizes                 []SchemaSize   `json:"sizes"`
}

const (
	MaxRunningQueries = 200
	MaxDatabaseSizes  = 500
	// MaxQueryTextBytes bounds the text of a running query.
	MaxQueryTextBytes = 200
)

// RunningQuery is a statement that runs. User, Database and Query are cut and written in
// printable ASCII, every other byte as "?"; Database is empty without one.
type RunningQuery struct {
	ID       int64  `json:"id"`
	User     string `json:"user"`
	Database string `json:"database"`
	Seconds  int64  `json:"seconds"`
	Query    string `json:"query"`
}

// SchemaSize is MariaDB's estimate of one database.
type SchemaSize struct {
	Name   string `json:"name"`
	Tables int64  `json:"tables"`
	Bytes  int64  `json:"bytes"`
}

// ReadDatabaseStatus reads MariaDB's figures with its queries or its sizes.
func (client Client) ReadDatabaseStatus(ctx context.Context, fields DatabaseStatusFields) (DatabaseStatus, error) {
	return read[DatabaseStatus](ctx, client.waiting(MonitoringReadWait), ReadDatabaseStatus, fields)
}

// StopDatabaseQueryFields are the fields of stop_database_query: the ID of a running statement of
// a database user the panel made.
type StopDatabaseQueryFields struct {
	ID int64 `json:"id"`
}

// StopDatabaseQuery ends the statement, not its connection.
func (client Client) StopDatabaseQuery(ctx context.Context, fields StopDatabaseQueryFields) ([]string, error) {
	return client.change(ctx, StopDatabaseQuery, fields)
}

// QueuedMessage is a message of read_mail_queue. Sender and Recipients are cut at MaxAddressBytes
// and written in printable ASCII; Sender is empty for the empty sender. Recipients holds at most
// MaxListedRecipients of the RecipientCount that are not delivered yet. Why is one of the Why
// codes.
type QueuedMessage struct {
	ID             string   `json:"id"`
	AgeMinutes     int64    `json:"age_minutes"`
	SizeBytes      int64    `json:"size_bytes"`
	Sender         string   `json:"sender"`
	IsFrozen       bool     `json:"is_frozen"`
	Recipients     []string `json:"recipients"`
	RecipientCount int      `json:"recipient_count"`
	Why            string   `json:"why"`
}

const (
	MaxAddressBytes     = 256
	MaxListedRecipients = 5
)

// Why a message waits, read from the last lines of its own log by fixed words.
const (
	WhyFrozenBounce = "frozen_bounce"
	WhyFrozen       = "frozen"
	WhyNoAnswer     = "no_answer"
	WhyTryLater     = "try_later"
	WhyWaiting      = "waiting"
	WhyNotTried     = "not_tried"
	WhyOther        = "other"
)

// MailQueueCount is the result that ends read_mail_queue: Exim's own count of the queue, of which
// at most monitorrules.MaxListedMessages were listed.
type MailQueueCount struct {
	Waiting int `json:"waiting"`
}

// MailQueue is what ReadMailQueue read.
type MailQueue struct {
	Messages []QueuedMessage
	MailQueueCount
}

// ReadMailQueue reads Exim's queue.
func (client Client) ReadMailQueue(ctx context.Context) (MailQueue, error) {
	var queue MailQueue
	result, err := client.waiting(MonitoringReadWait).listing(ctx, ReadMailQueue, NoFields{}, func(line Line) bool {
		if !line.IsMessages() {
			return false
		}
		queue.Messages = append(queue.Messages, line.Messages...)
		return true
	})
	if err != nil {
		return MailQueue{}, err
	}
	if err := json.Unmarshal(result, &queue.MailQueueCount); err != nil {
		return MailQueue{}, fmt.Errorf("read the root service's result: %w", err)
	}
	return queue, nil
}

// QueuedMailFields are the fields of send_queued_mail and remove_queued_mail: 1 to
// monitorrules.MaxTickedRows numbers of messages in the queue, none twice.
type QueuedMailFields struct {
	IDs []string `json:"ids"`
}

// SendQueuedMail has Exim try each message again now, each in a unit of its own.
func (client Client) SendQueuedMail(ctx context.Context, fields QueuedMailFields) ([]string, error) {
	return client.change(ctx, SendQueuedMail, fields)
}

// RemoveQueuedMail removes the messages for good and tells nobody.
func (client Client) RemoveQueuedMail(ctx context.Context, fields QueuedMailFields) ([]string, error) {
	return client.change(ctx, RemoveQueuedMail, fields)
}

// MailHoldsFields are the fields of write_mail_holds: every account that is held from sending, at
// most MaxMailHolds, none twice.
type MailHoldsFields struct {
	Usernames []string `json:"usernames"`
}

// MaxMailHolds bounds the accounts of write_mail_holds.
const MaxMailHolds = 10000

// WriteMailHolds writes Exim's held file with the accounts, which Exim reads at each message.
func (client Client) WriteMailHolds(ctx context.Context, fields MailHoldsFields) ([]string, error) {
	return client.change(ctx, WriteMailHolds, fields)
}

// MailLogFields are the fields of read_mail_log: where the last read stopped. With Inode 0 the
// read takes nothing and answers the log's end.
type MailLogFields struct {
	Inode  uint64 `json:"inode"`
	Offset int64  `json:"offset"`
}

// MailLog is the result of read_mail_log, oldest first: where to read on, whether more is left
// there, and three lists of at most MaxMailLogEntries each.
type MailLog struct {
	Inode          uint64          `json:"inode"`
	Offset         int64           `json:"offset"`
	HasMore        bool            `json:"has_more"`
	Arrivals       []MailSent      `json:"arrivals"`
	Bounces        []MailBounce    `json:"bounces"`
	SignInFailures []SignInFailure `json:"sign_in_failures"`
}

const (
	MaxMailLogEntries = 500
	// MaxRecipientsCounted bounds the recipients one arrival counts.
	MaxRecipientsCounted = 1000
)

// MailSent is a message an account sent: its number, the username or domain its arrival line
// counts for, and its recipients.
type MailSent struct {
	MomentUnix int64  `json:"moment_unix"`
	Message    string `json:"message"`
	Key        string `json:"key"`
	Recipients int    `json:"recipients"`
}

// MailBounce is an address Exim gave up of the message.
type MailBounce struct {
	MomentUnix int64  `json:"moment_unix"`
	Message    string `json:"message"`
}

// SignInFailure is a failed sign-in: its moment in microseconds since 1970, the address as
// netip.Addr.String writes it, the tries the line counts, and the name typed when it passes
// monitorrules.IsKeptSignInName, else empty.
type SignInFailure struct {
	MomentMicro int64  `json:"moment_micro"`
	Address     string `json:"address"`
	Tries       int    `json:"tries"`
	Name        string `json:"name"`
}

// ReadMailLog reads Exim's main log on from where the last read stopped.
func (client Client) ReadMailLog(ctx context.Context, fields MailLogFields) (MailLog, error) {
	return read[MailLog](ctx, client.waiting(MonitoringReadWait), ReadMailLog, fields)
}

// The services of read_sign_ins.
const (
	SignInsOfSSH       = "ssh"
	SignInsOfMailboxes = "mailboxes"
)

// SignInsFields are the fields of read_sign_ins: the service and the moment, in microseconds
// since 1970, after which lines are read.
type SignInsFields struct {
	Service    string `json:"service"`
	SinceMicro int64  `json:"since"`
}

// SignIns is the result of read_sign_ins, oldest first: at most MaxSignInEntries failures, for
// mailboxes at most MaxSignInEntries names that signed in with the newest moment of each, whether
// more is left, and the moment of the last line taken, which the next read goes on after.
type SignIns struct {
	Failures        []SignInFailure `json:"failures"`
	SignedIn        []SignedIn      `json:"signed_in"`
	HasMore         bool            `json:"has_more"`
	LastMomentMicro int64           `json:"last_moment_micro"`
}

// MaxSignInEntries bounds each list of read_sign_ins.
const MaxSignInEntries = 500

// SignedIn is a mailbox's newest sign-in that succeeded. The name passed
// monitorrules.IsKeptSignInName.
type SignedIn struct {
	MomentMicro int64  `json:"moment_micro"`
	Name        string `json:"name"`
}

// ReadSignIns reads the failed sign-ins of the SSH server or of the mailboxes from the journal.
func (client Client) ReadSignIns(ctx context.Context, fields SignInsFields) (SignIns, error) {
	return read[SignIns](ctx, client.waiting(MonitoringReadWait), ReadSignIns, fields)
}

// DiskHealth is the result of read_disk_health: the disks that answered a health word, at most
// monitorrules.MaxDisks, by name.
type DiskHealth struct {
	Disks []Disk `json:"disks"`
}

// Disk is what one disk says of itself. Model is cut at MaxDiskModelBytes and written in printable
// ASCII; a figure the disk did not give is null.
type Disk struct {
	Name          string `json:"name"`
	Model         string `json:"model"`
	SizeBytes     *int64 `json:"size_bytes"`
	IsGood        bool   `json:"is_good"`
	TemperatureC  *int64 `json:"temperature_c"`
	PoweredOnHour *int64 `json:"powered_on_hours"`
	BadSectors    *int64 `json:"bad_sectors"`
}

// MaxDiskModelBytes bounds a disk's model.
const MaxDiskModelBytes = 100

// ReadDiskHealth has smartctl read every disk.
func (client Client) ReadDiskHealth(ctx context.Context) (DiskHealth, error) {
	return read[DiskHealth](ctx, client.waiting(DiskHealthAnswerWait), ReadDiskHealth, NoFields{})
}

// listing holds a conversation that sends parts and ends with a result: every line before the end
// goes to take, which says whether it was a part.
func (client Client) listing(ctx context.Context, operation Operation, fields any, take func(Line) bool) ([]byte, error) {
	talk, _, err := client.converse(ctx, operation, fields)
	if err != nil {
		return nil, err
	}
	defer talk.close()
	for {
		line, err := talk.read(ctx)
		if err != nil {
			return nil, err
		}
		if !line.IsAnswer() {
			if !take(line) {
				return nil, errors.New("the root service sent a line of another kind")
			}
			continue
		}
		if err := endOfConversation(line); err != nil {
			return nil, err
		}
		return line.Result, nil
	}
}
