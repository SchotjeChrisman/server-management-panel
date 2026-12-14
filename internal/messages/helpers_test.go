package messages

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
)

// testClock is the clock the tests pass in and move by hand.
type testClock struct {
	mutex sync.Mutex
	now   time.Time
}

func (clock *testClock) Now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.now
}

func (clock *testClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.now = clock.now.Add(duration)
}

// fixture is the Message system on a database file of its own, with these accounts:
//
//	boss      admin, the first one
//	second    admin, made by boss
//	hostco    reseller, made by boss    alice, its user; half, its user that is not finished
//	webhaus   reseller, made by boss    bobby, its user
//	carol     user, made by boss at Reseller level
type fixture struct {
	t        *testing.T
	clock    *testClock
	database *sql.DB
	store    *accounts.Store
	service  *Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := accounts.NewStore(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchema(ctx, database, Schema); err != nil {
		t.Fatal(err)
	}
	clock := &testClock{now: time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)}
	fixture := &fixture{t: t, clock: clock, database: database, store: store, service: New(database, store, clock.Now)}
	fixture.addAccount("boss", accounts.RoleAdmin, "boss")
	fixture.addAccount("second", accounts.RoleAdmin, "boss")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss")
	fixture.addAccount("webhaus", accounts.RoleReseller, "boss")
	fixture.addAccount("alice", accounts.RoleUser, "hostco")
	fixture.addAccount("bobby", accounts.RoleUser, "webhaus")
	fixture.addAccount("carol", accounts.RoleUser, "boss")
	fixture.addAccount("half", accounts.RoleUser, "hostco")
	fixture.exec("UPDATE accounts SET not_finished = 1 WHERE username = 'half'")
	return fixture
}

// addAccount writes the row of an account as the account service would. The service itself is
// not used: it hashes a password for every account, which costs these tests seconds each.
func (fixture *fixture) addAccount(username string, role accounts.Role, creator string) {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, ?, ?, ?, '', '{}', '', '', 0, 0, 0)`, username, string(role), creator, username+"@example.com")
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

// deleteAccount removes an account's row, which is what takes its things with it.
func (fixture *fixture) deleteAccount(username string) {
	fixture.t.Helper()
	fixture.exec("DELETE FROM accounts WHERE username = ?", username)
}

func (fixture *fixture) account(username string) accounts.Account {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(context.Background(), username)
	if err != nil || !found {
		fixture.t.Fatalf("there is no account %s: %v", username, err)
	}
	return account
}

// rows counts the rows of a table.
func (fixture *fixture) rows(table string) int {
	fixture.t.Helper()
	var count int
	if err := fixture.database.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		fixture.t.Fatal(err)
	}
	return count
}

// stored is how many rows each table of messages and tickets has, to compare before and after.
func (fixture *fixture) stored() [3]int {
	fixture.t.Helper()
	return [3]int{fixture.rows("messages"), fixture.rows("message_entries"), fixture.rows("message_copies")}
}

var draft = Draft{Priority: "medium", Subject: "Maintenance on 14 December", Text: "The server restarts between 02:00 and 02:30."}

// send sends the draft from an account at a level and fails the test when that is refused.
func (fixture *fixture) send(sender string, level accounts.Level, recipients ...string) {
	fixture.t.Helper()
	if err := fixture.service.Send(context.Background(), fixture.account(sender), level, recipients, draft); err != nil {
		fixture.t.Fatalf("%s sends to %v: %v", sender, recipients, err)
	}
}

// createTicket sends a ticket from an account and returns its number.
func (fixture *fixture) createTicket(sender string) int64 {
	fixture.t.Helper()
	ctx := context.Background()
	number, err := fixture.service.CreateTicket(ctx, fixture.account(sender), draft)
	if err != nil {
		fixture.t.Fatalf("%s creates a ticket: %v", sender, err)
	}
	if newest := fixture.newestNumber(); number != newest {
		fixture.t.Fatalf("%s created ticket %d, the newest is %d", sender, number, newest)
	}
	return number
}

// newestNumber is the number the counter gave last.
func (fixture *fixture) newestNumber() int64 {
	fixture.t.Helper()
	var number int64
	if err := fixture.database.QueryRow("SELECT MAX(number) FROM messages").Scan(&number); err != nil {
		fixture.t.Fatal(err)
	}
	return number
}

func (fixture *fixture) waiting(username string) int {
	fixture.t.Helper()
	waiting, err := fixture.service.Waiting(context.Background(), fixture.account(username))
	if err != nil {
		fixture.t.Fatal(err)
	}
	return waiting
}

func wantNotAllowed(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("%s: %v, want ErrNotAllowed", what, err)
	}
}

// wantFieldError wants a refusal that belongs under this field; "" is the form as a whole.
func wantFieldError(t *testing.T, what string, err error, field string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field {
		t.Errorf("%s: %v, want an error for the field %q", what, err, field)
	}
}
