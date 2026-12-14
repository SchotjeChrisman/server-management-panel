package firewall

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// failuresAt are count failed sign-ins of one try from an address at the moment, as a read of the
// root service answers them.
func failuresAt(address string, moment time.Time, count int, name string) []rootapi.SignInFailure {
	var failures []rootapi.SignInFailure
	for range count {
		failures = append(failures, rootapi.SignInFailure{MomentMicro: moment.UnixMicro(), Address: address, Tries: 1, Name: name})
	}
	return failures
}

func (fixture *fixture) note(t *testing.T, kind Kind, failures []rootapi.SignInFailure) {
	t.Helper()
	if err := fixture.service.NoteFailures(ctx, kind, failures, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
}

func (fixture *fixture) attempts(t *testing.T) SignInAttempts {
	t.Helper()
	attempts, err := fixture.service.SignInAttempts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return attempts
}

func (fixture *fixture) storedFailures(t *testing.T) []string {
	t.Helper()
	rows, err := fixture.service.database.Query("SELECT service, address, name, tries FROM sign_in_failures ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var stored []string
	for rows.Next() {
		var service, address, name string
		var tries int
		if err := rows.Scan(&service, &address, &name, &tries); err != nil {
			t.Fatal(err)
		}
		stored = append(stored, fmt.Sprintf("%s %s %q %d", service, address, name, tries))
	}
	return stored
}

func (fixture *fixture) addAccounts(t *testing.T, usernames ...string) {
	t.Helper()
	for _, username := range usernames {
		const statement = "INSERT INTO accounts VALUES (?, 'admin', ?, '', '', '{}', '', '', 0, 0, 0)"
		if _, err := fixture.service.database.Exec(statement, username, username); err != nil {
			t.Fatal(err)
		}
	}
}

// Rule: schema step 11 builds both tables again on a file of schema 10: every row is kept, a
// failure with one try and no name; both indexes are there; the three new services are taken and
// another one is refused; the file is at version 11.
func TestTheSchemaStepBuildsTheTablesAgain(t *testing.T) {
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := accounts.NewStore(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, 10, Schema); err != nil {
		t.Fatal(err)
	}
	const filled = `INSERT INTO sign_in_failures (service, address, moment) VALUES ('panel', '192.0.2.1', 100), ('ftp', '192.0.2.2', 200);
		INSERT INTO blocked_addresses (address, kind, blocked_by, until) VALUES
			('192.0.2.10', 'hand', 'chris', 1000), ('192.0.2.11', 'panel', '', 2000), ('192.0.2.12', 'ftp', '', 3000)`
	if _, err := database.Exec(filled); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, 11, MonitoringSchema); err != nil {
		t.Fatal(err)
	}
	failures := rowsAsText(t, database.Query, "SELECT service, address, moment, name, tries FROM sign_in_failures ORDER BY moment")
	if want := []string{"panel 192.0.2.1 100  1", "ftp 192.0.2.2 200  1"}; !reflect.DeepEqual(failures, want) {
		t.Errorf("the failures are %q, want %q", failures, want)
	}
	blocks := rowsAsText(t, database.Query, "SELECT address, kind, blocked_by, until FROM blocked_addresses ORDER BY address")
	if want := []string{"192.0.2.10 hand chris 1000", "192.0.2.11 panel  2000", "192.0.2.12 ftp  3000"}; !reflect.DeepEqual(blocks, want) {
		t.Errorf("the blocks are %q, want %q", blocks, want)
	}
	indexes := rowsAsText(t, database.Query, "SELECT name FROM pragma_index_list('sign_in_failures') ORDER BY name")
	if want := []string{"sign_in_failures_by_address", "sign_in_failures_by_moment"}; !reflect.DeepEqual(indexes, want) {
		t.Errorf("the indexes are %q, want %q", indexes, want)
	}
	for index, kind := range []Kind{KindSSH, KindMailboxes, KindSMTP} {
		if _, err := database.Exec("INSERT INTO sign_in_failures (service, address, moment, name, tries) VALUES (?, '192.0.2.3', 300, '', 1)", string(kind)); err != nil {
			t.Errorf("a failure of %s: %v", kind, err)
		}
		if _, err := database.Exec("INSERT INTO blocked_addresses (address, kind, blocked_by, until) VALUES (?, ?, '', 4000)", fmt.Sprintf("192.0.2.%d", 20+index), string(kind)); err != nil {
			t.Errorf("a block of %s: %v", kind, err)
		}
	}
	if _, err := database.Exec("INSERT INTO sign_in_failures (service, address, moment, name, tries) VALUES ('imap', '192.0.2.3', 300, '', 1)"); err == nil {
		t.Error("a failure of another service was taken")
	}
	if _, err := database.Exec("INSERT INTO blocked_addresses (address, kind, blocked_by, until) VALUES ('192.0.2.30', 'imap', '', 1)"); err == nil {
		t.Error("a block of another kind was taken")
	}
	var version int
	if err := database.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 11 {
		t.Errorf("the file is at version %d (%v), want 11", version, err)
	}
}

func rowsAsText(t *testing.T, query func(string, ...any) (*sql.Rows, error), statement string) []string {
	t.Helper()
	rows, err := query(statement)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for rows.Next() {
		values := make([]any, len(columns))
		targets := make([]any, len(columns))
		for index := range values {
			targets[index] = &values[index]
		}
		if err := rows.Scan(targets...); err != nil {
			t.Fatal(err)
		}
		fields := make([]string, len(values))
		for index, value := range values {
			fields[index] = fmt.Sprint(value)
		}
		texts = append(texts, strings.Join(fields, " "))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return texts
}

// Rule: a failure of each of the five services is stored under it and counted for it alone; the
// number of Administrator settings on one service blocks, the same number spread over two
// services does not.
func TestFailuresOfTheFiveServicesBlockOnOneService(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	limit := fixture.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	now := fixture.clock.now()
	fixture.root.ftp = []rootapi.FTPSignInFailure{{MomentUnix: now.Unix(), Address: "192.0.2.4"}}
	if err := fixture.service.Look(ctx, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.NotePanelFailure(ctx, netip.MustParseAddr("192.0.2.5"), "", now, time.Time{}, fixture.watched.watch); err != nil {
		t.Fatal(err)
	}
	fixture.note(t, KindSSH, failuresAt("192.0.2.1", now, 1, ""))
	fixture.note(t, KindMailboxes, failuresAt("192.0.2.2", now, 1, ""))
	fixture.note(t, KindSMTP, failuresAt("192.0.2.3", now, 1, ""))
	want := []string{`ftp 192.0.2.4 "" 1`, `panel 192.0.2.5 "" 1`, `ssh 192.0.2.1 "" 1`, `mailboxes 192.0.2.2 "" 1`, `smtp 192.0.2.3 "" 1`}
	if got := fixture.storedFailures(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("the failures are %q, want %q", got, want)
	}

	// One short of the number on SSH and the rest on mailboxes: no block.
	fixture.note(t, KindSSH, failuresAt("198.51.100.20", now, limit-1, ""))
	fixture.note(t, KindMailboxes, failuresAt("198.51.100.20", now, 1, ""))
	if got := fixture.blockedAddresses(t); len(got) != 0 {
		t.Fatalf("failures across two services blocked %q", got)
	}
	fixture.note(t, KindSSH, failuresAt("198.51.100.20", now, 1, ""))
	blocks := fixture.overview(t).Blocks
	if len(blocks) != 1 || blocks[0].Address != "198.51.100.20" || blocks[0].Kind != KindSSH || blocks[0].FailuresToday != limit {
		t.Fatalf("the blocks are %+v", blocks)
	}
	if !blocks[0].Until.Equal(now.Add(carerules.AutomaticBlockSeconds * time.Second)) {
		t.Errorf("the block lasts until %s", blocks[0].Until)
	}
	if want := []string{"Block 198.51.100.20"}; !reflect.DeepEqual(fixture.watched.phrases, want) {
		t.Errorf("the panel's jobs are %q, want %q", fixture.watched.phrases, want)
	}
}

// Rule: the mailboxes and sending mail block after their failures like SSH does.
func TestMailboxAndSendingFailuresBlock(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	limit := fixture.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	fixture.note(t, KindMailboxes, failuresAt("198.51.100.21", fixture.clock.now(), limit, ""))
	fixture.note(t, KindSMTP, failuresAt("198.51.100.22", fixture.clock.now(), limit, ""))
	var kinds []Kind
	for _, block := range fixture.overview(t).Blocks {
		kinds = append(kinds, block.Kind)
	}
	slices.Sort(kinds)
	if want := []Kind{KindMailboxes, KindSMTP}; !reflect.DeepEqual(kinds, want) {
		t.Errorf("the blocks are of %q, want %q", kinds, want)
	}
}

// Rule: a Dovecot line of 100 tries is one row and counts 100 toward the block and the figures.
func TestOneLineOfManyTries(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	line := []rootapi.SignInFailure{{MomentMicro: fixture.clock.now().UnixMicro(), Address: "198.51.100.30", Tries: 100}}
	fixture.note(t, KindMailboxes, line)
	if got, want := fixture.storedFailures(t), []string{`mailboxes 198.51.100.30 "" 100`}; !reflect.DeepEqual(got, want) {
		t.Errorf("the failures are %q, want %q", got, want)
	}
	blocks := fixture.overview(t).Blocks
	if len(blocks) != 1 || blocks[0].FailuresToday != 100 {
		t.Errorf("the blocks are %+v", blocks)
	}
	attempts := fixture.attempts(t)
	if attempts.FailedToday != 100 || attempts.Services[3] != (ServiceAttempts{Kind: KindMailboxes, FailedToday: 100, Addresses: 1, Blocked: 1}) {
		t.Errorf("the figures are %d failed and %+v", attempts.FailedToday, attempts.Services[3])
	}
}

// Rule: a line that names no tries still counts as one failure, so a failed sign-in is never lost.
func TestALineOfNoTriesCountsOnce(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	line := []rootapi.SignInFailure{{MomentMicro: fixture.clock.now().UnixMicro(), Address: "198.51.100.31"}}
	fixture.note(t, KindMailboxes, line)
	if got, want := fixture.storedFailures(t), []string{`mailboxes 198.51.100.31 "" 1`}; !reflect.DeepEqual(got, want) {
		t.Errorf("the failures are %q, want %q", got, want)
	}
}

// Rule: a typed name is kept only when it passes the rule and is a name of this server; an
// unknown name, one that looks like a password and one with a space are stored empty.
func TestOnlyNamesOfTheServerAreKept(t *testing.T) {
	fixture := newFixture(t)
	now := fixture.clock.now()
	for _, name := range []string{"info@example.com", "nobody@example.com", "Tr0ub4dor&3", "no such", strings.Repeat("a", 65)} {
		fixture.note(t, KindMailboxes, failuresAt("198.51.100.40", now, 1, name))
	}
	if err := fixture.service.NotePanelFailure(ctx, netip.MustParseAddr("198.51.100.41"), "chris", now, time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.NotePanelFailure(ctx, netip.MustParseAddr("198.51.100.41"), "root", now, time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.root.ftp = []rootapi.FTPSignInFailure{{MomentUnix: now.Unix(), Address: "198.51.100.42", Name: "web@example.com"}}
	if err := fixture.service.Look(ctx, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`mailboxes 198.51.100.40 "info@example.com" 1`, `mailboxes 198.51.100.40 "" 1`, `mailboxes 198.51.100.40 "" 1`,
		`mailboxes 198.51.100.40 "" 1`, `mailboxes 198.51.100.40 "" 1`,
		`panel 198.51.100.41 "chris" 1`, `panel 198.51.100.41 "" 1`, `ftp 198.51.100.42 "web@example.com" 1`,
	}
	if got := fixture.storedFailures(t); !reflect.DeepEqual(got, want) {
		t.Errorf("the failures are\n%q\nwant\n%q", got, want)
	}

	// A name that breaks the rule is not kept even when the server would know it.
	fixture.service.isServerName = func(context.Context, string) (bool, error) { return true, nil }
	fixture.note(t, KindSSH, failuresAt("198.51.100.43", now, 1, "no such"))
	if got := fixture.storedFailures(t); got[len(got)-1] != `ssh 198.51.100.43 "" 1` {
		t.Errorf("the failure with a name with a space is stored as %s", got[len(got)-1])
	}
}

// Rule: failures of SSH, the mailboxes and sending mail from loopback and from the server's own
// /64 are stored and counted but block nothing; the same number from another address blocks it.
func TestFailuresFromTheServerItselfBlockNothing(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	limit := fixture.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	now := fixture.clock.now()
	for _, kind := range []Kind{KindSSH, KindMailboxes, KindSMTP} {
		for _, address := range []string{"127.0.0.1", "::1", "2001:db8:aa::77"} {
			fixture.note(t, kind, failuresAt(address, now, limit, ""))
		}
	}
	if got := fixture.blockedAddresses(t); len(got) != 0 {
		t.Fatalf("the blocks are %q", got)
	}
	count, err := fixture.service.countFailures(ctx, KindSMTP, netip.MustParseAddr("2001:db8:aa::"), time.Time{})
	if err != nil || count != limit {
		t.Errorf("%d failures to send from the server's /64 are counted (%v), want %d", count, err, limit)
	}
	if attempts := fixture.attempts(t); attempts.FailedToday != 9*limit {
		t.Errorf("%d failures are counted today, want %d", attempts.FailedToday, 9*limit)
	}
	fixture.note(t, KindSMTP, failuresAt("198.51.100.50", now, limit, ""))
	if got := fixture.blockedAddresses(t); !reflect.DeepEqual(got, []string{"198.51.100.50"}) {
		t.Errorf("the blocks are %q", got)
	}
}

// Rule: "A usual day" is the median of the whole days in the table and is left out with fewer
// than 7 of them; a day without failures counts 0.
func TestAUsualDay(t *testing.T) {
	for _, test := range []struct {
		name        string
		dayCounts   []int
		want        int
		hasUsualDay bool
	}{
		{"six whole days", []int{5, 1, 9, 3, 7, 2}, 0, false},
		{"seven whole days", []int{5, 1, 9, 3, 7, 2, 0}, 3, true},
		{"eight whole days", []int{5, 1, 9, 3, 7, 2, 0, 8}, 4, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newFixture(t)
			today := fixture.service.startOfToday()
			// The oldest row is late on the day before the whole days, so that day is not whole.
			insertFailure(t, fixture, today.AddDate(0, 0, -len(test.dayCounts)-1).Add(23*time.Hour), 1000)
			for index, count := range test.dayCounts {
				if count > 0 {
					insertFailure(t, fixture, today.AddDate(0, 0, -len(test.dayCounts)+index).Add(time.Hour), count)
				}
			}
			insertFailure(t, fixture, today.Add(time.Minute), 1000)
			attempts := fixture.attempts(t)
			if attempts.UsualDay != test.want || attempts.HasUsualDay != test.hasUsualDay {
				t.Errorf("a usual day is %d (%v), want %d (%v)", attempts.UsualDay, attempts.HasUsualDay, test.want, test.hasUsualDay)
			}
		})
	}
}

func insertFailure(t *testing.T, fixture *fixture, moment time.Time, tries int) {
	t.Helper()
	const statement = "INSERT INTO sign_in_failures (service, address, moment, name, tries) VALUES ('ssh', '192.0.2.1', ?, '', ?)"
	if _, err := fixture.service.database.Exec(statement, moment.Unix(), tries); err != nil {
		t.Fatal(err)
	}
}

// Rule: Sign-in attempts counts today's failures per service and the addresses they came from, the
// blocks after failures, the panel's sign-ins of today with the people and those asked the second
// step, and lists the addresses with the most failures with up to three kept names and their
// block.
func TestSignInAttempts(t *testing.T) {
	fixture := newFixture(t)
	fixture.turnOn(t)
	fixture.addAccounts(t, "chris", "anna", "bob")
	now := fixture.clock.now()
	yesterday := now.AddDate(0, 0, -1)
	fixture.note(t, KindSSH, failuresAt("198.51.100.60", yesterday, 4, ""))
	fixture.note(t, KindFTP, failuresAt("198.51.100.61", now.Add(-time.Hour), 2, "example"))
	fixture.note(t, KindFTP, failuresAt("198.51.100.61", now.Add(-time.Minute), 1, "web@example.com"))
	fixture.note(t, KindFTP, failuresAt("198.51.100.61", now.Add(-time.Minute), 1, "chris"))
	fixture.note(t, KindFTP, failuresAt("198.51.100.61", now.Add(-time.Minute), 1, "info@example.com"))
	fixture.note(t, KindFTP, failuresAt("198.51.100.61", now.Add(-time.Minute), 1, "nobody"))
	fixture.note(t, KindMailboxes, []rootapi.SignInFailure{{MomentMicro: now.UnixMicro(), Address: "2001:db8:5:6::1", Tries: 3}})
	fixture.note(t, KindMailboxes, failuresAt("2001:db8:5:6::2", now, 1, ""))
	if err := fixture.service.BlockByHand(ctx, "chris", "198.51.100.61", 3600, requester, nil); err != nil {
		t.Fatal(err)
	}
	fixture.note(t, KindSMTP, failuresAt("198.51.100.62", now, fixture.settings.Current().Number(settings.FailedSignInsBeforeBlock), ""))
	for _, signIn := range []struct {
		username     string
		isSecondStep bool
		moment       time.Time
	}{
		{"chris", true, now}, {"chris", false, now}, {"anna", false, now}, {"bob", true, yesterday}, {"nobody", false, now},
	} {
		if err := fixture.service.NotePanelSignIn(ctx, signIn.username, signIn.moment, signIn.isSecondStep); err != nil {
			t.Fatal(err)
		}
	}

	attempts := fixture.attempts(t)
	limit := fixture.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	if attempts.FailedToday != 6+4+limit || attempts.BlockedNow != 1 {
		t.Errorf("%d failed today and %d blocked now", attempts.FailedToday, attempts.BlockedNow)
	}
	if attempts.SignedInToday != 3 || attempts.People != 2 || attempts.PeopleWithSecondStep != 1 {
		t.Errorf("signed in today: %d, %d people, %d with the second step", attempts.SignedInToday, attempts.People, attempts.PeopleWithSecondStep)
	}
	wantServices := []ServiceAttempts{
		{Kind: KindPanel}, {Kind: KindSSH}, {Kind: KindFTP, FailedToday: 6, Addresses: 1},
		{Kind: KindMailboxes, FailedToday: 4, Addresses: 1}, {Kind: KindSMTP, FailedToday: limit, Addresses: 1, Blocked: 1},
	}
	if !reflect.DeepEqual(attempts.Services, wantServices) {
		t.Errorf("the services are\n%+v\nwant\n%+v", attempts.Services, wantServices)
	}
	blockEnd := now.Add(time.Hour)
	wantAddresses := []AddressAttempts{
		{Address: "198.51.100.62", Kind: KindSMTP, HasUnkeptNames: true, Failures: limit, LastTried: now, BlockedUntil: blockEnd},
		{
			Address: "198.51.100.61", Kind: KindFTP, Names: []string{"chris", "example", "info@example.com"}, HasUnkeptNames: true,
			Failures: 6, LastTried: now.Add(-time.Minute), BlockedUntil: blockEnd,
		},
		{Address: "2001:db8:5:6::", Kind: KindMailboxes, HasUnkeptNames: true, Failures: 4, LastTried: now},
	}
	if !reflect.DeepEqual(attempts.Addresses, wantAddresses) {
		t.Errorf("the addresses are\n%+v\nwant\n%+v", attempts.Addresses, wantAddresses)
	}
}

// Rule: the addresses with the most failures are 50.
func TestTheMostFailingAddressesAreFifty(t *testing.T) {
	fixture := newFixture(t)
	for number := range MostFailingAddresses + 1 {
		fixture.note(t, KindFTP, failuresAt(fmt.Sprintf("198.51.100.%d", number+1), fixture.clock.now(), number+1, ""))
	}
	addresses := fixture.attempts(t).Addresses
	if len(addresses) != MostFailingAddresses || addresses[0].Failures != MostFailingAddresses+1 {
		t.Errorf("%d addresses are listed, the first with %d failures", len(addresses), addresses[0].Failures)
	}
}

// Rule: the panel's sign-ins are kept 30 days and go with the count of usage; those of a deleted
// account go with it.
func TestOldPanelSignInsGo(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts(t, "chris", "anna")
	oldestKept := fixture.clock.now().AddDate(0, 0, -monitorrules.EventsKeptDays)
	for _, signIn := range []struct {
		username string
		moment   time.Time
	}{{"chris", oldestKept.Add(-time.Second)}, {"chris", oldestKept}, {"anna", oldestKept}} {
		if err := fixture.service.NotePanelSignIn(ctx, signIn.username, signIn.moment, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.RemoveOldFailures(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.service.database.Exec("DELETE FROM accounts WHERE username = 'anna'"); err != nil {
		t.Fatal(err)
	}
	kept := rowsAsText(t, fixture.service.database.Query, "SELECT username, moment FROM panel_sign_ins")
	if want := []string{fmt.Sprintf("chris %d", oldestKept.Unix())}; !reflect.DeepEqual(kept, want) {
		t.Errorf("the sign-ins kept are %q, want %q", kept, want)
	}
}

// Rule: FailuresSince adds up the tries of the failures from the moment on, the moment itself
// included.
func TestFailuresSinceAddsUpTheTries(t *testing.T) {
	fixture := newFixture(t)
	since := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	insertFailure(t, fixture, since.Add(-time.Second), 500)
	insertFailure(t, fixture, since, 100)
	insertFailure(t, fixture, since.Add(30*time.Minute), 1)
	tries, err := fixture.service.FailuresSince(ctx, since)
	if err != nil || tries != 101 {
		t.Errorf("FailuresSince = %d, %v, want 101", tries, err)
	}
}
