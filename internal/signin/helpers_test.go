package signin

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
	"serverpanel/internal/totp"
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

// fakeSystemUsers stands in for the root service.
type fakeSystemUsers struct {
	failCreate   bool
	duringCreate func(username string)
}

var errRootService = errors.New("the root service says no")

func (fake *fakeSystemUsers) CreateUser(ctx context.Context, username string) error {
	if fake.duringCreate != nil {
		fake.duringCreate(username)
	}
	if fake.failCreate {
		return errRootService
	}
	return nil
}

func (fake *fakeSystemUsers) DeleteUser(ctx context.Context, username string) error {
	return nil
}

// panel is everything of the program a sign-in test needs, on a database file of its own.
type panel struct {
	t           *testing.T
	clock       *testClock
	database    *sql.DB
	store       *accounts.Store
	service     *accounts.Service
	sessions    *Sessions
	settings    *settings.Store
	systemUsers *fakeSystemUsers
}

func newPanel(t *testing.T) *panel {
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
	clock := &testClock{now: time.Unix(1_800_000_000, 0)}
	systemUsers := &fakeSystemUsers{}
	anyUsername := func(name string) error { return nil }
	service := accounts.NewService(store, systemUsers, anyUsername, clock.Now)
	if err := accounts.UpgradeSchema(ctx, database, Schema, settings.Schema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	sessions := NewSessions(database, store, settingsStore, clock.Now)
	return &panel{
		t: t, clock: clock, database: database, store: store, service: service,
		sessions: sessions, settings: settingsStore, systemUsers: systemUsers,
	}
}

// testAddress is where the requests of the tests come from, unless a test says otherwise.
const testAddress = "203.0.113.7:40000"

// firefox is the browser of the tests: one that has no device cookie yet.
var firefox = Browser{RemoteAddr: testAddress, UserAgent: "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"}

// signInFrom tries the sign-in form with a password, from an address, and returns the session
// token. An account that asks for a second step fails the test.
func (panel *panel) signInFrom(username, password, remoteAddr string) (token string, err error) {
	panel.t.Helper()
	signedIn, pendingToken, err := panel.sessions.SignIn(context.Background(), username, password, false, Browser{RemoteAddr: remoteAddr})
	if pendingToken != "" {
		panel.t.Fatalf("the sign-in of %s waits for a second step", username)
	}
	return signedIn.SessionToken, err
}

// passwordOf is the password every test account gets.
func passwordOf(username string) string {
	return "the password of " + username
}

func formFor(username, packageName string) accounts.NewAccount {
	return accounts.NewAccount{
		Username:    username,
		Email:       username + "@example.com",
		Password:    passwordOf(username),
		PackageName: packageName,
	}
}

// A session counts only when it began after the account's last change, so the clock moves on
// after every one of them, as it does by itself outside the tests.
func (panel *panel) afterChange(err error) {
	panel.t.Helper()
	if err != nil {
		panel.t.Fatal(err)
	}
	panel.clock.advance(time.Second)
}

func (panel *panel) addFirstAdmin(username string) accounts.Account {
	panel.t.Helper()
	admin, err := panel.service.CreateFirstAdmin(context.Background(), formFor(username, ""))
	panel.afterChange(err)
	storeQuickPassword(panel.t, panel.database, username)
	return admin
}

func (panel *panel) addReseller(admin accounts.Account, username string) accounts.Account {
	panel.t.Helper()
	ctx := context.Background()
	_, err := panel.service.AddPackage(ctx, admin, accounts.KindReseller, accounts.PackageForm{
		Name:   "for-" + username,
		Limits: accounts.LimitsForm{NameServers: string(accounts.NameServersNone)},
	})
	if err != nil {
		panel.t.Fatal(err)
	}
	reseller, err := panel.service.CreateReseller(ctx, admin, formFor(username, "for-"+username))
	panel.afterChange(err)
	storeQuickPassword(panel.t, panel.database, username)
	return reseller
}

func (panel *panel) addUser(reseller accounts.Account, username string) accounts.Account {
	panel.t.Helper()
	ctx := context.Background()
	packages, err := panel.service.Packages(ctx, reseller, accounts.KindUser)
	if err != nil {
		panel.t.Fatal(err)
	}
	if len(packages) == 0 {
		if _, err := panel.service.AddPackage(ctx, reseller, accounts.KindUser, accounts.PackageForm{Name: "Standard"}); err != nil {
			panel.t.Fatal(err)
		}
	}
	user, err := panel.service.CreateUser(ctx, reseller, formFor(username, "Standard"))
	panel.afterChange(err)
	storeQuickPassword(panel.t, panel.database, username)
	return user
}

// signIn signs the account in with its password and fails the test when that is refused.
func (panel *panel) signIn(username string) (token string) {
	panel.t.Helper()
	token, err := panel.signInFrom(username, passwordOf(username), testAddress)
	if err != nil {
		panel.t.Fatalf("sign-in of %s: %v", username, err)
	}
	return token
}

func (panel *panel) wantSignedIn(token, username string) {
	panel.t.Helper()
	session, err := panel.sessions.Session(context.Background(), token, testAddress)
	if err != nil {
		panel.t.Fatalf("the session of %s: %v", username, err)
	}
	if session.Account.Username != username {
		panel.t.Fatalf("the session is of %s, want %s", session.Account.Username, username)
	}
}

func (panel *panel) wantNotSignedIn(token, why string) {
	panel.t.Helper()
	if _, err := panel.sessions.Session(context.Background(), token, testAddress); err != ErrNotSignedIn {
		panel.t.Fatalf("%s: %v, want ErrNotSignedIn", why, err)
	}
}

func (panel *panel) wantRefused(username, why string) {
	panel.t.Helper()
	_, err := panel.signInFrom(username, passwordOf(username), testAddress)
	if err != ErrWrongNameOrPassword {
		panel.t.Fatalf("%s: %v, want ErrWrongNameOrPassword", why, err)
	}
}

// setServerSettings saves the server card of Administrator settings as a fresh install has it,
// but for the settings given.
func (panel *panel) setServerSettings(changed map[settings.Key]string) {
	panel.t.Helper()
	typed := map[settings.Key]string{
		settings.TimeoutSeconds:           "20",
		settings.SessionTimeoutMinutes:    "60",
		settings.MaxUploadBytes:           "10485760",
		settings.ApacheLogBackups:         "3",
		settings.FailedSignInsBeforeBlock: "10",
		settings.PartitionWarningPercent:  "90",
		settings.PartitionCheckEvery:      settings.EveryDay,
	}
	maps.Copy(typed, changed)
	if err := panel.settings.Save(context.Background(), settings.CardServer, typed); err != nil {
		panel.t.Fatal(err)
	}
}

// codeNow returns the code an authenticator app with this key shows at the panel's clock.
func (panel *panel) codeNow(key []byte) string {
	return totp.Code(key, totp.Step(panel.clock.Now()), totp.Digits)
}

// nextCode moves the clock on by one step of 30 seconds and returns the code of that step: a
// step that was used is not taken again.
func (panel *panel) nextCode(key []byte) string {
	panel.clock.advance(30 * time.Second)
	return panel.codeNow(key)
}

// wrongCode returns six digits that are not this code.
func wrongCode(code string) string {
	lastDigit := (code[len(code)-1]-'0'+1)%10 + '0'
	return code[:len(code)-1] + string(lastDigit)
}

// turnOnTwoStep sets two-step sign-in up for the account from the session with this token, and
// returns the key and the recovery codes.
func (panel *panel) turnOnTwoStep(username, sessionToken string) (key []byte, recoveryCodes []string) {
	panel.t.Helper()
	ctx := context.Background()
	if err := panel.sessions.StartTwoStep(ctx, username); err != nil {
		panel.t.Fatal(err)
	}
	key = panel.twoStep(username).KeyBeingSetUp
	recoveryCodes, err := panel.sessions.TurnOnTwoStep(ctx, username, sessionToken, passwordOf(username), panel.nextCode(key))
	if err != nil {
		panel.t.Fatalf("turn on the two-step sign-in of %s: %v", username, err)
	}
	return key, recoveryCodes
}

func (panel *panel) twoStep(username string) TwoStepState {
	panel.t.Helper()
	state, err := panel.sessions.TwoStep(context.Background(), username)
	if err != nil {
		panel.t.Fatal(err)
	}
	return state
}

// passwordStep gives the right password of an account that asks for a second step, and returns
// the token of the pending sign-in.
func (panel *panel) passwordStep(username string, browser Browser) (pendingToken string) {
	panel.t.Helper()
	signedIn, pendingToken, err := panel.sessions.SignIn(context.Background(), username, passwordOf(username), false, browser)
	if err != nil {
		panel.t.Fatalf("the password step of %s: %v", username, err)
	}
	if pendingToken == "" || signedIn != (SignedIn{}) {
		panel.t.Fatalf("the right password of %s began a session without the second step", username)
	}
	return pendingToken
}

// pendingSignInOf writes a pending sign-in as the right password would, without the cost of
// checking one.
func (panel *panel) pendingSignInOf(username string) (pendingToken string) {
	panel.t.Helper()
	pendingToken, err := panel.sessions.beginPending(context.Background(), username, false, panel.clock.Now())
	if err != nil {
		panel.t.Fatal(err)
	}
	return pendingToken
}

// rowCount counts the rows of a table that are about one account.
func (panel *panel) rowCount(table, username string) int {
	panel.t.Helper()
	var count int
	if err := panel.database.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE username = ?", username).Scan(&count); err != nil {
		panel.t.Fatal(err)
	}
	return count
}

// quickRounds is the round count the stored passwords of test accounts are swapped to. Verify
// reads the count from the stored form, so signing in works as before; with the rounds of a
// real hash every sign-in of a test takes seconds under the race detector, and the tests
// together more than the ten minutes a package gets.
const quickRounds = 1000

// storeQuickPassword stores the password a test account already has in a form that is quick
// to verify. A password set through the panel afterwards is hashed as always.
func storeQuickPassword(t *testing.T, database *sql.DB, username string) {
	t.Helper()
	salt := []byte("a salt for tests")
	key, err := pbkdf2.Key(sha256.New, passwordOf(username), salt, quickRounds, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	encoding := base64.RawStdEncoding
	stored := fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", quickRounds, encoding.EncodeToString(salt), encoding.EncodeToString(key))
	if _, err := database.Exec("UPDATE accounts SET password_hash = ? WHERE username = ?", stored, username); err != nil {
		t.Fatal(err)
	}
}
