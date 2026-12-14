package apitokens

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/sites"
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

// fixture is the tokens on a database file of its own, with the admins boss and second, the
// reseller hostco and its user alice, who has the finished domain example.com and the domain
// coming.example, which is not finished.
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
	if err := upgradeToDeployTokens(ctx, database); err != nil {
		t.Fatal(err)
	}
	clock := &testClock{now: time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)}
	fixture := &fixture{t: t, clock: clock, database: database, store: store, service: New(database, store, clock.Now)}
	fixture.addAccount("boss", accounts.RoleAdmin, "boss")
	fixture.addAccount("second", accounts.RoleAdmin, "boss")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss")
	fixture.addAccount("alice", accounts.RoleUser, "hostco")
	fixture.addDomain(finishedDomain, false)
	fixture.addDomain("coming.example", true)
	return fixture
}

const finishedDomain = "example.com"

// upgradeToDeployTokens brings a database file to the table of milestone 2 and then through the
// step of milestone 9, as panel-web does.
func upgradeToDeployTokens(ctx context.Context, database *sql.DB) error {
	if err := accounts.UpgradeSchema(ctx, database, Schema); err != nil {
		return err
	}
	return accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, DeploySchema)
}

func (fixture *fixture) addDomain(name string, isNotFinished bool) {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES (?, 'alice', 0, ?, 256, 64, 60, 1, 0)`, name, isNotFinished)
}

// addAccount writes the row of an account as the account service would, without the password
// hash that costs seconds.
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

func (fixture *fixture) account(username string) accounts.Account {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(context.Background(), username)
	if err != nil || !found {
		fixture.t.Fatalf("there is no account %s: %v", username, err)
	}
	return account
}

var readForm = NewToken{Name: "Monitoring script", Can: string(CanRead)}

// create makes a token and fails the test when that is refused.
func (fixture *fixture) create(owner string, form NewToken) (Token, string) {
	fixture.t.Helper()
	token, secret, err := fixture.service.Create(context.Background(), fixture.account(owner), form)
	if err != nil {
		fixture.t.Fatalf("%s creates the token %q: %v", owner, form.Name, err)
	}
	return token, secret
}

func (fixture *fixture) tokensOf(owner string) []Token {
	fixture.t.Helper()
	tokens, err := fixture.service.Tokens(context.Background(), fixture.account(owner))
	if err != nil {
		fixture.t.Fatal(err)
	}
	return tokens
}

func (fixture *fixture) wantNoToken(secret, why string) {
	fixture.t.Helper()
	if _, _, err := fixture.service.Authenticate(context.Background(), secret); !errors.Is(err, ErrNoToken) {
		fixture.t.Errorf("%s: %v, want ErrNoToken", why, err)
	}
}

func (fixture *fixture) wantCounts(secret, why string) (Token, accounts.Account) {
	fixture.t.Helper()
	token, owner, err := fixture.service.Authenticate(context.Background(), secret)
	if err != nil {
		fixture.t.Fatalf("%s: %v, want the token to count", why, err)
	}
	return token, owner
}

func wantFieldError(t *testing.T, what string, err error, field string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field {
		t.Errorf("%s: %v, want an error for the field %q", what, err, field)
	}
}

var secretShape = regexp.MustCompile(`^spt_[0-9a-f]{64}$`)

func TestCreateShowsTheTokenOnceAndStoresItsHash(t *testing.T) {
	fixture := newFixture(t)
	token, secret := fixture.create("boss", readForm)
	_, otherSecret := fixture.create("boss", readForm)

	if !secretShape.MatchString(secret) || secret == otherSecret {
		t.Errorf("the tokens are %q and %q, want two different ones of spt_ and 64 hex characters", secret, otherSecret)
	}
	var stored string
	if err := fixture.database.QueryRow("SELECT token_hash FROM api_tokens WHERE id = ?", token.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != hashOf(secret) || strings.Contains(stored, secret[len(secretPrefix):]) {
		t.Errorf("the database keeps %q for the token, want its SHA-256 and nothing of the token", stored)
	}
	if token.Owner != "boss" || token.Name != readForm.Name || token.Can != CanRead || !token.Created.Equal(fixture.clock.Now()) {
		t.Errorf("the token is %+v", token)
	}
}

func TestWhenATokenEnds(t *testing.T) {
	fixture := newFixture(t)
	now := fixture.clock.Now()
	for lasts, wantDays := range map[string]int{"": 90, "30": 30, "90": 90, "365": 365} {
		token, _ := fixture.create("boss", NewToken{Name: "Ends", Can: string(CanEverything), Lasts: lasts})
		if want := now.AddDate(0, 0, wantDays); !token.Ends.Equal(want) {
			t.Errorf("lasts %q: the token ends %v, want %v", lasts, token.Ends, want)
		}
	}
	token, _ := fixture.create("boss", NewToken{Name: "Stays", Can: string(CanRead), Lasts: LastsNever})
	if !token.Ends.IsZero() || token.HasEnded(now.AddDate(100, 0, 0)) {
		t.Errorf("a token that never ends has the end %v", token.Ends)
	}
}

func TestCreateRefusesAFormOutsideTheRules(t *testing.T) {
	fixture := newFixture(t)
	boss := fixture.account("boss")
	tests := []struct {
		why   string
		form  NewToken
		field string
	}{
		{"no name", NewToken{Name: "", Can: "read"}, FieldName},
		{"a name of spaces", NewToken{Name: "   ", Can: "read"}, FieldName},
		{"a name of 65 characters", NewToken{Name: strings.Repeat("ä", 65), Can: "read"}, FieldName},
		{"a name of two lines", NewToken{Name: "Deploy\nfrom CI", Can: "read"}, FieldName},
		{"a name with a control character", NewToken{Name: "Deploy\x00", Can: "read"}, FieldName},
		{"nothing it can do", NewToken{Name: "Deploy", Can: ""}, FieldCan},
		{"something else it can do", NewToken{Name: "Deploy", Can: "Deploy example.com only"}, FieldCan},
		{"an end that is no choice", NewToken{Name: "Deploy", Can: "read", Lasts: "91"}, FieldLasts},
		{"an end with a sign", NewToken{Name: "Deploy", Can: "read", Lasts: "+30"}, FieldLasts},
	}
	for _, test := range tests {
		_, secret, err := fixture.service.Create(context.Background(), boss, test.form)
		wantFieldError(t, test.why, err, test.field)
		if secret != "" {
			t.Errorf("%s: a refused form got a token", test.why)
		}
	}
	// The longest name that is taken, of characters that are several bytes each.
	fixture.create("boss", NewToken{Name: strings.Repeat("ä", 64), Can: "everything"})
	if count := len(fixture.tokensOf("boss")); count != 1 {
		t.Errorf("boss has %d tokens, want the one that was taken", count)
	}
}

func TestEveryRoleHasTokens(t *testing.T) {
	fixture := newFixture(t)
	for _, username := range []string{"hostco", "alice"} {
		_, secret := fixture.create(username, readForm)
		fixture.wantCounts(secret, "the token of "+username)
	}
}

func TestAnAdminHasAtMostTwentyTokens(t *testing.T) {
	fixture := newFixture(t)
	for range MaxPerOwner {
		fixture.create("boss", readForm)
	}
	_, secret, err := fixture.service.Create(context.Background(), fixture.account("boss"), readForm)
	wantFieldError(t, "the 21st token", err, "")
	if secret != "" || len(fixture.tokensOf("boss")) != MaxPerOwner {
		t.Errorf("after the 21st form boss has %d tokens", len(fixture.tokensOf("boss")))
	}
	// The count is the owner's own.
	fixture.create("second", readForm)
}

func TestTokensListsTheOwnersOwnNewestFirst(t *testing.T) {
	fixture := newFixture(t)
	fixture.create("boss", NewToken{Name: "First", Can: "read"})
	fixture.clock.advance(time.Hour)
	fixture.create("boss", NewToken{Name: "Second", Can: "everything", Lasts: "30"})
	fixture.create("second", NewToken{Name: "Of another admin", Can: "read"})
	// An ended token stays listed.
	fixture.clock.advance(31 * 24 * time.Hour)

	tokens := fixture.tokensOf("boss")
	if len(tokens) != 2 || tokens[0].Name != "Second" || tokens[1].Name != "First" {
		t.Fatalf("boss sees the tokens %+v, want Second and First", tokens)
	}
	if !tokens[0].HasEnded(fixture.clock.Now()) || tokens[1].HasEnded(fixture.clock.Now()) {
		t.Errorf("after 31 days the token of 30 days has ended: %v, the one of 90 days: %v",
			tokens[0].HasEnded(fixture.clock.Now()), tokens[1].HasEnded(fixture.clock.Now()))
	}
}

func TestRevokeTakesOnlyTheOwnersOwnToken(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	token, secret := fixture.create("boss", readForm)

	for _, other := range []string{"second", "hostco"} {
		if _, err := fixture.service.Revoke(ctx, fixture.account(other), token.ID); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("%s revokes the token of boss: %v, want ErrNotAllowed", other, err)
		}
	}
	if _, err := fixture.service.Revoke(ctx, fixture.account("boss"), token.ID+1); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("an id of no token: %v, want ErrNotAllowed", err)
	}
	fixture.wantCounts(secret, "after others tried to revoke it")

	revoked, err := fixture.service.Revoke(ctx, fixture.account("boss"), token.ID)
	if err != nil || revoked.Name != readForm.Name {
		t.Fatalf("boss revokes its token: %+v, %v", revoked, err)
	}
	fixture.wantNoToken(secret, "a revoked token")
	if len(fixture.tokensOf("boss")) != 0 {
		t.Error("the revoked token is still listed")
	}
	// The id of a revoked token names no later one.
	later, _ := fixture.create("boss", readForm)
	if later.ID == token.ID {
		t.Error("a new token got the id of the revoked one")
	}
}

func TestAuthenticate(t *testing.T) {
	fixture := newFixture(t)
	created, secret := fixture.create("boss", NewToken{Name: "Deploy from CI", Can: "everything", Lasts: "30"})

	token, owner := fixture.wantCounts(secret, "a new token")
	if token.ID != created.ID || token.Name != "Deploy from CI" || token.Can != CanEverything || owner.Username != "boss" {
		t.Errorf("the token counts as %+v of %s", token, owner.Username)
	}
	for why, wrong := range map[string]string{
		"no token":                       "",
		"the token without its prefix":   strings.TrimPrefix(secret, secretPrefix),
		"the token in upper case":        strings.ToUpper(secret),
		"another token of the shape":     secretPrefix + strings.Repeat("0", 64),
		"the token with a space":         secret + " ",
		"the hash the database keeps":    hashOf(secret),
		"the prefix alone":               secretPrefix,
		"the token with something after": secret + "0",
	} {
		fixture.wantNoToken(wrong, why)
	}

	// A new password moves the moment the owner's sessions count from; a token is a credential
	// of its own.
	fixture.exec("UPDATE accounts SET password_hash = 'another', sessions_count_from = ? WHERE username = 'boss'", fixture.clock.Now().UnixNano())
	fixture.wantCounts(secret, "after the owner's password was set")

	fixture.clock.advance(30*24*time.Hour - time.Second)
	fixture.wantCounts(secret, "a second before its end")
	fixture.clock.advance(time.Second)
	fixture.wantNoToken(secret, "at its end")
}

func TestTokenCountsOnlyWhileItsOwnerCanSignIn(t *testing.T) {
	changes := map[string]string{
		"a suspended owner":           "UPDATE accounts SET suspended = 1 WHERE username = 'boss'",
		"an owner that is unfinished": "UPDATE accounts SET not_finished = 1 WHERE username = 'boss'",
	}
	for why, change := range changes {
		fixture := newFixture(t)
		_, secret := fixture.create("boss", readForm)
		_, secretOfSecond := fixture.create("second", readForm)
		fixture.exec(change)
		fixture.wantNoToken(secret, why)
		fixture.wantCounts(secretOfSecond, "the token of another admin beside "+why)
	}
}

// Rule: the token of a user stops while the reseller that created the user is suspended, as the
// user's sign-in does.
func TestTokenOfAUserStopsWithItsReseller(t *testing.T) {
	fixture := newFixture(t)
	_, secret := fixture.create("alice", readForm)
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")
	fixture.wantNoToken(secret, "the token of a user of a suspended reseller")
}

func TestDeletingTheOwnerTakesItsTokens(t *testing.T) {
	fixture := newFixture(t)
	fixture.create("boss", readForm)
	_, secretOfSecond := fixture.create("second", readForm)
	fixture.exec("DELETE FROM accounts WHERE username = 'second'")
	fixture.wantNoToken(secretOfSecond, "the token of a deleted owner")
	var owners string
	if err := fixture.database.QueryRow("SELECT group_concat(owner) FROM api_tokens").Scan(&owners); err != nil {
		t.Fatal(err)
	}
	if owners != "boss" {
		t.Errorf("after second was deleted the tokens belong to %q, want boss alone", owners)
	}
}

func TestLastUsedIsStoredWhenMoreThanAMinuteNewer(t *testing.T) {
	fixture := newFixture(t)
	_, secret := fixture.create("boss", readForm)
	lastUsed := func() time.Time {
		t.Helper()
		return fixture.tokensOf("boss")[0].LastUsed
	}
	if !lastUsed().IsZero() {
		t.Fatalf("a token nobody used was last used %v", lastUsed())
	}

	fixture.clock.advance(time.Hour)
	firstUse := fixture.clock.Now()
	fixture.wantCounts(secret, "the first use")
	if !lastUsed().Equal(firstUse) {
		t.Fatalf("after the first use: last used %v, want %v", lastUsed(), firstUse)
	}

	fixture.clock.advance(time.Minute)
	fixture.wantCounts(secret, "a use a minute later")
	if !lastUsed().Equal(firstUse) {
		t.Errorf("a use one minute later was stored: last used %v, want still %v", lastUsed(), firstUse)
	}

	fixture.clock.advance(time.Second)
	fixture.wantCounts(secret, "a use a minute and a second later")
	if want := firstUse.Add(time.Minute + time.Second); !lastUsed().Equal(want) {
		t.Errorf("a use more than a minute later: last used %v, want %v", lastUsed(), want)
	}
}

// Rule: a deploy token holds its one domain; the other kinds hold none, whatever the form sent.
func TestADeployTokenHoldsItsDomain(t *testing.T) {
	fixture := newFixture(t)
	created, secret := fixture.create("boss", NewToken{Name: "Deploy from CI", Can: string(CanDeploy), Domain: finishedDomain})
	fixture.create("boss", NewToken{Name: "Everything", Can: string(CanEverything), Domain: finishedDomain})

	token, _ := fixture.wantCounts(secret, "a deploy token")
	if token.Can != CanDeploy || token.Domain != finishedDomain || created.Domain != finishedDomain {
		t.Errorf("the deploy token counts as %+v, was made as %+v", token, created)
	}
	listed := fixture.tokensOf("boss")
	if len(listed) != 2 || listed[0].Domain != "" || listed[1].Domain != finishedDomain {
		t.Errorf("boss has the tokens %+v, want the token that does everything without a domain", listed)
	}
}

// Rule: a deploy token is made only for a domain that exists and is finished.
func TestADeployTokenNeedsAFinishedDomain(t *testing.T) {
	fixture := newFixture(t)
	for why, domain := range map[string]string{
		"no domain":                 "",
		"a domain that is not made": "nowhere.example",
		"a domain not finished":     "coming.example",
		"a domain in upper case":    "EXAMPLE.COM",
	} {
		_, secret, err := fixture.service.Create(context.Background(), fixture.account("boss"), NewToken{Name: "Deploy", Can: string(CanDeploy), Domain: domain})
		wantFieldError(t, why, err, FieldDomain)
		if secret != "" {
			t.Errorf("%s: a refused form got a token", why)
		}
	}
	if count := len(fixture.tokensOf("boss")); count != 0 {
		t.Errorf("boss has %d tokens after refused forms", count)
	}
}

// Rule: a deploy token goes with its domain, so a name that is registered again starts without one.
func TestDeletingTheDomainTakesItsDeployTokens(t *testing.T) {
	fixture := newFixture(t)
	_, secret := fixture.create("boss", NewToken{Name: "Deploy from CI", Can: string(CanDeploy), Domain: finishedDomain})
	_, readSecret := fixture.create("boss", readForm)

	fixture.exec("DELETE FROM domains WHERE name = ?", finishedDomain)
	fixture.addDomain(finishedDomain, false)

	fixture.wantNoToken(secret, "the deploy token of a domain that was deleted and registered again")
	fixture.wantCounts(readSecret, "a token of another kind")
}

// Rule: the step of milestone 9 keeps every token and the last id given, so a revoked id stays unused.
func TestTheUpgradeKeepsTheTokensAndTheirIds(t *testing.T) {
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
	const secret = secretPrefix + "kept"
	fixture.exec("INSERT INTO api_tokens (owner, name, can, token_hash, created) VALUES ('boss', 'Kept', 'read', ?, 1)", hashOf(secret))
	fixture.exec("INSERT INTO api_tokens (owner, name, can, token_hash, created) VALUES ('boss', 'Revoked', 'read', 'gone', 1)")
	fixture.exec("DELETE FROM api_tokens WHERE name = 'Revoked'")

	if err := upgradeToDeployTokens(ctx, database); err != nil {
		t.Fatal(err)
	}

	kept, _ := fixture.wantCounts(secret, "a token from before the step")
	if kept.ID != 1 || kept.Name != "Kept" || kept.Can != CanRead || kept.Domain != "" {
		t.Errorf("the token from before the step is %+v", kept)
	}
	later, _ := fixture.create("boss", readForm)
	if later.ID != 3 {
		t.Errorf("the first token after the step got the id %d, want 3, after the revoked 2", later.ID)
	}
}
