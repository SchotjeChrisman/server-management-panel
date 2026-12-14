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
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/deployments"
	"serverpanel/internal/dns"
	"serverpanel/internal/ips"
	"serverpanel/internal/lostpassword"
	"serverpanel/internal/messages"
	"serverpanel/internal/notify"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/sites"
	"serverpanel/internal/usage"
	"serverpanel/internal/welcome"
)

// noSystemUsers stands in for the root service, which no route of the API asks.
type noSystemUsers struct{}

func (noSystemUsers) CreateUser(context.Context, string) error { return nil }
func (noSystemUsers) DeleteUser(context.Context, string) error { return nil }

const testAddress = "203.0.113.7:40000"

var testNow = time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)

// fixture is the API on a database file of its own, with the admins boss and second, the
// reseller hostco and its users alice and bob, a token of boss that reads, one that does
// everything and one that deploys alice.example. alice has the domains of the constants below.
type fixture struct {
	t           *testing.T
	database    *sql.DB
	store       *accounts.Store
	service     *accounts.Service
	tokens      *apitokens.Service
	log         *activity.Log
	deployments *deployments.Service
	rootService *deployingRootService
	handler     http.Handler
	readToken   string
	writeToken  string
	deployToken string
	// overDisk are the accounts the count marked over their disk space limit.
	overDisk map[string]bool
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
	if err := accounts.UpgradeSchema(ctx, database, accounts.Schema, signin.Schema, settings.Schema, apitokens.Schema, activity.Schema, activity.StepsSchema, notify.Schema, messages.Schema, welcome.Schema); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, dns.Schema, sites.CertificateSchema, deployments.Schema, apitokens.DeploySchema, lostpassword.Schema, usage.Schema); err != nil {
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
		t: t, database: database, store: store, service: service,
		tokens:      apitokens.New(database, store, now),
		log:         activity.New(database, now),
		deployments: deploymentService,
		rootService: rootService,
		overDisk:    map[string]bool{},
	}
	sessions := signin.NewSessions(database, store, settingsStore, now)
	domains := sites.New(database, store, nil, settingsStore, nil, nil, now)
	addresses := ips.New(database, store, nil, nil, nil, func(ctx context.Context) (map[string]string, error) { return dns.NamesByAddress(ctx, database) })
	noMail := func(context.Context, string, string, string) error { return nil }
	fixture.handler = NewHandler(Parts{
		Accounts: service, Tokens: fixture.tokens, Sessions: sessions,
		FirstRun:      signin.NewFirstRun(store, service, filepath.Join(t.TempDir(), "setup-code")),
		LostPassword:  lostpassword.New(database, store, settingsStore, service.ResetPassword, noMail, now),
		Settings:      settingsStore,
		Notifications: notify.New(database, settingsStore, notify.NewSender(http.DefaultTransport)),
		Activity:      fixture.log,
		Sites:         domains,
		IPs:           addresses,
		DNS:           dns.New(database, store, addresses, settingsStore, domains, nil, now),
		Usage:         usage.New(database, store, nil, usage.Reach{}, now),
		Deployments:   deploymentService,
		Welcome:       welcome.NewStore(database),
		Messages:      messages.New(database, store, now),
		IsOverDiskLimit: func(_ context.Context, username string) (bool, error) {
			return fixture.overDisk[username], nil
		},
		Now: now,
	})

	fixture.addAccount("boss", accounts.RoleAdmin, "boss", "")
	fixture.addAccount("second", accounts.RoleAdmin, "boss", "")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss", "Reseller Gold")
	fixture.addAccount("alice", accounts.RoleUser, "hostco", "Standard")
	fixture.addAccount("bob", accounts.RoleUser, "hostco", "Standard")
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

// passwordOf is the password an account gets from givePassword.
func passwordOf(username string) string {
	return "the password of " + username
}

// givePassword gives the account the password of passwordOf, for the tests that sign in.
func (fixture *fixture) givePassword(username string) {
	fixture.t.Helper()
	password := passwordOf(username)
	if err := fixture.service.ResetPassword(context.Background(), username, accounts.NewPassword{Password: password, Repeat: password}); err != nil {
		fixture.t.Fatal(err)
	}
	// A new password ends the sessions begun until now, and the clock of the tests stands still.
	fixture.exec("UPDATE accounts SET sessions_count_from = 0 WHERE username = ?", username)
}

// signIn signs the account in through the API and returns the token of its session.
func (fixture *fixture) signIn(username string) string {
	fixture.t.Helper()
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, username, passwordOf(username))
	signedIn := decodeAt[SignedIn](fixture.t, fixture.send("POST", "/api/v1/sessions", "", body), http.StatusCreated)
	if !signin.LooksLikeSessionToken(signedIn.Token) {
		fixture.t.Fatalf("the sign-in of %s answered %+v", username, signedIn)
	}
	return signedIn.Token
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

// call makes a request without a body with the header given as Authorization, from the address
// of the tests.
func (fixture *fixture) call(method, path, authorization string) *httptest.ResponseRecorder {
	return fixture.callFrom(testAddress, method, path, authorization)
}

func (fixture *fixture) callFrom(remoteAddr, method, path, authorization string) *httptest.ResponseRecorder {
	return fixture.sendFrom(remoteAddr, method, path, authorization, "")
}

// send is call with a JSON body; an empty one sends none.
func (fixture *fixture) send(method, path, authorization, body string) *httptest.ResponseRecorder {
	return fixture.sendFrom(testAddress, method, path, authorization, body)
}

func (fixture *fixture) sendFrom(remoteAddr, method, path, authorization, body string) *httptest.ResponseRecorder {
	fixture.t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.RemoteAddr = remoteAddr
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if authorization != "" {
		request.Header.Set("Authorization", authorization)
	}
	answer := httptest.NewRecorder()
	fixture.handler.ServeHTTP(answer, request)
	if contentType := answer.Header().Get("Content-Type"); answer.Code != http.StatusNoContent && contentType != "application/json; charset=utf-8" {
		fixture.t.Errorf("%s %s answers as %q, want JSON", method, path, contentType)
	}
	return answer
}

// suspend is the body that suspends an account, unsuspend the one that lets it in again.
const (
	suspend   = `{"suspended":true}`
	unsuspend = `{"suspended":false}`
)

// wantError checks that an answer has the status and is an error: a sentence, and at most the
// field and the code it is about.
func wantError(t *testing.T, what string, answer *httptest.ResponseRecorder, status int) {
	t.Helper()
	if answer.Code != status {
		t.Errorf("%s: status %d, want %d (%s)", what, answer.Code, status, answer.Body)
	}
	var body map[string]string
	err := json.Unmarshal(answer.Body.Bytes(), &body)
	delete(body, "field")
	delete(body, "code")
	if err != nil || len(body) != 1 || body["error"] == "" {
		t.Errorf("%s: the answer is %s, want an error", what, answer.Body)
	}
}

func decode[T any](t *testing.T, answer *httptest.ResponseRecorder) T {
	t.Helper()
	return decodeAt[T](t, answer, http.StatusOK)
}

func bearer(token string) string { return "Bearer " + token }

// addressOf is the address of an account of the fixture at Admin level, under the base of its role.
func addressOf(username string) string {
	switch username {
	case "boss", "second":
		return "/api/v1/admin/admins/" + username
	case "hostco":
		return "/api/v1/admin/resellers/" + username
	}
	return "/api/v1/admin/users/" + username
}

func TestListAccounts(t *testing.T) {
	fixture := newFixture(t)
	usernames := func(path string) []string {
		t.Helper()
		var names []string
		for _, listed := range decode[ManagedAccountList](t, fixture.call("GET", path, bearer(fixture.readToken))).Accounts {
			names = append(names, listed.Username)
		}
		return names
	}
	for path, want := range map[string][]string{
		"/api/v1/admin/admins":    {"boss", "second"},
		"/api/v1/admin/resellers": {"hostco"},
		"/api/v1/admin/users":     {"alice", "bob"},
		// At Reseller level an admin reaches the users it created itself, and boss created none.
		"/api/v1/reseller/users": nil,
	} {
		if got := usernames(path); !reflect.DeepEqual(got, want) {
			t.Errorf("GET %s lists %v, want %v", path, got, want)
		}
	}

	// A list without accounts is an empty list, not null. A user's domains go before the user.
	fixture.exec("DELETE FROM domains")
	fixture.exec("DELETE FROM accounts WHERE role = 'user'")
	answer := fixture.call("GET", "/api/v1/admin/users", bearer(fixture.readToken))
	if body := strings.TrimSpace(answer.Body.String()); body != `{"accounts":[]}` {
		t.Errorf("a list without accounts is %s", body)
	}
}

// Rule: a reseller's figures count its users: how many it created, and their domains with its own.
func TestAResellerCountsItsUsersAndTheirDomains(t *testing.T) {
	fixture := newFixture(t)
	hostco := decode[AccountDetails](t, fixture.call("GET", "/api/v1/admin/resellers/hostco", bearer(fixture.readToken)))
	if hostco.Account.Users != 2 || hostco.Account.Domains != 4 || len(hostco.OwnDomains) != 0 {
		t.Errorf("hostco is %+v, want 2 users, 4 domains and none of its own", hostco)
	}
}

func TestShowAccountHoldsNoCommentAndNoHash(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alice'")
	fixture.exec("INSERT INTO account_comments (username, comment) VALUES ('alice', 'a comment nobody may read')")
	fixture.exec("INSERT INTO account_comments (username, comment) VALUES ('hostco', 'a comment on hostco')")

	answer := fixture.call("GET", "/api/v1/admin/users/alice", bearer(fixture.readToken))
	raw := answer.Body.String()
	var details struct {
		Account map[string]any `json:"account"`
	}
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"username": "alice", "role": "user", "creator": "hostco", "email": "alice@example.com",
		"package": "Standard", "suspended": true, "not_finished": false, "suspended_for_bandwidth": false,
		"users": 0.0, "domains": 4.0,
	}
	for name, value := range want {
		if details.Account[name] != value {
			t.Errorf("the account's %s is %v, want %v", name, details.Account[name], value)
		}
	}
	if len(details.Account) != len(want)+2 {
		t.Errorf("the account has the fields %v, want those of %v with limits and usage", details.Account, want)
	}
	if strings.Contains(raw, "nobody may read") || strings.Contains(raw, "password") {
		t.Errorf("the answer holds a password hash or a comment: %s", raw)
	}

	// The comment has an address of its own, for whoever may modify the account: at Admin level an
	// admin modifies resellers and no users.
	comment := decode[Comment](t, fixture.call("GET", "/api/v1/admin/resellers/hostco/comment", bearer(fixture.readToken)))
	if comment.Comment != "a comment on hostco" {
		t.Errorf("the comment is %q", comment.Comment)
	}
	wantError(t, "the comment on a user at Admin level", fixture.call("GET", "/api/v1/admin/users/alice/comment", bearer(fixture.readToken)), http.StatusForbidden)
}

// Rule: a base lists one role: an account of another role is not found under it.
func TestAnAccountOfAnotherRoleIsNotFoundUnderABase(t *testing.T) {
	fixture := newFixture(t)
	write := bearer(fixture.writeToken)
	for _, path := range []string{"/api/v1/admin/resellers/alice", "/api/v1/admin/users/hostco", "/api/v1/admin/admins/alice"} {
		wantError(t, "GET "+path, fixture.call("GET", path, write), http.StatusForbidden)
		wantError(t, "PATCH "+path, fixture.send("PATCH", path, write, suspend), http.StatusForbidden)
		wantError(t, "DELETE "+path, fixture.call("DELETE", path, write), http.StatusForbidden)
	}
	wantError(t, "sign in as a user at the address of a reseller", fixture.send("POST", "/api/v1/admin/resellers/alice/sessions", write, `{}`), http.StatusForbidden)
	if fixture.isSuspended("alice") || fixture.isSuspended("hostco") || len(fixture.entries()) != 0 {
		t.Errorf("a request under the wrong base changed something: %+v", fixture.entries())
	}
}

func TestEveryRequestWithoutASecretThatCountsGetsTheSame401(t *testing.T) {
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
		"a session nobody has":         bearer(strings.Repeat("a", 64)),
		"a session token in capitals":  bearer(strings.Repeat("A", 64)),
		"a session token one too long": bearer(strings.Repeat("a", 65)),
	} {
		// Each from an address of its own, so that the brake does not answer for them.
		answer := fixture.callFrom(fmt.Sprintf("198.51.100.%d:1000", len(bodies)+1), "GET", "/api/v1/admin/users", authorization)
		wantError(t, why, answer, http.StatusUnauthorized)
		if answer.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s: no WWW-Authenticate: Bearer", why)
		}
		bodies = append(bodies, answer.Body.String())
	}
	for _, body := range bodies {
		if body != bodies[0] {
			t.Errorf("two answers without a secret that counts differ: %s and %s", bodies[0], body)
		}
	}
	// A route that does not exist says so only to a secret that counts.
	wantError(t, "no route, no token", fixture.callFrom("198.51.100.99:1", "GET", "/api/v1/nothing", ""), http.StatusUnauthorized)
	wantError(t, "no route", fixture.call("GET", "/api/v1/nothing", bearer(fixture.readToken)), http.StatusNotFound)
	wantError(t, "a method the route has not", fixture.call("PUT", "/api/v1/admin/users/alice", bearer(fixture.writeToken)), http.StatusNotFound)
}

// Rule: a secret of the shape of a session that names none is not counted by the brake of the
// address: a session that ended is not a guess.
func TestSessionsThatEndedDoNotBlockTheAddress(t *testing.T) {
	fixture := newFixture(t)
	for count := range 20 {
		ended := bearer(fmt.Sprintf("%064x", count))
		wantError(t, "a session that ended", fixture.call("GET", "/api/v1/session", ended), http.StatusUnauthorized)
	}
	if answer := fixture.call("GET", "/api/v1/admin/users", bearer(fixture.readToken)); answer.Code != http.StatusOK {
		t.Errorf("the right token after sessions that ended: status %d (%s)", answer.Code, answer.Body)
	}
}

func TestTokenCountsOnlyWhileItsOwnerCanSignIn(t *testing.T) {
	for why, change := range map[string]string{
		"an owner that is suspended":   "UPDATE accounts SET suspended = 1 WHERE username = 'boss'",
		"an owner that is deleted":     "DELETE FROM accounts WHERE username = 'boss'",
		"an owner that is unfinished":  "UPDATE accounts SET not_finished = 1 WHERE username = 'boss'",
		"a token that was not changed": "",
	} {
		fixture := newFixture(t)
		// The database keeps an account that created others; this test deletes boss all the same.
		fixture.exec("UPDATE accounts SET creator = 'second' WHERE creator = 'boss' AND username <> 'boss'")
		if change == "" {
			if answer := fixture.call("GET", "/api/v1/admin/users", bearer(fixture.readToken)); answer.Code != http.StatusOK {
				t.Errorf("%s: status %d", why, answer.Code)
			}
			continue
		}
		fixture.exec(change)
		for _, token := range []string{fixture.readToken, fixture.writeToken} {
			wantError(t, why, fixture.call("GET", "/api/v1/admin/users", bearer(token)), http.StatusUnauthorized)
		}
		wantError(t, why, fixture.send("PATCH", "/api/v1/admin/users/alice", bearer(fixture.writeToken), suspend), http.StatusUnauthorized)
		if fixture.isSuspended("alice") {
			t.Errorf("%s: its token suspended alice", why)
		}
	}
}

// Rule: a token reaches the levels its owner has now: an admin made reseller keeps its token,
// which no longer reaches Admin level.
func TestATokenReachesTheLevelsItsOwnerHas(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("UPDATE accounts SET role = 'reseller' WHERE username = 'boss'")
	wantError(t, "an admin made reseller", fixture.call("GET", "/api/v1/admin/users", bearer(fixture.readToken)), http.StatusForbidden)
	wantError(t, "an admin made reseller", fixture.send("PATCH", "/api/v1/admin/users/alice", bearer(fixture.writeToken), suspend), http.StatusForbidden)
	if fixture.isSuspended("alice") {
		t.Error("the token of a reseller suspended alice at Admin level")
	}
}

func TestSuspendAndUnsuspendSetTheMarkOutright(t *testing.T) {
	fixture := newFixture(t)
	patch := func(username, body string) ManagedAccount {
		t.Helper()
		return decode[ManagedAccount](t, fixture.send("PATCH", addressOf(username), bearer(fixture.writeToken), body))
	}

	for range 2 {
		if answered := patch("hostco", suspend); !answered.Suspended || answered.Username != "hostco" || !fixture.isSuspended("hostco") {
			t.Fatalf("after suspend the answer is %+v and the mark is %v", answered, fixture.isSuspended("hostco"))
		}
	}
	for range 2 {
		if answered := patch("hostco", unsuspend); answered.Suspended || fixture.isSuspended("hostco") {
			t.Fatalf("after unsuspend the answer is %+v and the mark is %v", answered, fixture.isSuspended("hostco"))
		}
	}
	patch("alice", suspend)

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

// Rule: a body is one JSON object of the route's fields: anything else is refused before the
// route does anything.
func TestABodyThatIsNotTheRoutesIsRefused(t *testing.T) {
	fixture := newFixture(t)
	write := bearer(fixture.writeToken)
	for body, status := range map[string]int{
		`{"suspended":true,"suspended":false}`: http.StatusBadRequest,
		`{"suspended":true,"role":"admin"}`:    http.StatusBadRequest,
		`{"suspended":true} {}`:                http.StatusBadRequest,
		`[{"suspended":true}]`:                 http.StatusBadRequest,
		`{"suspended":"yes"}`:                  http.StatusBadRequest,
	} {
		wantError(t, "the body "+body, fixture.send("PATCH", "/api/v1/admin/users/alice", write, body), status)
	}
	asForm := httptest.NewRequest("PATCH", "/api/v1/admin/users/alice", strings.NewReader("suspended=true"))
	asForm.RemoteAddr = testAddress
	asForm.Header.Set("Authorization", write)
	asForm.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	answer := httptest.NewRecorder()
	fixture.handler.ServeHTTP(answer, asForm)
	wantError(t, "a form", answer, http.StatusUnsupportedMediaType)
	if fixture.isSuspended("alice") || len(fixture.entries()) != 0 {
		t.Errorf("a refused body suspended alice or wrote to Activity: %+v", fixture.entries())
	}
}

func TestAReadTokenChangesNothing(t *testing.T) {
	fixture := newFixture(t)
	read := bearer(fixture.readToken)
	for _, username := range []string{"alice", "nobody"} {
		wantError(t, "a read token on "+username, fixture.send("PATCH", addressOf(username), read, suspend), http.StatusForbidden)
	}
	wantError(t, "a read token signs in as", fixture.send("POST", "/api/v1/admin/resellers/hostco/sessions", read, `{}`), http.StatusForbidden)
	if fixture.isSuspended("alice") || len(fixture.entries()) != 0 {
		t.Errorf("a read token suspended alice or wrote to Activity: %+v", fixture.entries())
	}
	// It reads like the other one.
	if answer := fixture.call("GET", "/api/v1/admin/users/alice", read); answer.Code != http.StatusOK {
		t.Errorf("a read token reads alice: status %d", answer.Code)
	}
}

func TestWhatTheAccountServiceRefuses(t *testing.T) {
	fixture := newFixture(t)
	write := bearer(fixture.writeToken)
	// The owner's own account and one that does not exist get the same answer.
	itself := fixture.send("PATCH", "/api/v1/admin/admins/boss", write, suspend)
	nobody := fixture.send("PATCH", "/api/v1/admin/admins/nobody", write, suspend)
	wantError(t, "the owner itself", itself, http.StatusForbidden)
	wantError(t, "no such account", nobody, http.StatusForbidden)
	if itself.Body.String() != nobody.Body.String() {
		t.Errorf("the answers differ: %s and %s", itself.Body, nobody.Body)
	}
	wantError(t, "reading no such account", fixture.call("GET", "/api/v1/admin/users/nobody", write), http.StatusForbidden)
	wantError(t, "a name with characters of no username", fixture.send("PATCH", "/api/v1/admin/users/%3Cb%3E", write, suspend), http.StatusForbidden)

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
	answer := fixture.send("PATCH", "/api/v1/admin/users/alice", bearer(fixture.writeToken), suspend)
	wantError(t, "a failure", answer, http.StatusInternalServerError)
	if strings.Contains(answer.Body.String(), "the disk is full") {
		t.Errorf("the answer says why the panel failed: %s", answer.Body)
	}
	entries := fixture.entries()
	// The handler may have failed before it looked at the account in the address, so the entry
	// is the owner's, as a failed page of the owner's is.
	if len(entries) != 1 || entries[0].What != "Change user" || entries[0].For != "boss" || entries[0].Result != activity.Failed {
		t.Errorf("Activity holds %+v, want one failed entry without the name in the address", entries)
	}
}

func TestWrongTokensBlockTheirAddress(t *testing.T) {
	fixture := newFixture(t)
	const limit = 10
	for count := 1; count <= limit; count++ {
		wantError(t, "a wrong token", fixture.call("GET", "/api/v1/admin/users", bearer("spt_wrong")), http.StatusUnauthorized)
	}
	wantError(t, "the right token after ten wrong ones from its address",
		fixture.call("GET", "/api/v1/admin/users", bearer(fixture.readToken)), http.StatusTooManyRequests)
	wantError(t, "a change after ten wrong ones",
		fixture.send("PATCH", "/api/v1/admin/users/alice", bearer(fixture.writeToken), suspend), http.StatusTooManyRequests)
	if fixture.isSuspended("alice") {
		t.Error("a request from a blocked address suspended alice")
	}
	if answer := fixture.callFrom("198.51.100.20:1000", "GET", "/api/v1/admin/users", bearer(fixture.readToken)); answer.Code != http.StatusOK {
		t.Errorf("the right token from another address: status %d", answer.Code)
	}
}

// The API is given no cookie jar to look into: a request with the session cookie of the pages
// and no token is one without a token.
func TestCookiesAreNotLookedAt(t *testing.T) {
	fixture := newFixture(t)
	alice := fixture.prepareSignIn("alice")
	request := httptest.NewRequest("GET", "/api/v1/session", nil)
	request.RemoteAddr = testAddress
	request.AddCookie(&http.Cookie{Name: "__Host-panel_session", Value: alice})
	answer := httptest.NewRecorder()
	fixture.handler.ServeHTTP(answer, request)
	wantError(t, "a cookie and no token", answer, http.StatusUnauthorized)
}

// prepareSignIn gives the account its password and signs it in.
func (fixture *fixture) prepareSignIn(username string) string {
	fixture.t.Helper()
	fixture.givePassword(username)
	return fixture.signIn(username)
}

// Rule: a session token signs in, reaches what the account reaches, and is gone once it signs
// out; a wrong password gets no session.
func TestASessionThroughTheAPI(t *testing.T) {
	fixture := newFixture(t)
	fixture.givePassword("alice")
	wrong := fixture.send("POST", "/api/v1/sessions", "", `{"username":"alice","password":"not it"}`)
	wantError(t, "a wrong password", wrong, http.StatusUnauthorized)
	if !strings.Contains(wrong.Body.String(), CodeWrongNameOrPassword) {
		t.Errorf("a wrong password answers %s", wrong.Body)
	}

	alice := bearer(fixture.signIn("alice"))
	session := decode[Session](t, fixture.call("GET", "/api/v1/session", alice))
	if session.Account.Username != "alice" || session.ActingFor != "" || !slices.Equal(session.Levels, []string{"user"}) {
		t.Errorf("the session is %+v", session)
	}
	wantError(t, "a user at Admin level", fixture.call("GET", "/api/v1/admin/users", alice), http.StatusForbidden)
	wantError(t, "a user reads an account at Admin level", fixture.call("GET", "/api/v1/admin/users/alice", alice), http.StatusForbidden)

	if answer := fixture.call("DELETE", "/api/v1/session", alice); answer.Code != http.StatusNoContent {
		t.Fatalf("signing out: status %d (%s)", answer.Code, answer.Body)
	}
	wantError(t, "a session that signed out", fixture.call("GET", "/api/v1/session", alice), http.StatusUnauthorized)
}

// Rule: every account makes tokens of its own with its session and the current password, and a
// token does not make tokens; a deploy token is only for a domain of the account's own accounts.
func TestEveryAccountMakesTokensOfItsOwn(t *testing.T) {
	fixture := newFixture(t)
	fixture.givePassword("bob")
	bob := bearer(fixture.signIn("bob"))
	newToken := func(can, domain, password string) string {
		return fmt.Sprintf(`{"name":"CI","can":%q,"domain":%q,"current_password":%q}`, can, domain, password)
	}

	created := decodeAt[CreatedToken](t, fixture.send("POST", "/api/v1/tokens", bob, newToken("read", "", passwordOf("bob"))), http.StatusCreated)
	session := decode[Session](t, fixture.call("GET", "/api/v1/session", bearer(created.Secret)))
	if session.Account.Username != "bob" {
		t.Errorf("bob's token is a token of %+v", session.Account)
	}
	wantError(t, "a token makes a token", fixture.send("POST", "/api/v1/tokens", bearer(fixture.writeToken), newToken("read", "", passwordOf("boss"))), http.StatusForbidden)
	wantError(t, "a wrong current password", fixture.send("POST", "/api/v1/tokens", bob, newToken("read", "", "not it")), http.StatusUnprocessableEntity)

	notBobs := fixture.send("POST", "/api/v1/tokens", bob, newToken("deploy", deployedDomain, passwordOf("bob")))
	wantError(t, "a deploy token for alice's domain", notBobs, http.StatusUnprocessableEntity)
	if !strings.Contains(notBobs.Body.String(), `"field":"domain"`) {
		t.Errorf("the refusal is %s, want it on the field domain", notBobs.Body)
	}
	listed := decode[TokenList](t, fixture.call("GET", "/api/v1/tokens", bob))
	if len(listed.Tokens) != 1 || listed.Tokens[0].ID != created.Token.ID {
		t.Errorf("bob's tokens are %+v, want the one it made", listed.Tokens)
	}

	// Revoking a token of somebody else is refused as one that is not there.
	wantError(t, "revoking boss's first token", fixture.call("DELETE", "/api/v1/tokens/1", bob), http.StatusForbidden)
	if answer := fixture.call("DELETE", fmt.Sprintf("/api/v1/tokens/%d", created.Token.ID), bob); answer.Code != http.StatusNoContent {
		t.Fatalf("revoking its own token: status %d (%s)", answer.Code, answer.Body)
	}
	wantError(t, "a revoked token", fixture.call("GET", "/api/v1/session", bearer(created.Secret)), http.StatusUnauthorized)
}

// Rule: the reseller makes a deploy token of a domain of its user.
func TestAResellerMakesADeployTokenOfItsUsersDomain(t *testing.T) {
	fixture := newFixture(t)
	hostco := bearer(fixture.prepareSignIn("hostco"))
	body := fmt.Sprintf(`{"name":"CI","can":"deploy","domain":%q,"current_password":%q}`, otherDeployedDomain, passwordOf("hostco"))
	created := decodeAt[CreatedToken](t, fixture.send("POST", "/api/v1/tokens", hostco, body), http.StatusCreated)
	decodeAt[StartedDeployment](t, fixture.call("POST", deploymentsAddress(otherDeployedDomain), bearer(created.Secret)), http.StatusAccepted)
	fixture.deployments.Wait()
}

// Rule: Sign in as gives a second session and keeps the caller's own; whoever acts does not sign
// in as a third account, and an acting session has no way to the own sign-in of the account.
func TestSignInAsKeepsTheOwnSession(t *testing.T) {
	fixture := newFixture(t)
	hostco := bearer(fixture.prepareSignIn("hostco"))
	acting := decodeAt[SignedIn](t, fixture.send("POST", "/api/v1/reseller/users/alice/sessions", hostco, `{}`), http.StatusCreated)
	asAlice := bearer(acting.Token)

	session := decode[Session](t, fixture.call("GET", "/api/v1/session", asAlice))
	if session.Account.Username != "alice" || session.ActingFor == "" {
		t.Errorf("the acting session is %+v", session)
	}
	if own := decode[Session](t, fixture.call("GET", "/api/v1/session", hostco)); own.Account.Username != "hostco" {
		t.Errorf("hostco's own session is %+v", own)
	}
	wantError(t, "acting, a third account", fixture.send("POST", "/api/v1/reseller/users/bob/sessions", asAlice, `{}`), http.StatusForbidden)
	wantError(t, "acting, the tokens", fixture.call("GET", "/api/v1/tokens", asAlice), http.StatusForbidden)
	wantError(t, "a level the caller has not", fixture.send("POST", "/api/v1/admin/users/alice/sessions", hostco, `{}`), http.StatusForbidden)

	// A token that does everything signs in as too.
	byToken := decodeAt[SignedIn](t, fixture.send("POST", "/api/v1/admin/resellers/hostco/sessions", bearer(fixture.writeToken), `{}`), http.StatusCreated)
	if session := decode[Session](t, fixture.call("GET", "/api/v1/session", bearer(byToken.Token))); session.Account.Username != "hostco" {
		t.Errorf("the session of the token is %+v", session)
	}
	var started []string
	for _, entry := range fixture.entries() {
		started = append(started, entry.What+" by "+entry.StartedBy)
	}
	want := []string{"Sign in as hostco by boss (token Deploy from CI)", "Sign in as alice by hostco"}
	if !slices.Equal(started, want) {
		t.Errorf("Activity holds %v, want %v", started, want)
	}
}

// Rule: the description names every route of the table, each once, with its method.
func TestTheDescriptionNamesEveryRoute(t *testing.T) {
	fixture := newFixture(t)
	answer := fixture.call("GET", "/api/v1/openapi.json", "")
	var description struct {
		OpenAPI string                               `json:"openapi"`
		Paths   map[string]map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(answer.Body.Bytes(), &description); err != nil {
		t.Fatalf("the description %s: %v", answer.Body, err)
	}
	if !strings.HasPrefix(description.OpenAPI, "3.1") {
		t.Errorf("the description is OpenAPI %q", description.OpenAPI)
	}
	var described []string
	for path, operations := range description.Paths {
		for method := range operations {
			described = append(described, strings.ToUpper(method)+" "+path)
		}
	}
	var routes []string
	for _, entry := range NewHandler(Parts{Now: time.Now}).(*handler).table {
		routes = append(routes, entry.method+" "+entry.path)
	}
	slices.Sort(described)
	slices.Sort(routes)
	if !slices.Equal(described, routes) {
		t.Errorf("the description names\n%v, the table\n%v", described, routes)
	}
}

// Rule: a PATCH changes one thing: a body with a package and a suspension changes neither.
func TestAPatchWithTwoChangesChangesNothing(t *testing.T) {
	fixture := newFixture(t)
	limits, err := json.Marshal(accounts.UnlimitedLimits())
	if err != nil {
		t.Fatal(err)
	}
	fixture.exec("INSERT INTO packages (owner, kind, name, limits) VALUES ('boss', 'reseller', 'Platinum', ?)", string(limits))
	path, write := "/api/v1/admin/resellers/hostco", bearer(fixture.writeToken)
	answer := fixture.send("PATCH", path, write, `{"package":"Platinum","suspended":true}`)
	wantError(t, "a package and a suspension", answer, http.StatusUnprocessableEntity)
	if fixture.isSuspended("hostco") || len(fixture.entries()) != 0 {
		t.Errorf("a refused PATCH suspended hostco or wrote to Activity: %+v", fixture.entries())
	}
	// Alone, the package is one hostco may be given.
	if given := decode[ManagedAccount](t, fixture.send("PATCH", path, write, `{"package":"Platinum"}`)); given.Package != "Platinum" {
		t.Errorf("after giving the package hostco is %+v", given)
	}
}

// Rule: setting limits replaces every one, so a body that leaves one out is refused on its name.
func TestLimitsLeftOutAreRefused(t *testing.T) {
	fixture := newFixture(t)
	path := "/api/v1/admin/resellers/hostco/limits"
	write := bearer(fixture.writeToken)
	before := fixture.call("GET", "/api/v1/admin/resellers/hostco", write).Body.String()
	full, err := json.Marshal(LimitsOf(accounts.UnlimitedLimits()))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(full, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "disk_space")
	withoutOne, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	answer := fixture.send("PUT", path, write, string(withoutOne))
	wantError(t, "a limit left out", answer, http.StatusUnprocessableEntity)
	if !strings.Contains(answer.Body.String(), `"field":"disk_space"`) {
		t.Errorf("the refusal is %s, want it on disk_space", answer.Body)
	}
	if after := fixture.call("GET", "/api/v1/admin/resellers/hostco", write).Body.String(); after != before {
		t.Errorf("a refused body changed hostco:\n%s\n%s", before, after)
	}
	// The whole body is taken, and the account then names no package.
	changed := decode[ManagedAccount](t, fixture.send("PUT", path, write, string(full)))
	if changed.Package != "" || changed.Limits.Domains != nil {
		t.Errorf("after setting every limit hostco is %+v", changed)
	}
}
