package deployments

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
	"serverpanel/internal/deployrules"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

const (
	aliceKey     = "AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1"
	newKey       = "AAAAC3NzaC1lZDI1NTE5AAAAIKTi/JwvI516FiD2TjbpyG7BWPPgjsJzaBH65igfe3bU"
	aliceCommit  = "a41c9e2b7be0d15c09f3aa0123456789abcdef01"
	gitHub       = "git@github.com:example/site.git"
	aliceDomain  = "alice.example"
	alanDomain   = "alan.example"
	carolDomain  = "carol.example"
	startedByWho = "alice"
)

// standIn stands in for the root service. A deployment waits on release when hold is set, and
// ends as result says.
type standIn struct {
	lock     sync.Mutex
	keys     []rootapi.DeployKeyFields
	deployed []rootapi.DeployFields
	result   rootapi.DeployResult
	output   []string
	err      error
	keyErr   error
	hold     bool
	started  chan struct{}
	release  chan struct{}
}

func (fake *standIn) MakeDeployKey(ctx context.Context, fields rootapi.DeployKeyFields) (rootapi.DeployKey, []string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.keys = append(fake.keys, fields)
	if fake.keyErr != nil {
		return rootapi.DeployKey{}, nil, fake.keyErr
	}
	if fields.Replace {
		return rootapi.DeployKey{PublicKey: newKey}, nil, nil
	}
	return rootapi.DeployKey{PublicKey: aliceKey}, nil, nil
}

func (fake *standIn) Deploy(ctx context.Context, fields rootapi.DeployFields) (rootapi.DeployResult, []string, error) {
	fake.lock.Lock()
	fake.deployed = append(fake.deployed, fields)
	hold, started, release := fake.hold, fake.started, fake.release
	result, output, err := fake.result, fake.output, fake.err
	fake.lock.Unlock()
	if hold {
		started <- struct{}{}
		<-release
	}
	return result, output, err
}

// addedServers stands in for Source control with github.com on port 22 added.
type addedServers struct{}

func (addedServers) IsAdded(ctx context.Context, place deployrules.Place) (bool, error) {
	return place == deployrules.Place{Host: "github.com", Port: 22}, nil
}

// fixture is the deployments on a database file of their own, with these accounts and domains:
//
//	boss     admin
//	hostco   reseller, made by boss
//	alice    user of hostco, with alice.example
//	alan     user of hostco, with alan.example
//	carol    user of hostco, with carol.example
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
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, Schema); err != nil {
		t.Fatal(err)
	}
	rootService := &standIn{
		result:  rootapi.DeployResult{EndedWell: true, Commit: aliceCommit, Message: "Fix header spacing", Output: "== fetch\n"},
		started: make(chan struct{}), release: make(chan struct{}),
	}
	clock := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	service := New(database, store, rootService, addedServers{}, now)
	t.Cleanup(service.Wait)
	fixture := &fixture{t: t, database: database, store: store, rootService: rootService, service: service}
	limits, err := json.Marshal(accounts.UnlimitedLimits())
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []struct {
		username, role, creator, domain string
	}{{"boss", "admin", "boss", ""}, {"hostco", "reseller", "boss", ""}, {"alice", "user", "hostco", aliceDomain}, {"alan", "user", "hostco", alanDomain}, {"carol", "user", "hostco", carolDomain}} {
		fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
				package_name, suspended, not_finished, sessions_count_from)
			VALUES (?, ?, ?, ?, '', ?, '', '', 0, 0, 0)`, account.username, account.role, account.creator, account.username+"@example.com", string(limits))
		if account.domain != "" {
			fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
				VALUES (?, ?, 0, 0, 256, 64, 60, 1, 0)`, account.domain, account.username)
		}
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

// withRepository gives the domain of the user a repository.
func (fixture *fixture) withRepository(username, domain string) {
	fixture.t.Helper()
	if err := fixture.service.SaveRepository(ctx, username, domain, gitHub, "main"); err != nil {
		fixture.t.Fatal(err)
	}
}

// deployAndWait deploys and waits for the end.
func (fixture *fixture) deployAndWait(username, domain string) Run {
	fixture.t.Helper()
	number, err := fixture.service.Deploy(ctx, fixture.account(username), domain, username)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.service.Wait()
	run, err := fixture.service.Numbered(ctx, domain, strconv.FormatInt(number, 10))
	if err != nil {
		fixture.t.Fatal(err)
	}
	return run
}

func wantFieldError(t *testing.T, err error, field string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field {
		t.Errorf("got %v, want a refusal at %q", err, field)
	}
}

// Rule: the first save of the repository makes the deploy key, a later one keeps it.
func TestSaveRepositoryMakesTheKeyOnce(t *testing.T) {
	fixture := newFixture(t)

	fixture.withRepository("alice", aliceDomain)
	if err := fixture.service.SaveRepository(ctx, "alice", aliceDomain, "ssh://git@github.com/example/other.git", "release/2"); err != nil {
		t.Fatal(err)
	}

	deployment, found, err := fixture.service.Of(ctx, aliceDomain)
	want := Deployment{Domain: aliceDomain, Username: "alice", Repository: "ssh://git@github.com/example/other.git", Branch: "release/2", PublicKey: aliceKey}
	if err != nil || !found || deployment != want {
		t.Errorf("stored %+v, %t, %v; want %+v", deployment, found, err, want)
	}
	if keys := fixture.rootService.keys; len(keys) != 1 || keys[0] != (rootapi.DeployKeyFields{Username: "alice", Domain: aliceDomain}) {
		t.Errorf("the root service was asked for keys %+v, want one without replace", keys)
	}
}

// Rule: the address and the branch are checked by their rules, and the host with its port must
// be a git server of Source control; a refused save stores nothing and makes no key.
func TestSaveRepositoryRefusals(t *testing.T) {
	tests := []struct {
		about, repository, branch, field, message string
	}{
		{about: "ext::", repository: "ext::sh -c id", branch: "main", field: FieldRepository},
		{about: "https", repository: "https://github.com/example/site.git", branch: "main", field: FieldRepository},
		{about: "a branch with ..", repository: gitHub, branch: "a..b", field: FieldBranch},
		{about: "a host not added", repository: "git@gitlab.com:example/site.git", branch: "main", field: FieldRepository, message: "The administrator has not added gitlab.com to Source control."},
		{about: "a port not added", repository: "ssh://git@github.com:2222/example/site.git", branch: "main", field: FieldRepository, message: "The administrator has not added github.com to Source control."},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			fixture := newFixture(t)

			err := fixture.service.SaveRepository(ctx, "alice", aliceDomain, test.repository, test.branch)

			wantFieldError(t, err, test.field)
			var fieldError *accounts.FieldError
			if test.message != "" && errors.As(err, &fieldError) && fieldError.Message != test.message {
				t.Errorf("said %q, want %q", fieldError.Message, test.message)
			}
			if _, found, _ := fixture.service.Of(ctx, aliceDomain); found || len(fixture.rootService.keys) != 0 {
				t.Error("a refused save stored a row or made a key")
			}
		})
	}
}

// Rule: "Make a new key" replaces the key; it, the script and Remove need a repository first.
func TestKeyScriptAndRemove(t *testing.T) {
	fixture := newFixture(t)
	for about, err := range map[string]error{
		"a new key": fixture.service.MakeNewKey(ctx, "alice", aliceDomain),
		"a script":  fixture.service.SaveScript(ctx, aliceDomain, "npm ci"),
		"a remove":  fixture.service.Remove(ctx, aliceDomain),
	} {
		if !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("%s without a repository: %v", about, err)
		}
	}
	fixture.withRepository("alice", aliceDomain)

	if err := fixture.service.MakeNewKey(ctx, "alice", aliceDomain); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.SaveScript(ctx, aliceDomain, "npm ci\r\nnpm run build\r\n"); err != nil {
		t.Fatal(err)
	}
	wantFieldError(t, fixture.service.SaveScript(ctx, aliceDomain, strings.Repeat("a", deployrules.MaxScriptBytes+1)), FieldScript)

	deployment, _, _ := fixture.service.Of(ctx, aliceDomain)
	if deployment.PublicKey != newKey || deployment.Script != "npm ci\nnpm run build\n" {
		t.Errorf("stored %+v, want the new key and the script with line feeds", deployment)
	}
	fixture.deployAndWait("alice", aliceDomain)
	if err := fixture.service.Remove(ctx, aliceDomain); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := fixture.service.Of(ctx, aliceDomain); found {
		t.Error("the deployment is still there")
	}
	var runs int
	if err := fixture.database.QueryRow("SELECT count(*) FROM deployment_runs").Scan(&runs); err != nil || runs != 0 {
		t.Errorf("%d runs are left, %v", runs, err)
	}
}

// Rule: a deployment hands the root service the domain's repository, branch and script; it
// reads "running" until the root service answers, and then how it ended. The newest that ended
// well is live.
func TestDeployRunsInTheBackground(t *testing.T) {
	fixture := newFixture(t)
	fixture.withRepository("alice", aliceDomain)
	if err := fixture.service.SaveScript(ctx, aliceDomain, "npm ci\n"); err != nil {
		t.Fatal(err)
	}
	fixture.rootService.hold = true

	number, err := fixture.service.Deploy(ctx, fixture.account("alice"), aliceDomain, "chris as hostco")
	if err != nil {
		t.Fatal(err)
	}
	<-fixture.rootService.started
	running, _ := fixture.service.Numbered(ctx, aliceDomain, strconv.FormatInt(number, 10))
	if running.Result != Running || running.StartedBy != "chris as hostco" {
		t.Errorf("while it runs the row reads %+v", running)
	}
	fixture.rootService.release <- struct{}{}
	fixture.service.Wait()

	ended, _ := fixture.service.Numbered(ctx, aliceDomain, strconv.FormatInt(number, 10))
	if ended.Result != EndedWell || !ended.IsLive || ended.Commit != aliceCommit || ended.Message != "Fix header spacing" || ended.Output != "== fetch\n" {
		t.Errorf("after the end the row reads %+v", ended)
	}
	want := rootapi.DeployFields{Username: "alice", Domain: aliceDomain, Repository: gitHub, Branch: "main", Script: "npm ci\n"}
	if fixture.rootService.deployed[0] != want {
		t.Errorf("the root service was asked %+v, want %+v", fixture.rootService.deployed[0], want)
	}
	fixture.rootService.hold = false
	again := fixture.deployAndWait("alice", aliceDomain)
	runs, _ := fixture.service.Runs(ctx, aliceDomain)
	if len(runs) != 2 || runs[0].Number != again.Number || !runs[0].IsLive || runs[1].IsLive {
		t.Errorf("the history reads %+v, want the second live and the first replaced", runs)
	}
}

// Rule: "again" deploys the commit of the row without a fetch; a row of another domain, a number
// that is none and a row without a commit are refused.
func TestDeployAgain(t *testing.T) {
	fixture := newFixture(t)
	fixture.withRepository("alice", aliceDomain)
	fixture.withRepository("alan", alanDomain)
	first := fixture.deployAndWait("alice", aliceDomain)
	alans := fixture.deployAndWait("alan", alanDomain)
	fixture.rootService.result = rootapi.DeployResult{FailedStep: "fetch"}
	withoutCommit := fixture.deployAndWait("alice", aliceDomain)

	if _, err := fixture.service.DeployAgain(ctx, fixture.account("alice"), aliceDomain, strconv.FormatInt(first.Number, 10), "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()

	if last := fixture.rootService.deployed[len(fixture.rootService.deployed)-1]; last.Commit != aliceCommit {
		t.Errorf("again asked for %+v, want the row's commit", last)
	}
	for about, number := range map[string]int64{"alan's row": alans.Number, "a row without a commit": withoutCommit.Number, "no row": 999} {
		if _, err := fixture.service.DeployAgain(ctx, fixture.account("alice"), aliceDomain, strconv.FormatInt(number, 10), "alice"); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("%s: %v", about, err)
		}
	}
}

// Rule: one deployment of an account runs at a time, and two on the server.
func TestDeploymentsThatRunAtOneMoment(t *testing.T) {
	fixture := newFixture(t)
	for _, account := range [][2]string{{"alice", aliceDomain}, {"alan", alanDomain}, {"carol", carolDomain}} {
		fixture.withRepository(account[0], account[1])
	}
	fixture.rootService.hold = true
	if _, err := fixture.service.Deploy(ctx, fixture.account("alice"), aliceDomain, "alice"); err != nil {
		t.Fatal(err)
	}
	<-fixture.rootService.started

	if _, err := fixture.service.Deploy(ctx, fixture.account("alice"), aliceDomain, "alice"); !errors.Is(err, ErrBusy) {
		t.Errorf("a second of the account: %v", err)
	}
	if _, err := fixture.service.Deploy(ctx, fixture.account("alan"), alanDomain, "alan"); err != nil {
		t.Fatal(err)
	}
	<-fixture.rootService.started
	if _, err := fixture.service.Deploy(ctx, fixture.account("carol"), carolDomain, "carol"); !errors.Is(err, ErrBusy) {
		t.Errorf("a third on the server: %v", err)
	}
	fixture.rootService.release <- struct{}{}
	fixture.rootService.release <- struct{}{}
}

// Rule: a row left "running" at a start reads "failed" with the line "The panel was restarted.",
// and the next deployment starts.
func TestFailRunningAtTheStart(t *testing.T) {
	fixture := newFixture(t)
	fixture.withRepository("alice", aliceDomain)
	fixture.exec(`INSERT INTO deployment_runs (domain, commit_id, message, started, milliseconds, result, output, started_by)
		VALUES (?, '', '', 0, 0, 'running', '== fetch' || char(10), 'alice')`, aliceDomain)

	if err := fixture.service.FailRunning(ctx); err != nil {
		t.Fatal(err)
	}

	runs, _ := fixture.service.Runs(ctx, aliceDomain)
	if len(runs) != 1 || runs[0].Result != Failed || runs[0].Output != "== fetch\nThe panel was restarted.\n" {
		t.Errorf("the row reads %+v", runs)
	}
	if next := fixture.deployAndWait("alice", aliceDomain); next.Result != EndedWell {
		t.Errorf("the next deployment reads %+v", next)
	}
}

// Rule: a kept-out account deploys nothing, nor does an account that is not the domain's.
func TestDeployRefusesKeptOutAndOthers(t *testing.T) {
	fixture := newFixture(t)
	fixture.withRepository("alice", aliceDomain)
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")

	if _, err := fixture.service.Deploy(ctx, fixture.account("alice"), aliceDomain, "alice"); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a user of a suspended reseller: %v", err)
	}
	if _, err := fixture.service.Deploy(ctx, fixture.account("alan"), aliceDomain, "alan"); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("another account: %v", err)
	}
	if len(fixture.rootService.deployed) != 0 {
		t.Errorf("the root service was asked %+v", fixture.rootService.deployed)
	}
}

// Rule: a refusal of the root service ends the deployment failed, with its output and a sentence.
func TestARefusedDeploymentFails(t *testing.T) {
	fixture := newFixture(t)
	fixture.withRepository("alice", aliceDomain)
	fixture.rootService.err = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	fixture.rootService.output = []string{"a deployment of this account runs"}

	run := fixture.deployAndWait("alice", aliceDomain)

	if run.Result != Failed || run.Output != "a deployment of this account runs\nAnother deployment of this account was still running.\n" {
		t.Errorf("the row reads %+v", run)
	}
}

// Rule: the last 20 deployments of a domain are kept.
func TestTheLastTwentyAreKept(t *testing.T) {
	fixture := newFixture(t)
	fixture.withRepository("alice", aliceDomain)
	var first Run
	for count := range deployrules.KeptDeployments + 1 {
		run := fixture.deployAndWait("alice", aliceDomain)
		if count == 0 {
			first = run
		}
	}

	runs, _ := fixture.service.Runs(ctx, aliceDomain)
	if len(runs) != deployrules.KeptDeployments || runs[len(runs)-1].Number == first.Number {
		t.Errorf("kept %d deployments, the oldest %d; want 20 without %d", len(runs), runs[len(runs)-1].Number, first.Number)
	}
}

// Rule: deleting a domain removes its deployment and history; uses and keys in use count each
// domain with a repository.
func TestDomainDeleteAndUses(t *testing.T) {
	fixture := newFixture(t)
	fixture.withRepository("alice", aliceDomain)
	fixture.withRepository("alan", alanDomain)
	fixture.deployAndWait("alice", aliceDomain)

	uses, err := fixture.service.Uses(ctx)
	if err != nil || uses[deployrules.Place{Host: "github.com", Port: 22}] != 2 {
		t.Errorf("uses %v, %v", uses, err)
	}
	keys, err := fixture.service.KeysInUse(ctx)
	if err != nil || len(keys) != 2 || keys[0].Domain != alanDomain || keys[0].Username != "alan" || !strings.HasPrefix(keys[0].Fingerprint, "SHA256:") {
		t.Errorf("keys in use %+v, %v", keys, err)
	}

	fixture.exec("DELETE FROM domains WHERE name = ?", aliceDomain)

	var left int
	if err := fixture.database.QueryRow("SELECT (SELECT count(*) FROM deployments WHERE domain = ?) + (SELECT count(*) FROM deployment_runs)", aliceDomain).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d rows of the deleted domain are left, %v", left, err)
	}
}
