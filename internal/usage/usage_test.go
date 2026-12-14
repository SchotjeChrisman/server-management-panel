package usage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

var ctx = context.Background()

// zone is the server's time zone in these tests.
var zone = time.FixedZone("CET", 3600)

// standIn stands in for the root service: it answers read_bandwidth from the entries of each day
// and count_disk_usage from the homes, and keeps what it was asked.
type standIn struct {
	lock         sync.Mutex
	days         map[string][]rootapi.BandwidthEntry
	failDay      map[string]error
	homes        map[string]rootapi.DiskUsage
	failHome     map[string]error
	fileSystems  []rootapi.FileSystem
	daysRead     []string
	homesCounted []string
}

func newStandIn() *standIn {
	return &standIn{
		days: map[string][]rootapi.BandwidthEntry{}, failDay: map[string]error{},
		homes: map[string]rootapi.DiskUsage{}, failHome: map[string]error{},
	}
}

func (fake *standIn) ReadBandwidth(_ context.Context, fields rootapi.BandwidthFields) (rootapi.Bandwidth, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.daysRead = append(fake.daysRead, fields.Day)
	if err := fake.failDay[fields.Day]; err != nil {
		return rootapi.Bandwidth{}, err
	}
	return rootapi.Bandwidth{Entries: fake.days[fields.Day]}, nil
}

func (fake *standIn) CountDiskUsage(_ context.Context, fields rootapi.UserFields) (rootapi.DiskUsage, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.homesCounted = append(fake.homesCounted, fields.Username)
	if err := fake.failHome[fields.Username]; err != nil {
		return rootapi.DiskUsage{}, err
	}
	return fake.homes[fields.Username], nil
}

func (fake *standIn) ReadFileSystems(context.Context) (rootapi.FileSystems, error) {
	return rootapi.FileSystems{Rows: fake.fileSystems}, nil
}

// clock is the time a test sets.
type clock struct {
	lock   sync.Mutex
	moment time.Time
}

func (clock *clock) Now() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.moment
}

func (clock *clock) set(moment time.Time) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.moment = moment
}

// entries keeps what the watchers of a count were told, one line per job.
type entries struct {
	lock sync.Mutex
	told []string
}

func (entries *entries) watch(what string) steps.Watcher {
	return &entryWatcher{entries: entries, what: what}
}

func (entries *entries) all() []string {
	entries.lock.Lock()
	defer entries.lock.Unlock()
	return append([]string(nil), entries.told...)
}

type entryWatcher struct {
	entries *entries
	what    string
	steps   []string
	line    string
}

func (watcher *entryWatcher) Begin(_ context.Context, _ string, phrases []string) {
	watcher.steps = phrases
	watcher.line = watcher.what + ":"
}

func (watcher *entryWatcher) StepStarts(context.Context, int) bool { return true }

func (watcher *entryWatcher) StepEnded(_ context.Context, position int, output []string, hasFailed bool) {
	result := "done"
	if hasFailed {
		result = "failed"
	}
	watcher.line += " " + watcher.steps[position] + " " + result + " (" + strings.Join(output, " | ") + ");"
}

func (watcher *entryWatcher) End(_ context.Context, hasFailed bool) {
	watcher.entries.lock.Lock()
	defer watcher.entries.lock.Unlock()
	watcher.entries.told = append(watcher.entries.told, watcher.line)
}

type fixture struct {
	t         *testing.T
	database  *sql.DB
	root      *standIn
	clock     *clock
	owners    map[string]Owner
	databases map[string]int64
	machine   fstest.MapFS
	network   string
	entries   *entries
	service   *Service
	// accounts suspends and creates as the panel does.
	accounts *accounts.Service
	// told keeps the messages and mails, each as "to: subject: text".
	told *told
	// The settings the count reads.
	isSuspendingResellers bool
	isOverselling         bool
	partitionPercent      int
	partitionEvery        time.Duration
}

// told keeps what the count sent.
type told struct {
	lock     sync.Mutex
	messages []string
	mails    []string
}

func (told *told) message(receivers []string, subject, text string) {
	told.lock.Lock()
	defer told.lock.Unlock()
	told.messages = append(told.messages, strings.Join(receivers, ", ")+": "+subject+": "+text)
}

func (told *told) mail(to, subject, text string) {
	told.lock.Lock()
	defer told.lock.Unlock()
	told.mails = append(told.mails, to+": "+subject+": "+text)
}

// sent returns the messages and mails sent since the last call.
func (told *told) sent() (messages, mails []string) {
	told.lock.Lock()
	defer told.lock.Unlock()
	messages, mails = told.messages, told.mails
	told.messages, told.mails = nil, nil
	return messages, mails
}

// anySystemUser stands in for the root service of the accounts: every system user is made.
type anySystemUser struct{}

func (anySystemUser) CreateUser(context.Context, string) error { return nil }
func (anySystemUser) DeleteUser(context.Context, string) error { return nil }

// The accounts of every fixture:
//
//	boss     admin
//	hostco   reseller, made by boss
//	alice    user, made by hostco, with alice.example and the pointer alice.example.net
//	bob      user, made by hostco, with bob.example
//	carol    user, made by boss
func newFixture(t *testing.T) *fixture {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := accounts.NewStore(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, Schema); err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{
		t: t, database: database, root: newStandIn(),
		clock: &clock{moment: time.Date(2026, 12, 11, 0, 10, 0, 0, zone)},
		owners: map[string]Owner{
			"alice.example":     {Username: "alice", Domain: "alice.example"},
			"alice.example.net": {Username: "alice", Domain: "alice.example"},
			"bob.example":       {Username: "bob", Domain: "bob.example"},
		},
		databases:        map[string]int64{},
		machine:          fstest.MapFS{},
		network:          "eth0",
		entries:          &entries{},
		told:             &told{},
		partitionPercent: 90,
		partitionEvery:   time.Hour,
	}
	fixture.accounts = accounts.NewService(store, anySystemUser{}, func(string) error { return nil }, fixture.clock.Now)
	reach := Reach{
		NameOwners: func(context.Context) (map[string]Owner, error) { return fixture.owners, nil },
		DatabaseBytes: func(_ context.Context, username string) (int64, error) {
			return fixture.databases[username], nil
		},
		NetworkInterface: func(context.Context) (string, error) { return fixture.network, nil },
		Machine:          fixture.machine,
		SetSuspended:     fixture.accounts.SetSuspendedByPanel,
		SendMessage: func(_ context.Context, receivers []string, subject, text string) error {
			fixture.told.message(receivers, subject, text)
			return nil
		},
		TellAdmins: func(_ context.Context, subject, text string) error {
			fixture.told.message([]string{"every admin"}, subject, text)
			return nil
		},
		SendMail: func(_ context.Context, to, subject, text string) error {
			fixture.told.mail(to, subject, text)
			return nil
		},
		IsSuspendingResellers: func() bool { return fixture.isSuspendingResellers },
		IsOverselling:         func() bool { return fixture.isOverselling },
		PartitionWarning:      func() (int, time.Duration) { return fixture.partitionPercent, fixture.partitionEvery },
	}
	fixture.service = New(database, store, fixture.root, reach, fixture.clock.Now)
	fixture.accounts.CallOnSuspensionByPerson(fixture.service.NoteSuspensionByPerson)
	fixture.accounts.CallToCheckHandingOut(fixture.service.CheckHandingOut)
	fixture.addAccount("boss", accounts.RoleAdmin, "boss")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss")
	fixture.addAccount("alice", accounts.RoleUser, "hostco")
	fixture.addAccount("bob", accounts.RoleUser, "hostco")
	fixture.addAccount("carol", accounts.RoleUser, "boss")
	return fixture
}

// addAccount writes an account without limits; setLimits gives it some.
func (fixture *fixture) addAccount(username string, role accounts.Role, creator string) {
	fixture.t.Helper()
	limits, err := json.Marshal(accounts.UnlimitedLimits())
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, ?, ?, ?, '', ?, '', '', 0, 0, 0)`, username, string(role), creator, username+"@example.com", string(limits))
}

// setLimits gives an account limits.
func (fixture *fixture) setLimits(username string, limits accounts.Limits) {
	fixture.t.Helper()
	stored, err := json.Marshal(limits)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec("UPDATE accounts SET limits = ? WHERE username = ?", string(stored), username)
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

// count runs the count as the panel's minute does.
func (fixture *fixture) count() (hasCounted bool, err error) {
	return fixture.service.CountWhenDue(ctx, fixture.entries.watch)
}

// bandwidthRows returns every bandwidth row as "username domain source day bytes", in order.
func (fixture *fixture) bandwidthRows() []string {
	fixture.t.Helper()
	return fixture.rows("SELECT username || ' ' || domain || ' ' || source || ' ' || day || ' ' || bytes FROM bandwidth_days ORDER BY day, username, domain, source")
}

func (fixture *fixture) rows(query string) []string {
	fixture.t.Helper()
	rows, err := fixture.database.Query(query)
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	var found []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			fixture.t.Fatal(err)
		}
		found = append(found, row)
	}
	if err := rows.Err(); err != nil {
		fixture.t.Fatal(err)
	}
	return found
}

func (fixture *fixture) figures() Figures {
	fixture.t.Helper()
	figures, err := fixture.service.Figures(ctx)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return figures
}

func want[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

func entry(source, username, domain string, bytes int64) rootapi.BandwidthEntry {
	return rootapi.BandwidthEntry{Source: source, Username: username, Domain: domain, Bytes: bytes}
}

func day(year int, month time.Month, dayOfMonth int) time.Time {
	return time.Date(year, month, dayOfMonth, 0, 0, 0, 0, zone)
}

func TestTheDaysToCount(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name        string
		now         time.Time
		lastCounted time.Time
		want        []time.Time
	}{
		{"at 00:10 the day that ended", time.Date(2026, 12, 11, 0, 10, 0, 0, zone), day(2026, 12, 9), []time.Time{day(2026, 12, 10)}},
		{"before 00:10 not yet", time.Date(2026, 12, 11, 0, 9, 59, 0, zone), day(2026, 12, 9), nil},
		{"counted already", time.Date(2026, 12, 11, 15, 0, 0, 0, zone), day(2026, 12, 10), nil},
		{"before 00:10 the day before yesterday that was missed", time.Date(2026, 12, 11, 0, 5, 0, 0, zone), day(2026, 12, 8),
			[]time.Time{day(2026, 12, 9)}},
		{"three missed days, oldest first", time.Date(2026, 12, 11, 8, 0, 0, 0, zone), day(2026, 12, 7),
			[]time.Time{day(2026, 12, 8), day(2026, 12, 9), day(2026, 12, 10)}},
		{"at most seven back", time.Date(2026, 12, 11, 8, 0, 0, 0, zone), day(2026, 11, 1),
			[]time.Time{day(2026, 12, 4), day(2026, 12, 5), day(2026, 12, 6), day(2026, 12, 7), day(2026, 12, 8), day(2026, 12, 9), day(2026, 12, 10)}},
		{"never counted: seven back", time.Date(2026, 12, 3, 8, 0, 0, 0, zone), time.Time{},
			[]time.Time{day(2026, 11, 26), day(2026, 11, 27), day(2026, 11, 28), day(2026, 11, 29), day(2026, 11, 30), day(2026, 12, 1), day(2026, 12, 2)}},
		{"over the turn of a month", time.Date(2027, 1, 1, 0, 10, 0, 0, zone), day(2026, 12, 29),
			[]time.Time{day(2026, 12, 30), day(2026, 12, 31)}},
	} {
		want(t, row.name, daysToCount(row.now, row.lastCounted), row.want)
	}
}

func TestEachKeyGoesToItsAccount(t *testing.T) {
	t.Parallel()
	owners := map[string]Owner{
		"alice.example":     {Username: "alice", Domain: "alice.example"},
		"alice.example.net": {Username: "alice", Domain: "alice.example"},
		"bob.example":       {Username: "bob", Domain: "bob.example"},
	}
	isAccount := map[string]bool{"alice": true, "bob": true}
	rows, dropped := assignBandwidth([]rootapi.BandwidthEntry{
		entry(rootapi.SourceWeb, "", "alice.example", 100),
		entry(rootapi.SourceWeb, "", "alice.example.net", 10),
		entry(rootapi.SourceWeb, "", "gone.example", 7),
		entry(rootapi.SourceFTP, "alice", "alice.example", 20),
		entry(rootapi.SourceFTP, "alice", "bob.example", 3),
		entry(rootapi.SourceFTP, "alice", "", 4),
		entry(rootapi.SourceFTP, "mallory", "bob.example", 9),
		entry(rootapi.SourceMail, "bob", "", 5),
		entry(rootapi.SourceMail, "", "bob.example", 6),
		entry(rootapi.SourceMail, "", "nobody.example", 11),
	}, owners, isAccount)
	want(t, "rows", rows, map[rowKey]int64{
		{"alice", "alice.example", rootapi.SourceWeb}: 110,
		{"alice", "alice.example", rootapi.SourceFTP}: 20,
		{"alice", "", rootapi.SourceFTP}:              7,
		{"bob", "", rootapi.SourceMail}:               5,
		{"bob", "bob.example", rootapi.SourceMail}:    6,
	})
	want(t, "dropped bytes", dropped, int64(7+9+11))
}

func TestACountWritesTheDayAndTheDiskSpace(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-09', 1, 1)")
	fixture.root.days["2026-12-10"] = []rootapi.BandwidthEntry{
		entry(rootapi.SourceWeb, "", "alice.example", 3000),
		entry(rootapi.SourceMail, "", "nobody.example", 1048576),
	}
	fixture.root.homes["alice"] = rootapi.DiskUsage{HomeBytes: 5000, MailBytes: 100, Domains: []rootapi.DomainUsage{{Domain: "alice.example", Bytes: 4000}}}
	fixture.root.homes["bob"] = rootapi.DiskUsage{HomeBytes: 2000}
	fixture.databases["alice"] = 700

	hasCounted, err := fixture.count()
	if err != nil || !hasCounted {
		t.Fatalf("the count answered %t, %v", hasCounted, err)
	}
	want(t, "bandwidth rows", fixture.bandwidthRows(), []string{"alice alice.example web 2026-12-10 3000"})
	want(t, "disk rows", fixture.rows("SELECT username || ' ' || at_least || ' ' || home_bytes || ' ' || mail_bytes || ' ' || database_bytes FROM disk_usage ORDER BY username"),
		[]string{"alice 0 5000 100 700", "bob 0 2000 0 0", "boss 0 0 0 0", "carol 0 0 0 0", "hostco 0 0 0 0"})
	want(t, "domain rows", fixture.rows("SELECT username || ' ' || domain || ' ' || bytes FROM disk_usage_domains"), []string{"alice alice.example 4000"})
	want(t, "entries", fixture.entries.all(), []string{
		"Count usage of 2026-12-10: Read the logs done (Counted 0 MB for 1 account. | 1 MB (1048576 bytes) matched no account and was left out.);" +
			" Count disk space done (Counted the disk space of 5 accounts.); Apply the limits done ();",
	})
	want(t, "days", fixture.rows("SELECT day || ' ' || logs_read || ' ' || counted FROM usage_days ORDER BY day"), []string{"2026-12-09 1 1", "2026-12-10 1 1"})
}

// A day's rows are written once: a count of the day done again keeps them, even when the logs
// it would read are empty by then.
func TestADayCountedTwiceKeepsItsRows(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-09', 1, 1)")
	fixture.root.days["2026-12-10"] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "bob.example", 50)}
	fixture.root.failHome["carol"] = errors.New("the home folder is not a folder of the account")
	if _, err := fixture.count(); err == nil {
		t.Fatal("the count with a failing home answered no error")
	}
	first := fixture.bandwidthRows()

	// A new start of the panel counts the day again, since its disk step failed.
	fixture.root.days["2026-12-10"] = nil
	delete(fixture.root.failHome, "carol")
	again := New(fixture.database, fixture.service.accounts, fixture.root, fixture.service.reach, fixture.clock.Now)
	if _, err := again.CountWhenDue(ctx, fixture.entries.watch); err != nil {
		t.Fatal(err)
	}
	want(t, "rows after the second count", fixture.bandwidthRows(), first)
	want(t, "rows", first, []string{"bob bob.example web 2026-12-10 50"})
	want(t, "days read by the root service", fixture.root.daysRead, []string{"2026-12-10"})
	entries := fixture.entries.all()
	if len(entries) != 2 || !strings.Contains(entries[1], "Read the logs done (The logs of 2026-12-10 were read by an earlier count.)") {
		t.Errorf("the second count's entry is %q", entries)
	}
}

// A count that failed is not tried again every minute: the next night or the next start does it.
func TestAFailedCountWaitsForTheNextNight(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-09', 1, 1)")
	fixture.root.failDay["2026-12-10"] = errors.New("the root service is not reached")
	if _, err := fixture.count(); err == nil {
		t.Fatal("the failed count answered no error")
	}
	fixture.clock.set(time.Date(2026, 12, 11, 0, 11, 0, 0, zone))
	if hasCounted, err := fixture.count(); hasCounted || err != nil {
		t.Errorf("the minute after a failed count counted again: %t, %v", hasCounted, err)
	}

	delete(fixture.root.failDay, "2026-12-10")
	fixture.root.days["2026-12-11"] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "bob.example", 9)}
	fixture.root.days["2026-12-10"] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "bob.example", 8)}
	fixture.clock.set(time.Date(2026, 12, 12, 0, 10, 0, 0, zone))
	if _, err := fixture.count(); err != nil {
		t.Fatal(err)
	}
	want(t, "days read", fixture.root.daysRead, []string{"2026-12-10", "2026-12-10", "2026-12-11"})
	want(t, "rows", fixture.bandwidthRows(), []string{"bob bob.example web 2026-12-10 8", "bob bob.example web 2026-12-11 9"})
}

// When the panel was off, the days it missed are counted first, oldest first; only the newest
// counts disk space.
func TestTheDaysMissedWhileThePanelWasOff(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-07', 1, 1)")
	for _, missed := range []string{"2026-12-08", "2026-12-09", "2026-12-10"} {
		fixture.root.days[missed] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "alice.example", 1)}
	}
	fixture.clock.set(time.Date(2026, 12, 11, 9, 30, 0, 0, zone))
	if _, err := fixture.count(); err != nil {
		t.Fatal(err)
	}
	want(t, "days read", fixture.root.daysRead, []string{"2026-12-08", "2026-12-09", "2026-12-10"})
	want(t, "homes counted", len(fixture.root.homesCounted), 5)
	entries := fixture.entries.all()
	if len(entries) != 3 {
		t.Fatalf("the count wrote %d entries, want 3: %q", len(entries), entries)
	}
	for position, entry := range entries {
		hasDisk := strings.Contains(entry, phraseCountDisk)
		if hasDisk != (position == 2) {
			t.Errorf("entry %d counts disk space %t: %q", position, hasDisk, entry)
		}
	}
	want(t, "first entry", strings.HasPrefix(entries[0], "Count usage of 2026-12-08:"), true)
}

// A domain that changed its account counts for the account that had it when its day was counted.
func TestADomainThatChangedItsAccount(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-09', 1, 1)")
	fixture.root.days["2026-12-10"] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "bob.example", 10)}
	if _, err := fixture.count(); err != nil {
		t.Fatal(err)
	}
	fixture.owners["bob.example"] = Owner{Username: "carol", Domain: "bob.example"}
	fixture.root.days["2026-12-11"] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "bob.example", 20)}
	fixture.clock.set(time.Date(2026, 12, 12, 0, 10, 0, 0, zone))
	if _, err := fixture.count(); err != nil {
		t.Fatal(err)
	}
	figures := fixture.figures()
	want(t, "bob", figures.Of("bob").Bandwidth, Figure{Bytes: 10})
	want(t, "carol", figures.Of("carol").Bandwidth, Figure{Bytes: 20})
	carols, err := fixture.service.DomainFigures(ctx, "carol")
	if err != nil {
		t.Fatal(err)
	}
	want(t, "carol's bob.example", carols["bob.example"].Bandwidth, Figure{Bytes: 20})
}

// A walk that stopped at a bound is stored as at least what the home takes and fails the step
// with the account's name; a count that failed otherwise keeps the old figure. The other
// accounts are counted either way.
func TestTheDiskSpaceOfAHomeTooLargeAndOfAFailedCount(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-09', 1, 1)")
	fixture.exec("INSERT INTO disk_usage VALUES ('bob', 1, 0, 900, 0, 0)")
	fixture.root.homes["alice"] = rootapi.DiskUsage{HomeBytes: 40 << 30, IsPartial: true}
	fixture.root.failHome["bob"] = errors.New("the home folder is not a folder of the account")
	fixture.root.homes["carol"] = rootapi.DiskUsage{HomeBytes: 300}
	_, err := fixture.count()
	if err == nil || !strings.Contains(err.Error(), "the disk space of alice, bob was not counted whole") {
		t.Errorf("the count answered %v", err)
	}
	figures := fixture.figures()
	want(t, "alice", figures.Of("alice").Disk, Figure{Bytes: 40 << 30, IsAtLeast: true})
	want(t, "alice's text", figures.Of("alice").Disk.Text(), "at least 40 GB")
	want(t, "bob", figures.Of("bob").Disk, Figure{Bytes: 900})
	want(t, "carol", figures.Of("carol").Disk, Figure{Bytes: 300})
	want(t, "the day stays not counted", fixture.rows("SELECT day || ' ' || counted FROM usage_days WHERE day = '2026-12-10'"), []string{"2026-12-10 0"})
}

// A reseller's figure is its own plus that of its users; an admin's is its own; the server's
// total is every account's own once.
func TestTheFiguresOfAResellerAndOfTheServer(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.clock.set(time.Date(2026, 12, 20, 12, 0, 0, 0, zone))
	for _, row := range []struct {
		username, day string
		bytes         int64
	}{
		{"hostco", "2026-12-01", 1}, {"alice", "2026-12-19", 10}, {"bob", "2026-12-05", 100},
		{"carol", "2026-12-31", 1000}, {"boss", "2026-12-10", 10000}, {"alice", "2026-11-30", 100000},
	} {
		fixture.exec("INSERT INTO bandwidth_days VALUES (?, '', 'web', ?, ?)", row.username, row.day, row.bytes)
	}
	fixture.exec("INSERT INTO disk_usage VALUES ('alice', 1, 1, 5, 0, 2)")
	fixture.exec("INSERT INTO disk_usage VALUES ('hostco', 1, 0, 20, 0, 0)")
	figures := fixture.figures()
	want(t, "hostco", figures.Of("hostco"), Usage{Bandwidth: Figure{Bytes: 111}, Disk: Figure{Bytes: 27, IsAtLeast: true}})
	want(t, "alice", figures.Of("alice"), Usage{Bandwidth: Figure{Bytes: 10}, Disk: Figure{Bytes: 7, IsAtLeast: true}})
	want(t, "boss", figures.Of("boss"), Usage{Bandwidth: Figure{Bytes: 10000}})
	want(t, "total", figures.Total(), Usage{Bandwidth: Figure{Bytes: 11111}, Disk: Figure{Bytes: 27, IsAtLeast: true}})
}

// From 23:59 on a month's last day to 00:10 on the 1st the figures start again at zero, and the
// count at 00:10 adds the last day to the old month.
func TestTheFiguresStartAgainEachMonth(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-30', 1, 1)")
	fixture.exec("INSERT INTO bandwidth_days VALUES ('bob', 'bob.example', 'web', '2026-12-30', 70)")
	fixture.clock.set(time.Date(2026, 12, 31, 23, 59, 0, 0, zone))
	want(t, "on the last day", fixture.figures().Of("bob").Bandwidth, Figure{Bytes: 70})

	fixture.root.days["2026-12-31"] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "bob.example", 5)}
	fixture.clock.set(time.Date(2027, 1, 1, 0, 10, 0, 0, zone))
	if _, err := fixture.count(); err != nil {
		t.Fatal(err)
	}
	want(t, "on the 1st", fixture.figures().Of("bob").Bandwidth, Figure{})
	want(t, "the rows", fixture.bandwidthRows(), []string{"bob bob.example web 2026-12-30 70", "bob bob.example web 2026-12-31 5"})
}

// A catch-up over the turn of a month gives each day to its own month.
func TestACatchUpOverTheTurnOfAMonth(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-29', 1, 1)")
	for _, missed := range []string{"2026-12-30", "2026-12-31", "2027-01-01"} {
		fixture.root.days[missed] = []rootapi.BandwidthEntry{entry(rootapi.SourceWeb, "", "bob.example", 1)}
	}
	fixture.clock.set(time.Date(2027, 1, 2, 7, 0, 0, 0, zone))
	if _, err := fixture.count(); err != nil {
		t.Fatal(err)
	}
	want(t, "January", fixture.figures().Of("bob").Bandwidth, Figure{Bytes: 1})
	want(t, "days read", fixture.root.daysRead, []string{"2026-12-30", "2026-12-31", "2027-01-01"})
}

// Bandwidth rows older than 400 days go with the count.
func TestOldRowsGoWithTheCount(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2026-12-09', 1, 1)")
	fixture.exec("INSERT INTO usage_days (day, logs_read, counted) VALUES ('2025-11-05', 1, 1)")
	fixture.exec("INSERT INTO bandwidth_days VALUES ('bob', '', 'web', '2025-11-05', 1)")
	fixture.exec("INSERT INTO bandwidth_days VALUES ('bob', '', 'web', '2025-11-06', 2)")
	if _, err := fixture.count(); err != nil {
		t.Fatal(err)
	}
	want(t, "rows", fixture.bandwidthRows(), []string{"bob  web 2025-11-06 2"})
	want(t, "days", fixture.rows("SELECT day FROM usage_days ORDER BY day"), []string{"2026-12-09", "2026-12-10"})
}

const networkDevices = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:  123456     100    0    0    0     0          0         0   123456     100    0    0    0     0       0          0
  eth0: %d    2000    0    0    0     0          0         0 %d    3000    0    0    0     0       0          0
`

func (fixture *fixture) readNetwork(received, sent int64) {
	fixture.t.Helper()
	fixture.machine["proc/net/dev"] = &fstest.MapFile{Data: fmt.Appendf(nil, networkDevices, received, sent)}
	if err := fixture.service.LookAtNetwork(ctx); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) networkThisMonth() Counters {
	fixture.t.Helper()
	name, counted, err := fixture.service.NetworkThisMonth(ctx)
	if err != nil || name != "eth0" {
		fixture.t.Fatalf("the network this month is %q, %v", name, err)
	}
	return counted
}

// The month's row grows by what the counters grew; a counter that fell was reset by a restart
// and counts from zero; the first reading of a month grows from the last one of the month before.
func TestTheNetworkCountersOverARestart(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.clock.set(time.Date(2026, 12, 31, 23, 58, 0, 0, zone))
	fixture.readNetwork(1000, 5000)
	want(t, "the first reading", fixture.networkThisMonth(), Counters{})
	fixture.readNetwork(1500, 5200)
	want(t, "after growth", fixture.networkThisMonth(), Counters{Received: 500, Sent: 200})
	fixture.readNetwork(300, 100)
	want(t, "after a restart", fixture.networkThisMonth(), Counters{Received: 800, Sent: 300})

	fixture.clock.set(time.Date(2027, 1, 1, 0, 1, 0, 0, zone))
	fixture.readNetwork(400, 160)
	want(t, "the new month", fixture.networkThisMonth(), Counters{Received: 100, Sent: 60})
	fixture.clock.set(time.Date(2026, 12, 31, 23, 59, 0, 0, zone))
	want(t, "the old month", fixture.networkThisMonth(), Counters{Received: 800, Sent: 300})
}

// InterfaceCounters answers the kernel's counters of the counted interface as they stand,
// without adding anything to the month: the monitoring's look works out its own growth.
func TestInterfaceCountersAnswerTheKernelsCounters(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.machine["proc/net/dev"] = &fstest.MapFile{Data: fmt.Appendf(nil, networkDevices, 1000, 5000)}
	name, reading, err := fixture.service.InterfaceCounters(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the interface", name, "eth0")
	want(t, "the counters", reading, Counters{Received: 1000, Sent: 5000})
	want(t, "the month", fixture.networkThisMonth(), Counters{})

	delete(fixture.machine, "proc/net/dev")
	if _, _, err := fixture.service.InterfaceCounters(ctx); err == nil {
		t.Error("the counters were answered without /proc/net/dev")
	}
}

func TestNetworkDevicesWithoutTheirForm(t *testing.T) {
	t.Parallel()
	devices := parseNetworkDevices("title\ntitle\n  eth0: 1 2 3\n  eth1 1 2 3 4 5 6 7 8 9 10\n  eth2: x 2 3 4 5 6 7 8 9 10\n  eth3: 7 0 0 0 0 0 0 0 9 0 0 0 0 0 0 0\n")
	want(t, "devices", devices, map[string]Counters{"eth3": {Received: 7, Sent: 9}})
}

func TestUsePercentRoundsUp(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		used, available uint64
		want            int
	}{
		{0, 100, 0}, {21, 79, 21}, {211, 789, 22}, {1, 999, 1}, {100, 0, 100}, {0, 0, 0},
	} {
		got := UsePercent(rootapi.FileSystem{UsedBytes: row.used, AvailableBytes: row.available, SizeBytes: row.used + row.available + 50})
		want(t, fmt.Sprintf("%d used and %d available", row.used, row.available), got, row.want)
	}
}

func TestAFigureAgainstItsLimit(t *testing.T) {
	t.Parallel()
	limit := accounts.Limit{Value: 50 * 1024}
	want(t, "with a limit", Figure{Bytes: 18*1<<30 + 400<<20}.OfLimitText(limit), "18.3 GB of 50 GB")
	want(t, "unlimited", Figure{Bytes: 640 << 20}.OfLimitText(accounts.Limit{Unlimited: true}), "640 MB")
	want(t, "at least", Figure{Bytes: 38 << 30, IsAtLeast: true}.OfLimitText(limit), "at least 38 GB of 50 GB")
}
