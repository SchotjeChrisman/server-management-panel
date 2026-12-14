package databases

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// The operations of the stand-in root service, as a test names the one that fails.
const (
	createDatabase = "create"
	createUser     = "create-user"
	setPassword    = "password"
	removeUsers    = "remove-users"
	removeDatabase = "remove"
	lockUsers      = "lock"
	readDatabases  = "read"
	checkLeftovers = "leftovers"
	closeDoors     = "close-doors"
	readStatus     = "status"
	stopQuery      = "stop-query"
)

const (
	goodPassword = "correct-horse-battery"
	// outputOfRoot is what the stand-in answers beside every operation.
	outputOfRoot = "ERROR 1396 (HY000) at line 2: Operation CREATE USER failed"
)

// standIn stands in for the root service: it writes down what it was asked, fails where a test
// says so, and answers read_databases with the sizes a test gives it.
type standIn struct {
	lock     sync.Mutex
	asked    []string
	failures map[string]error
	// sizes are what read_databases answers for the databases it is asked about, by name; one
	// that is not in it MariaDB does not have.
	sizes map[string]rootapi.DatabaseSize
	// holdReads, when set, keeps every read_databases waiting until it is closed.
	holdReads chan struct{}
	reads     int
	// status is what read_database_status answers: its queries to a read without sizes, its
	// sizes to a read with them.
	status rootapi.DatabaseStatus
}

func (fake *standIn) answer(operation string, details ...string) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, strings.Join(append([]string{operation}, details...), " "))
	return []string{outputOfRoot}, fake.failures[operation]
}

func (fake *standIn) CreateDatabase(ctx context.Context, fields rootapi.DatabaseUserFields) ([]string, error) {
	return fake.answer(createDatabase, fields.Username, fields.Database, fields.User, "password="+fields.Password)
}

func (fake *standIn) CreateDatabaseUser(ctx context.Context, fields rootapi.DatabaseUserFields) ([]string, error) {
	return fake.answer(createUser, fields.Username, fields.Database, fields.User, "password="+fields.Password)
}

func (fake *standIn) SetDatabasePassword(ctx context.Context, fields rootapi.DatabasePasswordFields) ([]string, error) {
	return fake.answer(setPassword, fields.Username, fields.User, "password="+fields.Password)
}

func (fake *standIn) RemoveDatabaseUsers(ctx context.Context, fields rootapi.DatabaseUsersFields) ([]string, error) {
	return fake.answer(removeUsers, fields.Username, strings.Join(fields.Users, "+"))
}

func (fake *standIn) RemoveDatabase(ctx context.Context, fields rootapi.RemoveDatabaseFields) ([]string, error) {
	return fake.answer(removeDatabase, fields.Username, fields.Database, strings.Join(fields.Users, "+"))
}

func (fake *standIn) LockDatabaseUsers(ctx context.Context, fields rootapi.LockDatabaseUsersFields) ([]string, error) {
	return fake.answer(lockUsers, fields.Username, fmt.Sprintf("locked=%t", fields.Locked))
}

func (fake *standIn) CheckDatabaseLeftovers(ctx context.Context, fields rootapi.DatabaseLeftoversFields) ([]string, error) {
	return fake.answer(checkLeftovers, fields.Username, strings.Join(fields.Databases, "+"), strings.Join(fields.Users, "+"))
}

func (fake *standIn) CloseDatabaseDoors(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	return fake.answer(closeDoors, fields.Username)
}

func (fake *standIn) ReadDatabaseStatus(ctx context.Context, fields rootapi.DatabaseStatusFields) (rootapi.DatabaseStatus, error) {
	_, err := fake.answer(readStatus, fmt.Sprintf("sizes=%t", fields.Sizes))
	fake.lock.Lock()
	defer fake.lock.Unlock()
	status := fake.status
	if fields.Sizes {
		status.Queries, status.QueriesRunning = nil, 0
	} else {
		status.Sizes = nil
	}
	return status, err
}

func (fake *standIn) StopDatabaseQuery(ctx context.Context, fields rootapi.StopDatabaseQueryFields) ([]string, error) {
	return fake.answer(stopQuery, fmt.Sprint(fields.ID))
}

func (fake *standIn) ReadDatabases(ctx context.Context, fields rootapi.DatabasesFields) (rootapi.DatabaseSizes, error) {
	fake.lock.Lock()
	fake.reads++
	hold := fake.holdReads
	fake.lock.Unlock()
	if hold != nil {
		<-hold
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if err := fake.failures[readDatabases]; err != nil {
		return rootapi.DatabaseSizes{}, err
	}
	answer := rootapi.DatabaseSizes{Version: "11.8.6"}
	for _, name := range fields.Databases {
		if size, isThere := fake.sizes[name]; isThere {
			answer.Databases = append(answer.Databases, size)
		}
	}
	return answer, nil
}

// setSize gives MariaDB a database of that size. A read may be on its way meanwhile.
func (fake *standIn) setSize(size rootapi.DatabaseSize) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.sizes[size.Name] = size
}

// holdTheReads keeps every read_databases from now on waiting until the function it returns is
// called.
func (fake *standIn) holdTheReads() (release func()) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	hold := make(chan struct{})
	fake.holdReads = hold
	return func() {
		fake.lock.Lock()
		defer fake.lock.Unlock()
		fake.holdReads = nil
		close(hold)
	}
}

func (fake *standIn) readCount() int {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.reads
}

// refusedWith is the root service's answer that it did not do this, with a code.
func refusedWith(code string) error {
	return &rootapi.RefusedError{Reason: code}
}

// notAnswered is a root service that gave no answer.
var notAnswered = errors.New("the socket closed")

// testClock is a clock the test moves.
type testClock struct {
	lock sync.Mutex
	at   time.Time
}

func (clock *testClock) now() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.at
}

func (clock *testClock) pass(duration time.Duration) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.at = clock.at.Add(duration)
}

// fixture is the databases on a database file of their own, with these accounts, each without
// limits:
//
//	boss     admin
//	hostco   reseller, made by boss
//	alice    user of hostco
//	alan     user of hostco
type fixture struct {
	t           *testing.T
	database    *sql.DB
	store       *accounts.Store
	rootService *standIn
	domains     *sites.Service
	clock       *testClock
	service     *Service
}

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
	rootService := &standIn{failures: map[string]error{}, sizes: map[string]rootapi.DatabaseSize{}}
	clock := &testClock{at: time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)}
	fixture := &fixture{t: t, database: database, store: store, rootService: rootService, clock: clock}
	// The sites only lend their lock: no job of theirs runs.
	fixture.domains = sites.New(database, store, nil, nil, nil, nil, nil)
	fixture.service = New(database, store, fixture.domains, rootService, clock.now)

	fixture.addAccount("boss", accounts.RoleAdmin, "boss")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss")
	fixture.addAccount("alice", accounts.RoleUser, "hostco")
	fixture.addAccount("alan", accounts.RoleUser, "hostco")
	return fixture
}

// addAccount writes the row of an account as the account service would, without the password
// hash that costs seconds.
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

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

// addDatabase writes the rows of a database and its users as a create would leave them.
func (fixture *fixture) addDatabase(username, name string, isNotFinished bool, users ...string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO databases (name, username, not_finished) VALUES (?, ?, ?)", name, username, isNotFinished)
	for _, user := range users {
		fixture.exec("INSERT INTO database_users (name, database, not_finished) VALUES (?, ?, ?)", user, name, isNotFinished)
	}
}

// account returns an account as it is stored, as the session hands it in.
func (fixture *fixture) account(username string) accounts.Account {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(ctx, username)
	if err != nil || !found {
		fixture.t.Fatalf("the account %s: %v, %v", username, found, err)
	}
	return account
}

// rows is every database row with its users as a text to compare: "alice_shop[alice_a alice_b*]",
// where * marks a row that is not finished.
func (fixture *fixture) rows() string {
	fixture.t.Helper()
	const query = `SELECT databases.name, databases.not_finished, COALESCE(group_concat(database_users.name || IIF(database_users.not_finished, '*', ''), ' '), '')
		FROM databases LEFT JOIN database_users ON database_users.database = databases.name
		GROUP BY databases.name ORDER BY databases.name`
	rows, err := fixture.database.Query(query)
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	var texts []string
	for rows.Next() {
		var name, users string
		var isNotFinished bool
		if err := rows.Scan(&name, &isNotFinished, &users); err != nil {
			fixture.t.Fatal(err)
		}
		mark := ""
		if isNotFinished {
			mark = "*"
		}
		texts = append(texts, fmt.Sprintf("%s%s[%s]", name, mark, users))
	}
	if err := rows.Err(); err != nil {
		fixture.t.Fatal(err)
	}
	return strings.Join(texts, ", ")
}

func (fixture *fixture) wantRows(want string) {
	fixture.t.Helper()
	if got := fixture.rows(); got != want {
		fixture.t.Errorf("the rows are %q, want %q", got, want)
	}
}

func (fixture *fixture) wantAsked(want ...string) {
	fixture.t.Helper()
	fixture.rootService.lock.Lock()
	got := strings.Join(fixture.rootService.asked, ", ")
	fixture.rootService.lock.Unlock()
	if got != strings.Join(want, ", ") {
		fixture.t.Errorf("the root service was asked\n%q, want\n%q", got, strings.Join(want, ", "))
	}
}

// wantRefusedAt wants a refusal to show at this field, or above the form for "", that says this.
func wantRefusedAt(t *testing.T, err error, field, says string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field || fieldError.Message != says {
		t.Errorf("the answer is %v, want a refusal at the field %q that says %q", err, field, says)
	}
}

// wantFailedWith wants a job that stopped at a step with this sentence for the page.
func wantFailedWith(t *testing.T, err error, reason string) {
	t.Helper()
	var failed *sites.FailedError
	if !errors.As(err, &failed) || failed.Reason != reason {
		t.Errorf("the answer is %v, want a failed job that says %q", err, reason)
	}
}

// watcher writes down what the jobs tell it, as Activity would show it: "subject: step; step",
// and the output of each step that ended.
type watcher struct {
	told []string
}

func (watcher *watcher) Begin(ctx context.Context, subject string, steps []string) {
	watcher.told = append(watcher.told, subject+": "+strings.Join(steps, "; "))
}

func (watcher *watcher) StepStarts(ctx context.Context, position int) bool { return true }

func (watcher *watcher) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
	watcher.told = append(watcher.told, fmt.Sprintf("  output %q failed=%t", output, hasFailed))
}

func (watcher *watcher) End(ctx context.Context, hasFailed bool) {}

// jobs is what the watcher was told of the jobs alone, without the output of their steps.
func (watcher *watcher) jobs() string {
	var jobs []string
	for _, line := range watcher.told {
		if !strings.HasPrefix(line, "  ") {
			jobs = append(jobs, line)
		}
	}
	return strings.Join(jobs, " | ")
}
