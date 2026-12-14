package cronjobs

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/cronrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// standIn stands in for the root service: it keeps the crontab each account would have and
// writes down what it was asked.
type standIn struct {
	lock      sync.Mutex
	crontabs  map[string][]rootapi.CronJob
	asked     []string
	failWrite error
	// whileWriting runs while write_crontab is answered; nil: nothing.
	whileWriting func()
}

func (fake *standIn) WriteCrontab(ctx context.Context, fields rootapi.CrontabFields) ([]string, error) {
	if fake.whileWriting != nil {
		fake.whileWriting()
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	commands := make([]string, len(fields.Jobs))
	for position, job := range fields.Jobs {
		commands[position] = job.Command
	}
	fake.asked = append(fake.asked, "write "+fields.Username+": "+strings.Join(commands, " | "))
	if fake.failWrite != nil {
		return nil, fake.failWrite
	}
	fake.crontabs[fields.Username] = fields.Jobs
	return nil, nil
}

func (fake *standIn) RemoveCrontab(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, "remove "+fields.Username)
	delete(fake.crontabs, fields.Username)
	return nil, nil
}

// requests returns what the root service was asked since the last call, as one text.
func (fake *standIn) requests() string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	asked := strings.Join(fake.asked, ", ")
	fake.asked = nil
	return asked
}

func (fake *standIn) crontabOf(username string) []rootapi.CronJob {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.crontabs[username]
}

// fixture is the cron jobs on a database file of their own, with these accounts:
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
	rootService := &standIn{crontabs: map[string][]rootapi.CronJob{}}
	now := func() time.Time { return time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC) }
	fixture := &fixture{t: t, database: database, store: store, rootService: rootService, service: New(database, store, rootService, now)}
	limits, err := json.Marshal(accounts.UnlimitedLimits())
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []struct {
		username, role, creator string
	}{{"boss", "admin", "boss"}, {"hostco", "reseller", "boss"}, {"alice", "user", "hostco"}, {"alan", "user", "hostco"}} {
		fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
				package_name, suspended, not_finished, sessions_count_from)
			VALUES (?, ?, ?, ?, '', ?, '', '', 0, 0, 0)`, account.username, account.role, account.creator, account.username+"@example.com", string(limits))
	}
	return fixture
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) account(username string) accounts.Account {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(ctx, username)
	if err != nil || !found {
		fixture.t.Fatalf("the account %s: %v, %v", username, found, err)
	}
	return account
}

func (fixture *fixture) suspend(username string, isSuspended bool) {
	fixture.exec("UPDATE accounts SET suspended = ? WHERE username = ?", isSuspended, username)
}

// commands returns the commands of an account's rows in their order, as one text.
func (fixture *fixture) commands(username string) string {
	fixture.t.Helper()
	jobs, err := fixture.service.Of(ctx, username)
	if err != nil {
		fixture.t.Fatal(err)
	}
	commands := make([]string, len(jobs))
	for position, job := range jobs {
		commands[position] = job.Command
	}
	return strings.Join(commands, " | ")
}

// addJobs adds jobs whose commands are the names given, for an account.
func (fixture *fixture) addJobs(username string, commands ...string) {
	fixture.t.Helper()
	for _, command := range commands {
		if err := fixture.service.Add(ctx, fixture.account(username), jobRunning(command)); err != nil {
			fixture.t.Fatalf("add %q for %s: %v", command, username, err)
		}
	}
}

func jobRunning(command string) cronrules.Job {
	return cronrules.Job{Minute: "0", Hour: "4", Day: "*", Month: "*", Weekday: "*", Command: command}
}

func TestAddWritesTheCrontabWithEveryJob(t *testing.T) {
	fixture := newFixture(t)

	fixture.addJobs("alice", "date", "wp db optimize")

	if asked := fixture.rootService.requests(); asked != "write alice: date, write alice: date | wp db optimize" {
		t.Errorf("the root service was asked %q, want the crontab written whole after each add", asked)
	}
	if commands := fixture.commands("alice"); commands != "date | wp db optimize" {
		t.Errorf("the rows hold %q, want both jobs", commands)
	}
}

// Rule: two adds of one account at one moment end as two rows and one file with both.
func TestTwoAddsAtOneMoment(t *testing.T) {
	fixture := newFixture(t)
	fixture.rootService.whileWriting = func() { time.Sleep(10 * time.Millisecond) }

	errs := addAtOneMoment(fixture, "alice", "first", "second")

	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if rows := strings.Split(fixture.commands("alice"), " | "); len(rows) != 2 {
		t.Errorf("the rows hold %q, want two jobs", rows)
	}
	if crontab := fixture.rootService.crontabOf("alice"); len(crontab) != 2 {
		t.Errorf("the crontab holds %+v, want both jobs", crontab)
	}
}

// Rule: at 49 jobs two adds at one moment end as one refusal and 50 jobs.
func TestTwoAddsAtOneMomentPastTheCap(t *testing.T) {
	fixture := newFixture(t)
	for number := range cronrules.MaxJobs - 1 {
		fixture.addJobs("alice", "job "+strconv.Itoa(number))
	}
	fixture.rootService.whileWriting = func() { time.Sleep(10 * time.Millisecond) }

	errs := addAtOneMoment(fixture, "alice", "first", "second")

	var refusals int
	for _, err := range errs {
		var refused *accounts.FieldError
		if errors.As(err, &refused) && refused.Message == cronrules.ErrTooManyJobs.Error() {
			refusals++
		}
	}
	if refusals != 1 {
		t.Errorf("the two adds answered %v, want one refused for the cap", errs)
	}
	if crontab := fixture.rootService.crontabOf("alice"); len(crontab) != cronrules.MaxJobs {
		t.Errorf("the crontab holds %d jobs, want %d", len(crontab), cronrules.MaxJobs)
	}
}

func addAtOneMoment(fixture *fixture, username string, commands ...string) []error {
	errs := make([]error, len(commands))
	var adds sync.WaitGroup
	for position, command := range commands {
		adds.Go(func() { errs[position] = fixture.service.Add(ctx, fixture.account(username), jobRunning(command)) })
	}
	adds.Wait()
	return errs
}

// Rule: a job that breaks a rule is refused at its field, the same six values twice and the 51st
// job above the form, and the root service is not asked.
func TestAddRefusals(t *testing.T) {
	fixture := newFixture(t)
	fixture.addJobs("alice", "date")
	fixture.rootService.requests()
	tests := []struct {
		about     string
		job       cronrules.Job
		wantField string
	}{
		{"minute 60", cronrules.Job{Minute: "60", Hour: "*", Day: "*", Month: "*", Weekday: "*", Command: "a"}, FieldMinute},
		{"hour 24", cronrules.Job{Minute: "*", Hour: "24", Day: "*", Month: "*", Weekday: "*", Command: "a"}, FieldHour},
		{"day 0", cronrules.Job{Minute: "*", Hour: "*", Day: "0", Month: "*", Weekday: "*", Command: "a"}, FieldDay},
		{"month jan", cronrules.Job{Minute: "*", Hour: "*", Day: "*", Month: "jan", Weekday: "*", Command: "a"}, FieldMonth},
		{"weekday 8", cronrules.Job{Minute: "*", Hour: "*", Day: "*", Month: "*", Weekday: "8", Command: "a"}, FieldWeekday},
		{"a line feed", cronrules.Job{Minute: "*", Hour: "*", Day: "*", Month: "*", Weekday: "*", Command: "a\nb"}, FieldCommand},
		{"the job again", jobRunning("date"), ""},
	}
	for _, test := range tests {
		err := fixture.service.Add(ctx, fixture.account("alice"), test.job)
		var refused *accounts.FieldError
		if !errors.As(err, &refused) || refused.Field != test.wantField {
			t.Errorf("%s: got %v, want a refusal at %q", test.about, err, test.wantField)
		}
	}
	if asked := fixture.rootService.requests(); asked != "" {
		t.Errorf("the root service was asked %q, want nothing", asked)
	}
	if commands := fixture.commands("alice"); commands != "date" {
		t.Errorf("the rows hold %q, want the one job", commands)
	}
}

// A crontab that cron does not take leaves the rows as they were, and the page says why.
func TestAddThatCronDoesNotTake(t *testing.T) {
	fixture := newFixture(t)
	fixture.rootService.failWrite = &rootapi.RefusedError{Reason: rootapi.CodeFailed}

	err := fixture.service.Add(ctx, fixture.account("alice"), jobRunning("date"))

	var failed *sites.FailedError
	if !errors.As(err, &failed) || !strings.HasPrefix(failed.Reason, "cron did not take") {
		t.Errorf("got %v, want the failure with cron's sentence", err)
	}
	if commands := fixture.commands("alice"); commands != "" {
		t.Errorf("the rows hold %q, want none", commands)
	}
}

// Rule: the ticked rows must each be a job of the account, at most 100, or nothing is deleted.
// The crontab is written with the jobs that stay, and removed when none does.
func TestDelete(t *testing.T) {
	fixture := newFixture(t)
	fixture.addJobs("alice", "first", "second")
	fixture.addJobs("alan", "alan's")
	aliceJobs, err := fixture.service.Of(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	alanJobs, err := fixture.service.Of(ctx, "alan")
	if err != nil {
		t.Fatal(err)
	}
	first, second, alans := numberOf(aliceJobs[0]), numberOf(aliceJobs[1]), numberOf(alanJobs[0])
	fixture.rootService.requests()

	refused := map[string][]string{
		"another account's job":                {first, alans},
		"a number written with a leading zero": {"0" + first},
		"no number":                            {"first"},
		"101 rows":                             slicesOf(first, 101),
	}
	for about, ticked := range refused {
		if err := fixture.service.Delete(ctx, fixture.account("alice"), ticked); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("%s: got %v, want ErrNotAllowed", about, err)
		}
	}
	if asked := fixture.rootService.requests(); asked != "" || fixture.commands("alice") != "first | second" || fixture.commands("alan") != "alan's" {
		t.Fatalf("after the refusals the root service was asked %q and the rows changed", asked)
	}

	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{first}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{second}); err != nil {
		t.Fatal(err)
	}
	if asked := fixture.rootService.requests(); asked != "write alice: second, remove alice" {
		t.Errorf("the root service was asked %q, want the crontab written with what stays, then removed", asked)
	}
	if commands := fixture.commands("alice"); commands != "" {
		t.Errorf("the rows hold %q, want none", commands)
	}
}

func numberOf(job Job) string {
	return strconv.FormatInt(job.Number, 10)
}

func slicesOf(text string, count int) []string {
	list := make([]string, count)
	for position := range list {
		list[position] = text
	}
	return list
}

// A kept-out account gets no crontab written: an add and a delete for it are refused.
func TestKeptOutAccountChangesNothing(t *testing.T) {
	fixture := newFixture(t)
	fixture.addJobs("alice", "date")
	jobs, err := fixture.service.Of(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	fixture.suspend("hostco", true)
	fixture.rootService.requests()

	if err := fixture.service.Add(ctx, fixture.account("alice"), jobRunning("other")); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("add: got %v, want ErrNotAllowed", err)
	}
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{numberOf(jobs[0])}); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("delete: got %v, want ErrNotAllowed", err)
	}
	if asked := fixture.rootService.requests(); asked != "" {
		t.Errorf("the root service was asked %q, want nothing", asked)
	}
}

// Rule: a suspension removes the crontab of the account and of each user kept out with it, and
// keeps the rows; letting them in writes the crontabs of those with jobs again.
func TestFollowAccount(t *testing.T) {
	fixture := newFixture(t)
	fixture.addJobs("hostco", "hostco's")
	fixture.addJobs("alice", "alice's")
	fixture.rootService.requests()

	fixture.suspend("hostco", true)
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	if asked := fixture.rootService.requests(); asked != "remove hostco, remove alan, remove alice" {
		t.Errorf("a suspension asked the root service %q, want the crontabs of hostco and its users removed", asked)
	}
	if fixture.commands("alice") != "alice's" {
		t.Error("a suspension removed the rows")
	}

	fixture.suspend("hostco", false)
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	if asked := fixture.rootService.requests(); asked != "write hostco: hostco's, write alice: alice's" {
		t.Errorf("letting in asked the root service %q, want the crontabs with jobs written", asked)
	}

	// A user kept out on its own goes first, before the writes of the others.
	fixture.suspend("alice", true)
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	if asked := fixture.rootService.requests(); asked != "remove alice, write hostco: hostco's" {
		t.Errorf("asked the root service %q, want alice's crontab removed before hostco's is written", asked)
	}
}

// Rule: the start of the panel writes the crontab of every account that has jobs and is not kept
// out, and removes that of every account that is kept out.
func TestBringInStep(t *testing.T) {
	fixture := newFixture(t)
	fixture.addJobs("boss", "boss's")
	fixture.addJobs("alice", "alice's")
	fixture.suspend("alice", true)
	fixture.rootService.requests()

	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}

	if asked := fixture.rootService.requests(); asked != "remove alice, write boss: boss's" {
		t.Errorf("the start asked the root service %q, want alice's crontab removed and boss's written", asked)
	}
}

func TestRemoveCrontabOf(t *testing.T) {
	fixture := newFixture(t)
	fixture.addJobs("alice", "date")
	fixture.rootService.requests()

	if err := fixture.service.RemoveCrontabOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}

	if asked := fixture.rootService.requests(); asked != "remove alice" {
		t.Errorf("the root service was asked %q, want the crontab removed", asked)
	}
	fixture.exec("DELETE FROM accounts WHERE username = 'alice'")
	if commands := fixture.commands("alice"); commands != "" {
		t.Errorf("after the account's row went the rows hold %q, want none", commands)
	}
}
