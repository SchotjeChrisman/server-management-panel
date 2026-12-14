package accounts

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hashOfPassword is "password" hashed with one round, so tests that only need some account
// do not spend a quarter of a second each on 600,000 rounds.
const hashOfPassword = "pbkdf2-sha256$1$c2FsdA$Eg+2z/z4syxD5yJSVsT4N6hlSMkszDVICAWYfLcL4Xs"

func newTestStore(t *testing.T) *Store {
	t.Helper()
	database, err := OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store, err := NewStore(context.Background(), database)
	if err != nil {
		t.Fatal(err)
	}
	if err := UpgradeSchema(context.Background(), database, Schema); err != nil {
		t.Fatal(err)
	}
	return store
}

// put writes accounts straight into the store, finished and with a password of "password".
func put(t *testing.T, store *Store, accounts ...Account) {
	t.Helper()
	for _, account := range accounts {
		account.Email = account.Username + "@example.com"
		account.PasswordHash = hashOfPassword
		if err := store.insertAccount(context.Background(), account); err != nil {
			t.Fatal(err)
		}
	}
}

func get(t *testing.T, store *Store, username string) Account {
	t.Helper()
	account, found, err := store.Account(context.Background(), username)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatalf("there is no account %s", username)
	}
	return account
}

func exists(t *testing.T, store *Store, username string) bool {
	t.Helper()
	_, found, err := store.Account(context.Background(), username)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func usernames(accounts []Account) []string {
	var names []string
	for _, account := range accounts {
		names = append(names, account.Username)
	}
	return names
}

func TestOpenDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "panel.db")

	database, err := OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	var foreignKeys, busyTimeout int
	if err := database.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if err := database.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatal(err)
	}
	if foreignKeys != 1 || busyTimeout != 5000 {
		t.Errorf("foreign_keys = %d and busy_timeout = %d, want 1 and 5000", foreignKeys, busyTimeout)
	}
	store, err := NewStore(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	put(t, store, boss)
	database.Close()

	// The file keeps what was written, and creating the tables a second time is harmless.
	database, err = OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	store, err = NewStore(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(t, store, "boss") {
		t.Error("the account is gone after the database was opened again")
	}

	if _, err := OpenDatabase(filepath.Join(t.TempDir(), "no-such-folder", "panel.db")); err == nil {
		t.Error("a database in a folder that does not exist was opened")
	}
}

func TestStoreKeepsAnAccount(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	if _, found, err := store.Account(ctx, "boss"); found || err != nil {
		t.Fatalf("an empty store has account boss: %v, %v", found, err)
	}
	if has, err := store.HasAccounts(ctx); has || err != nil {
		t.Fatalf("an empty store has accounts: %v, %v", has, err)
	}

	written := Account{
		Username:          "hostco",
		Role:              RoleReseller,
		Creator:           "boss",
		Email:             "info@hostco.example",
		PasswordHash:      hashOfPassword,
		Limits:            Limits{BandwidthMB: Limit{Value: 50000}, Domains: Limit{Unlimited: true}, SSL: true, NameServers: NameServersTwoIPs},
		PackageOwner:      "boss",
		PackageName:       "Reseller_500",
		Suspended:         true,
		NotFinished:       true,
		SessionsCountFrom: time.Unix(1_800_000_000, 123),
	}
	put(t, store, boss)
	if err := store.insertAccount(ctx, written); err != nil {
		t.Fatal(err)
	}
	read := get(t, store, "hostco")
	if !read.SessionsCountFrom.Equal(written.SessionsCountFrom) {
		t.Errorf("sessions count from %v, want %v", read.SessionsCountFrom, written.SessionsCountFrom)
	}
	read.SessionsCountFrom = written.SessionsCountFrom
	if read != written {
		t.Errorf("read %+v\nwant %+v", read, written)
	}
	if has, err := store.HasAccounts(ctx); !has || err != nil {
		t.Errorf("a store with accounts has none: %v, %v", has, err)
	}

	if err := store.insertAccount(ctx, written); err == nil {
		t.Error("a second account of the same name was written")
	}
	orphan := Account{Username: "orphan", Role: RoleUser, Creator: "nobody"}
	if err := store.insertAccount(ctx, orphan); err == nil {
		t.Error("an account whose creator does not exist was written, so foreign keys are off")
	}
	if err := store.deleteAccount(ctx, "boss"); err == nil {
		t.Error("an account that others were created by was removed")
	}
}

func TestStoreInsertFirstAccount(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)

	inserted, err := store.insertFirstAccount(ctx, boss)
	if !inserted || err != nil {
		t.Fatalf("the first account was not written: %v, %v", inserted, err)
	}
	inserted, err = store.insertFirstAccount(ctx, Account{Username: "other", Role: RoleAdmin, Creator: "other"})
	if inserted || err != nil {
		t.Fatalf("a second first account: inserted %v, error %v", inserted, err)
	}
	if exists(t, store, "other") {
		t.Error("a second first account was written")
	}
}

func TestStoreLists(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	put(t, store, boss, second, hostco, webco, alice, bob, carol, dave)

	tests := []struct {
		name string
		list func() ([]Account, error)
		want string
	}{
		{"admins", func() ([]Account, error) { return store.accountsWithRole(ctx, RoleAdmin) }, "[boss second]"},
		{"users", func() ([]Account, error) { return store.accountsWithRole(ctx, RoleUser) }, "[alice bob carol dave]"},
		{"created by hostco", func() ([]Account, error) { return store.accountsCreatedBy(ctx, "hostco") }, "[alice bob]"},
		{"created by boss, without itself", func() ([]Account, error) { return store.accountsCreatedBy(ctx, "boss") }, "[dave hostco second]"},
		{"created by alice", func() ([]Account, error) { return store.accountsCreatedBy(ctx, "alice") }, "[]"},
	}
	for _, test := range tests {
		accounts, err := test.list()
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if got := "[" + joinNames(accounts) + "]"; got != test.want {
			t.Errorf("%s: %s, want %s", test.name, got, test.want)
		}
	}
}

func TestStoreCreator(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	put(t, store, boss, second, hostco, webco, alice, bob, carol, dave)

	creators := map[string]string{"alice": "hostco", "carol": "webco", "dave": "boss", "hostco": "boss", "second": "boss", "boss": "boss"}
	for username, want := range creators {
		creator, err := store.Creator(ctx, get(t, store, username))
		if err != nil {
			t.Fatalf("the creator of %s: %v", username, err)
		}
		if creator.Username != want {
			t.Errorf("the creator of %s is %s, want %s", username, creator.Username, want)
		}
	}
	if _, err := store.Creator(ctx, Account{Username: "erin", Creator: "nobody"}); err == nil {
		t.Error("an account whose creator has no row: no error")
	}
}

func joinNames(accounts []Account) string {
	return strings.Join(usernames(accounts), " ")
}

func TestStoreChangesAnAccount(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	unfinished := boss
	unfinished.NotFinished = true
	put(t, store, unfinished)
	early, late := time.Unix(1000, 0), time.Unix(2000, 0)

	if err := store.markFinished(ctx, "boss"); err != nil {
		t.Fatal(err)
	}
	if get(t, store, "boss").NotFinished {
		t.Error("the account is still not finished")
	}

	if err := store.setSuspended(ctx, "boss", true, late); err != nil {
		t.Fatal(err)
	}
	if account := get(t, store, "boss"); !account.Suspended || !account.SessionsCountFrom.Equal(late) {
		t.Errorf("after suspending: suspended %v, sessions count from %v", account.Suspended, account.SessionsCountFrom)
	}

	// A clock that was set back must not bring the moment back with it.
	if err := store.endSessions(ctx, "boss", early); err != nil {
		t.Fatal(err)
	}
	if account := get(t, store, "boss"); !account.SessionsCountFrom.Equal(late) {
		t.Errorf("the moment sessions count from went back to %v", account.SessionsCountFrom)
	}

	if err := store.setPasswordHash(ctx, "boss", "new hash", late.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if account := get(t, store, "boss"); account.PasswordHash != "new hash" || !account.SessionsCountFrom.Equal(late.Add(time.Second)) {
		t.Errorf("after a new password: hash %q, sessions count from %v", account.PasswordHash, account.SessionsCountFrom)
	}

	limits := Limits{Domains: Limit{Value: 7}}
	if err := store.setLimits(ctx, "boss", limits, "boss", "Standard"); err != nil {
		t.Fatal(err)
	}
	if account := get(t, store, "boss"); account.Limits != limits || account.PackageOwner != "boss" || account.PackageName != "Standard" {
		t.Errorf("after new limits: %+v", account)
	}
}

func TestStorePackages(t *testing.T) {
	ctx := context.Background()
	store := newTestStore(t)
	put(t, store, boss, second, hostco)

	gold := Package{Owner: "boss", Kind: KindReseller, Name: "Gold", Limits: Limits{Domains: Limit{Value: 10}, NameServers: NameServersNone}}
	basic := Package{Owner: "boss", Kind: KindReseller, Name: "Basic"}
	userGold := Package{Owner: "boss", Kind: KindUser, Name: "Gold"}
	otherGold := Package{Owner: "second", Kind: KindReseller, Name: "Gold"}
	for _, pkg := range []Package{gold, basic, userGold, otherGold} {
		if err := store.insertPackage(ctx, pkg); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.insertPackage(ctx, gold); err == nil {
		t.Error("a second package of one owner, kind and name was written")
	}

	owned, err := store.packagesOf(ctx, "boss", KindReseller)
	if err != nil {
		t.Fatal(err)
	}
	if len(owned) != 2 || owned[0] != basic || owned[1] != gold {
		t.Errorf("the reseller packages of boss are %+v", owned)
	}
	found, isFound, err := store.findPackage(ctx, "boss", KindReseller, "Gold")
	if err != nil || !isFound || found != gold {
		t.Errorf("findPackage = %+v, %v, %v", found, isFound, err)
	}
	if _, isFound, _ := store.findPackage(ctx, "hostco", KindReseller, "Gold"); isFound {
		t.Error("a package was found for an account that does not own it")
	}

	// hostco names the reseller package Gold of boss; a user naming a package Gold of boss names another one.
	if err := store.setLimits(ctx, "hostco", gold.Limits, "boss", "Gold"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		pkg  Package
		want int
	}{{gold, 1}, {userGold, 0}, {otherGold, 0}, {basic, 0}} {
		naming, err := store.accountsNamingPackage(ctx, test.pkg)
		if err != nil {
			t.Fatal(err)
		}
		if len(naming) != test.want {
			t.Errorf("%d accounts name the %s package %s of %s, want %d", len(naming), test.pkg.Kind, test.pkg.Name, test.pkg.Owner, test.want)
		}
	}
	held, err := store.accountsHeldBy(ctx, "boss")
	if err != nil {
		t.Fatal(err)
	}
	if got := joinNames(held); got != "hostco second" {
		t.Errorf("accounts held by boss: %s", got)
	}

	if err := store.deletePackage(ctx, basic); err != nil {
		t.Fatal(err)
	}
	if _, isFound, _ := store.findPackage(ctx, "boss", KindReseller, "Basic"); isFound {
		t.Error("a deleted package is still there")
	}

	// The packages of an account go with it.
	if err := store.deleteAccount(ctx, "second"); err != nil {
		t.Fatal(err)
	}
	if _, isFound, _ := store.findPackage(ctx, "second", KindReseller, "Gold"); isFound {
		t.Error("the package of a deleted account is still there")
	}
}
