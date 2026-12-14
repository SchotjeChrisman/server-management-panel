package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/deployments"
	"serverpanel/internal/ips"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/sites"
)

// noSystemUsers stands in for the root service, which no route of the API asks.
type noSystemUsers struct{}

func (noSystemUsers) CreateUser(context.Context, string) error { return nil }
func (noSystemUsers) DeleteUser(context.Context, string) error { return nil }

const testAddress = "203.0.113.7:40000"

var testNow = time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)

// fixture is the API on a database file of its own, with the admins boss and second, the
// reseller hostco and its user alice, a token of boss that reads, one that does everything and
// one that deploys alice.example. alice has the domains of the constants below.
type fixture struct {
	t           *testing.T
	database    *sql.DB
	store       *accounts.Store
	tokens      *apitokens.Service
	log         *activity.Log
	deployments *deployments.Service
	rootService *deployingRootService
	handler     http.Handler
	readToken   string
	writeToken  string
	deployToken string
	// overDisk are the accounts the count marked over their disk space limit, and unnamed the
	// routes the table of routes that add data leaves out.
	overDisk map[string]bool
	unnamed  map[string]bool
}

// routesAddingData stands in for the pages' table of routes.
var routesAddingData = map[string]bool{
	startDeploymentPath:                          true,
	"POST /api/v1/accounts/{username}/suspend":   false,
	"POST /api/v1/accounts/{username}/unsuspend": false,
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
	if err := accounts.UpgradeSchema(ctx, database, accounts.Schema, signin.Schema, settings.Schema, apitokens.Schema, activity.Schema, activity.StepsSchema); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, sites.CertificateSchema, deployments.Schema, apitokens.DeploySchema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return testNow }
	anyUsername := func(string) error { return nil }
	service := accounts.NewService(store, noSystemUsers{}, anyUsername, now)
	rootService := &deployingRootService{release: make(chan struct{})}
	deploymentService := deployments.New(database, store, rootService, everyGitServer{}, now)
	t.Cleanup(deploymentService.Wait)
	fixture := &fixture{
		t: t, database: database, store: store,
		tokens:      apitokens.New(database, store, now),
		log:         activity.New(database, now),
		deployments: deploymentService,
		rootService: rootService,
		overDisk:    map[string]bool{},
		unnamed:     map[string]bool{},
	}
	domains := sites.New(database, store, nil, settingsStore, nil, nil, now)
	diskGuard := DiskGuard{
		RouteAddsData: func(pattern string) (bool, bool) {
			isAddingData, isNamed := routesAddingData[pattern]
			return isAddingData, isNamed && !fixture.unnamed[pattern]
		},
		IsOverDiskLimit: func(_ context.Context, username string) (bool, error) { return fixture.overDisk[username], nil },
	}
	fixture.handler = NewHandler(service, fixture.tokens, signin.NewSessions(database, store, settingsStore, now), fixture.log, domains, deploymentService, diskGuard, now)

	fixture.addAccount("boss", accounts.RoleAdmin, "boss", "")
	fixture.addAccount("second", accounts.RoleAdmin, "boss", "")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss", "Reseller Gold")
	fixture.addAccount("alice", accounts.RoleUser, "hostco", "Standard")
	fixture.readToken = fixture.createToken("boss", "Monitoring", apitokens.CanRead)
	fixture.writeToken = fixture.createToken("boss", "Deploy from CI", apitokens.CanEverything)
	fixture.addDomain(deployedDomain, false, true)
	fixture.addDomain(otherDeployedDomain, false, true)
	fixture.addDomain(domainWithoutRepository, false, false)
	fixture.addDomain(unfinishedDomain, true, true)
	fixture.deployToken = fixture.createDeployToken("Deploy alice", deployedDomain)
	return fixture
}

// addAccount writes the row of an account as the account service would, without the password
// hash that costs seconds.
func (fixture *fixture) addAccount(username string, role accounts.Role, creator, packageName string) {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, ?, ?, ?, 'a hash nobody may read', '{}', '', ?, 0, 0, 0)`,
		username, string(role), creator, username+"@example.com", packageName)
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

// addDomain writes the row of a domain of alice and, when hasRepository says so, its repository.
func (fixture *fixture) addDomain(name string, isNotFinished, hasRepository bool) {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES (?, 'alice', 0, ?, 256, 64, 60, 1, 0)`, name, isNotFinished)
	if hasRepository {
		fixture.exec(`INSERT INTO deployments (domain, username, repository, branch, script, public_key, changed)
			VALUES (?, 'alice', 'git@git.example:site.git', 'main', '', 'key', 0)`, name)
	}
}

func (fixture *fixture) createDeployToken(name, domain string) string {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(context.Background(), "boss")
	if err != nil || !found {
		fixture.t.Fatalf("there is no account boss: %v", err)
	}
	_, secret, err := fixture.tokens.Create(context.Background(), account, apitokens.NewToken{Name: name, Can: string(apitokens.CanDeploy), Domain: domain})
	if err != nil {
		fixture.t.Fatal(err)
	}
	return secret
}

func (fixture *fixture) createToken(owner, name string, can apitokens.Scope) string {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(context.Background(), owner)
	if err != nil || !found {
		fixture.t.Fatalf("there is no account %s: %v", owner, err)
	}
	_, secret, err := fixture.tokens.Create(context.Background(), account, apitokens.NewToken{Name: name, Can: string(can)})
	if err != nil {
		fixture.t.Fatal(err)
	}
	return secret
}

func (fixture *fixture) isSuspended(username string) bool {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(context.Background(), username)
	if err != nil || !found {
		fixture.t.Fatalf("there is no account %s: %v", username, err)
	}
	return account.Suspended
}

func (fixture *fixture) entries() []activity.Entry {
	fixture.t.Helper()
	entries, err := fixture.log.Entries(context.Background())
	if err != nil {
		fixture.t.Fatal(err)
	}
	// The number the log gave each entry is not what these tests are about.
	for position := range entries {
		entries[position].Number = 0
	}
	return entries
}

// call makes a request with the header given as Authorization, from the address of the tests.
func (fixture *fixture) call(method, path, authorization string) *httptest.ResponseRecorder {
	return fixture.callFrom(testAddress, method, path, authorization)
}

func (fixture *fixture) callFrom(remoteAddr, method, path, authorization string) *httptest.ResponseRecorder {
	fixture.t.Helper()
	request := httptest.NewRequest(method, path, nil)
	request.RemoteAddr = remoteAddr
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	answer := httptest.NewRecorder()
	fixture.handler.ServeHTTP(answer, request)
	if contentType := answer.Header().Get("Content-Type"); contentType != "application/json; charset=utf-8" {
		fixture.t.Errorf("%s %s answers as %q, want JSON", method, path, contentType)
	}
	return answer
}

// wantError checks that an answer has the status and is {"error":"<sentence>"} and nothing else.
func wantError(t *testing.T, what string, answer *httptest.ResponseRecorder, status int) {
	t.Helper()
	if answer.Code != status {
		t.Errorf("%s: status %d, want %d (%s)", what, answer.Code, status, answer.Body)
	}
	var body map[string]string
	if err := json.Unmarshal(answer.Body.Bytes(), &body); err != nil || len(body) != 1 || body["error"] == "" {
		t.Errorf("%s: the answer is %s, want an object with the one field error", what, answer.Body)
	}
}

func decode[T any](t *testing.T, answer *httptest.ResponseRecorder) T {
	t.Helper()
	if answer.Code != http.StatusOK {
		t.Fatalf("status %d: %s", answer.Code, answer.Body)
	}
	var body T
	decoder := json.NewDecoder(answer.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		t.Fatalf("the answer %s: %v", answer.Body, err)
	}
	return body
}

func bearer(token string) string { return "Bearer " + token }

func TestListAccounts(t *testing.T) {
	fixture := newFixture(t)
	usernames := func(path string) []string {
		t.Helper()
		var names []string
		for _, listed := range decode[accountList](t, fixture.call("GET", path, bearer(fixture.readToken))).Accounts {
			names = append(names, listed.Username)
		}
		return names
	}
	for path, want := range map[string][]string{
		"/api/v1/accounts":               {"boss", "second", "hostco", "alice"},
		"/api/v1/accounts?role=admin":    {"boss", "second"},
		"/api/v1/accounts?role=reseller": {"hostco"},
		"/api/v1/accounts?role=user":     {"alice"},
	} {
		if got := usernames(path); !reflect.DeepEqual(got, want) {
			t.Errorf("GET %s lists %v, want %v", path, got, want)
		}
	}
	for _, role := range []string{"Admin", "owner", "admin,user"} {
		wantError(t, "the role "+role, fixture.call("GET", "/api/v1/accounts?role="+role, bearer(fixture.readToken)), http.StatusUnprocessableEntity)
	}

	// A list without accounts is an empty list, not null. A user's domains go before the user.
	fixture.exec("DELETE FROM domains")
	fixture.exec("DELETE FROM accounts WHERE role = 'user'")
	answer := fixture.call("GET", "/api/v1/accounts?role=user", bearer(fixture.readToken))
	if body := strings.TrimSpace(answer.Body.String()); body != `{"accounts":[]}` {
		t.Errorf("a list without accounts is %s", body)
	}
}

func TestShowAccountGivesTheSevenFieldsAndNothingElse(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alice'")
	fixture.exec("INSERT INTO account_comments (username, comment) VALUES ('alice', 'a comment nobody may read')")

	answer := fixture.call("GET", "/api/v1/accounts/alice", bearer(fixture.readToken))
	raw := answer.Body.String()
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"username": "alice", "role": "user", "creator": "hostco", "email": "alice@example.com",
		"package": "Standard", "suspended": true, "not_finished": false,
	}
	if !reflect.DeepEqual(fields, want) {
		t.Errorf("the account is %v, want %v", fields, want)
	}
	if strings.Contains(raw, "nobody may read") {
		t.Errorf("the answer holds a password hash or a comment: %s", raw)
	}

	// The list gives the same fields.
	list := fixture.call("GET", "/api/v1/accounts?role=user", bearer(fixture.readToken)).Body.String()
	if strings.Contains(list, "nobody may read") || !strings.Contains(list, `"not_finished":false`) {
		t.Errorf("the list is %s", list)
	}
}

func TestEveryRequestWithoutATokenThatCountsGetsTheSame401(t *testing.T) {
	fixture := newFixture(t)
	revoked := fixture.createToken("second", "Revoked", apitokens.CanRead)
	fixture.exec("DELETE FROM api_tokens WHERE name = 'Revoked'")
	ended := fixture.createToken("second", "Ended", apitokens.CanRead)
	fixture.exec("UPDATE api_tokens SET ends = ? WHERE name = 'Ended'", testNow.UnixNano())

	var bodies []string
	for why, authorization := range map[string]string{
		"no header":                    "",
		"an unknown token":             bearer("spt_" + strings.Repeat("0", 64)),
		"a revoked token":              bearer(revoked),
		"an ended token":               bearer(ended),
		"the token without Bearer":     fixture.readToken,
		"the token as Basic":           "Basic " + fixture.readToken,
		"bearer in lower case":         "bearer " + fixture.readToken,
		"two spaces before the token":  "Bearer  " + fixture.readToken,
		"something after the token":    bearer(fixture.readToken) + " x",
		"the token of nobody's shape":  bearer("x"),
		"the hash the database keeps?": bearer(strings.Repeat("a", 64)),
	} {
		// Each from an address of its own, so that the brake does not answer for them.
		answer := fixture.callFrom(fmt.Sprintf("198.51.100.%d:1000", len(bodies)+1), "GET", "/api/v1/accounts", authorization)
		wantError(t, why, answer, http.StatusUnauthorized)
		if answer.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s: no WWW-Authenticate: Bearer", why)
		}
		bodies = append(bodies, answer.Body.String())
	}
	for _, body := range bodies {
		if body != bodies[0] {
			t.Errorf("two answers without a token that counts differ: %s and %s", bodies[0], body)
		}
	}
	// A route that does not exist says so only to a token that counts.
	wantError(t, "no route, no token", fixture.callFrom("198.51.100.99:1", "GET", "/api/v1/nothing", ""), http.StatusUnauthorized)
	wantError(t, "no route", fixture.call("GET", "/api/v1/nothing", bearer(fixture.readToken)), http.StatusNotFound)
	wantError(t, "a method the route has not", fixture.call("DELETE", "/api/v1/accounts/alice", bearer(fixture.writeToken)), http.StatusNotFound)
}

func TestTokenCountsOnlyWhileItsOwnerIsAnAdminThatCanSignIn(t *testing.T) {
	for why, change := range map[string]string{
		"an owner that is suspended":   "UPDATE accounts SET suspended = 1 WHERE username = 'boss'",
		"an owner that is deleted":     "DELETE FROM accounts WHERE username = 'boss'",
		"an owner that is no admin":    "UPDATE accounts SET role = 'reseller' WHERE username = 'boss'",
		"an owner that is unfinished":  "UPDATE accounts SET not_finished = 1 WHERE username = 'boss'",
		"a token that was not changed": "",
	} {
		fixture := newFixture(t)
		// The database keeps an account that created others; this test deletes boss all the same.
		fixture.exec("UPDATE accounts SET creator = 'second' WHERE creator = 'boss' AND username <> 'boss'")
		if change == "" {
			if answer := fixture.call("GET", "/api/v1/accounts", bearer(fixture.readToken)); answer.Code != http.StatusOK {
				t.Errorf("%s: status %d", why, answer.Code)
			}
			continue
		}
		fixture.exec(change)
		for _, token := range []string{fixture.readToken, fixture.writeToken} {
			wantError(t, why, fixture.call("GET", "/api/v1/accounts", bearer(token)), http.StatusUnauthorized)
		}
		wantError(t, why, fixture.call("POST", "/api/v1/accounts/alice/suspend", bearer(fixture.writeToken)), http.StatusUnauthorized)
		if fixture.isSuspended("alice") {
			t.Errorf("%s: its token suspended alice", why)
		}
	}
}

func TestSuspendAndUnsuspendSetTheMarkOutright(t *testing.T) {
	fixture := newFixture(t)
	post := func(path string) account {
		t.Helper()
		return decode[account](t, fixture.call("POST", path, bearer(fixture.writeToken)))
	}

	for range 2 {
		if answered := post("/api/v1/accounts/hostco/suspend"); !answered.Suspended || answered.Username != "hostco" || !fixture.isSuspended("hostco") {
			t.Fatalf("after suspend the answer is %+v and the mark is %v", answered, fixture.isSuspended("hostco"))
		}
	}
	for range 2 {
		if answered := post("/api/v1/accounts/hostco/unsuspend"); answered.Suspended || fixture.isSuspended("hostco") {
			t.Fatalf("after unsuspend the answer is %+v and the mark is %v", answered, fixture.isSuspended("hostco"))
		}
	}
	post("/api/v1/accounts/alice/suspend")

	var got []activity.Entry
	for _, entry := range fixture.entries() {
		if !entry.Started.Equal(testNow) || entry.Took != 0 {
			t.Errorf("the entry %+v has not the moment of the request", entry)
		}
		entry.Started = time.Time{}
		got = append(got, entry)
	}
	byToken := "boss (token Deploy from CI)"
	want := []activity.Entry{
		{What: "Suspend user alice", For: "alice", StartedBy: byToken, Result: activity.Done},
		{What: "Unsuspend reseller hostco", For: "hostco", StartedBy: byToken, Result: activity.Done},
		{What: "Unsuspend reseller hostco", For: "hostco", StartedBy: byToken, Result: activity.Done},
		{What: "Suspend reseller hostco", For: "hostco", StartedBy: byToken, Result: activity.Done},
		{What: "Suspend reseller hostco", For: "hostco", StartedBy: byToken, Result: activity.Done},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Activity holds\n%+v, want\n%+v", got, want)
	}
}

func TestAReadTokenChangesNothing(t *testing.T) {
	fixture := newFixture(t)
	for _, path := range []string{"/api/v1/accounts/alice/suspend", "/api/v1/accounts/alice/unsuspend", "/api/v1/accounts/nobody/suspend"} {
		wantError(t, "a read token on "+path, fixture.call("POST", path, bearer(fixture.readToken)), http.StatusForbidden)
	}
	if fixture.isSuspended("alice") || len(fixture.entries()) != 0 {
		t.Errorf("a read token suspended alice or wrote to Activity: %+v", fixture.entries())
	}
	// It reads like the other one.
	if answer := fixture.call("GET", "/api/v1/accounts/alice", bearer(fixture.readToken)); answer.Code != http.StatusOK {
		t.Errorf("a read token reads alice: status %d", answer.Code)
	}
}

func TestWhatTheAccountServiceRefuses(t *testing.T) {
	fixture := newFixture(t)
	write := bearer(fixture.writeToken)
	// The owner's own account and one that does not exist get the same answer.
	itself := fixture.call("POST", "/api/v1/accounts/boss/suspend", write)
	nobody := fixture.call("POST", "/api/v1/accounts/nobody/suspend", write)
	wantError(t, "the owner itself", itself, http.StatusForbidden)
	wantError(t, "no such account", nobody, http.StatusForbidden)
	if itself.Body.String() != nobody.Body.String() {
		t.Errorf("the answers differ: %s and %s", itself.Body, nobody.Body)
	}
	wantError(t, "reading no such account", fixture.call("GET", "/api/v1/accounts/nobody", write), http.StatusForbidden)
	wantError(t, "a name with characters of no username", fixture.call("POST", "/api/v1/accounts/%3Cb%3E/suspend", write), http.StatusForbidden)

	for _, entry := range fixture.entries() {
		t.Errorf("a refused request wrote to Activity: %+v", entry)
	}
}

// A rule of the account service can refuse a change only when the owner changed between the
// token's check and the change, so the answer for it is tried on its own.
func TestARefusalByARuleIs422WithItsSentence(t *testing.T) {
	answer := httptest.NewRecorder()
	answerServiceError(answer, &accounts.FieldError{Message: "One admin must stay that is not suspended."})
	wantError(t, "a refusal by a rule", answer, http.StatusUnprocessableEntity)
	if !strings.Contains(answer.Body.String(), "One admin must stay that is not suspended.") {
		t.Errorf("the answer is %s, want the sentence of the rule", answer.Body)
	}
}

func TestAFailureOfThePanelIs500AndAFailedEntry(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("CREATE TRIGGER refuse_the_mark BEFORE UPDATE OF suspended ON accounts BEGIN SELECT RAISE(ABORT, 'the disk is full'); END")
	answer := fixture.call("POST", "/api/v1/accounts/alice/suspend", bearer(fixture.writeToken))
	wantError(t, "a failure", answer, http.StatusInternalServerError)
	if strings.Contains(answer.Body.String(), "the disk is full") {
		t.Errorf("the answer says why the panel failed: %s", answer.Body)
	}
	entries := fixture.entries()
	if len(entries) != 1 || entries[0].What != "Suspend an account" || entries[0].For != activity.ForServer || entries[0].Result != activity.Failed {
		t.Errorf("Activity holds %+v, want one failed entry without the name in the address", entries)
	}
}

func TestWrongTokensBlockTheirAddress(t *testing.T) {
	fixture := newFixture(t)
	const limit = 10
	for count := 1; count <= limit; count++ {
		wantError(t, "a wrong token", fixture.call("GET", "/api/v1/accounts", bearer("spt_wrong")), http.StatusUnauthorized)
	}
	wantError(t, "the right token after ten wrong ones from its address",
		fixture.call("GET", "/api/v1/accounts", bearer(fixture.readToken)), http.StatusTooManyRequests)
	wantError(t, "a change after ten wrong ones",
		fixture.call("POST", "/api/v1/accounts/alice/suspend", bearer(fixture.writeToken)), http.StatusTooManyRequests)
	if fixture.isSuspended("alice") {
		t.Error("a request from a blocked address suspended alice")
	}
	if answer := fixture.callFrom("198.51.100.20:1000", "GET", "/api/v1/accounts", bearer(fixture.readToken)); answer.Code != http.StatusOK {
		t.Errorf("the right token from another address: status %d", answer.Code)
	}
}

// The API is given no cookie jar to look into: a request with the session cookie of the pages
// and no token is one without a token.
func TestCookiesAreNotLookedAt(t *testing.T) {
	fixture := newFixture(t)
	request := httptest.NewRequest("GET", "/api/v1/accounts", nil)
	request.RemoteAddr = testAddress
	request.AddCookie(&http.Cookie{Name: "__Host-panel_session", Value: fixture.readToken})
	answer := httptest.NewRecorder()
	fixture.handler.ServeHTTP(answer, request)
	wantError(t, "a cookie and no token", answer, http.StatusUnauthorized)
}
