package signin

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
	sessions, err := NewSessions(ctx, database, store, clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	return &panel{t: t, clock: clock, database: database, store: store, service: service, sessions: sessions, systemUsers: systemUsers}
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
	return user
}

// signIn signs the account in with its password and fails the test when that is refused.
func (panel *panel) signIn(username string) (token string) {
	panel.t.Helper()
	token, err := panel.sessions.SignIn(context.Background(), username, passwordOf(username), "203.0.113.7:40000")
	if err != nil {
		panel.t.Fatalf("sign-in of %s: %v", username, err)
	}
	return token
}

func (panel *panel) wantSignedIn(token, username string) {
	panel.t.Helper()
	account, err := panel.sessions.Account(context.Background(), token)
	if err != nil {
		panel.t.Fatalf("the session of %s: %v", username, err)
	}
	if account.Username != username {
		panel.t.Fatalf("the session is of %s, want %s", account.Username, username)
	}
}

func (panel *panel) wantNotSignedIn(token, why string) {
	panel.t.Helper()
	if _, err := panel.sessions.Account(context.Background(), token); err != ErrNotSignedIn {
		panel.t.Fatalf("%s: %v, want ErrNotSignedIn", why, err)
	}
}

func (panel *panel) wantRefused(username, why string) {
	panel.t.Helper()
	_, err := panel.sessions.SignIn(context.Background(), username, passwordOf(username), "203.0.113.7:40000")
	if err != ErrWrongNameOrPassword {
		panel.t.Fatalf("%s: %v, want ErrWrongNameOrPassword", why, err)
	}
}
