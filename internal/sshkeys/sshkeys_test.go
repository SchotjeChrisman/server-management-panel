package sshkeys

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/steps"
)

var ctx = context.Background()

// standIn stands in for the root service: it keeps what each login's key file would hold and
// writes down what it was asked, in order.
type standIn struct {
	lock sync.Mutex
	// files holds the keys of each login's file; a login without one has no file.
	files map[string][]rootapi.SSHKey
	asked []string
	// fail answers the operations whose word in asked starts with this text; empty: none.
	fail       string
	failWith   error
	server     rootapi.SSHServer
	readFailed error
}

func (fake *standIn) note(request string) error {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, request)
	if fake.fail != "" && strings.HasPrefix(request, fake.fail) {
		return fake.failWith
	}
	return nil
}

func (fake *standIn) ReadSSH(context.Context) (rootapi.SSHServer, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.server, fake.readFailed
}

func (fake *standIn) WriteSSHServer(_ context.Context, fields rootapi.SSHServerFields) ([]string, error) {
	return nil, fake.note("server " + fields.PasswordLogins)
}

func (fake *standIn) WriteRootKeys(_ context.Context, fields rootapi.RootKeysFields) ([]string, error) {
	if err := fake.note("keys root " + strconv.Itoa(len(fields.Keys))); err != nil {
		return nil, err
	}
	fake.keep(RootLogin, fields.Keys)
	return nil, nil
}

func (fake *standIn) WriteAccountSSH(_ context.Context, fields rootapi.AccountSSHFields) ([]string, error) {
	if err := fake.note("access " + fields.Username + " " + strconv.FormatBool(fields.ShellAccess) + " " + strconv.Itoa(len(fields.Keys))); err != nil {
		return nil, err
	}
	fake.keep(fields.Username, fields.Keys)
	return nil, nil
}

func (fake *standIn) LockSystemUser(_ context.Context, fields rootapi.LockSystemUserFields) ([]string, error) {
	word := "unlock "
	if fields.Locked {
		word = "lock "
	}
	return nil, fake.note(word + fields.Username)
}

func (fake *standIn) keep(login string, keys []rootapi.SSHKey) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if len(keys) == 0 {
		delete(fake.files, login)
		return
	}
	fake.files[login] = keys
}

func (fake *standIn) fileOf(login string) []rootapi.SSHKey {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.files[login]
}

// requests returns what the root service was asked since the last call.
func (fake *standIn) requests() []string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	asked := fake.asked
	fake.asked = nil
	return asked
}

func (fake *standIn) failing(prefix string, err error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.fail, fake.failWith = prefix, err
}

// fixture is the SSH keys on a database file of their own, with these accounts:
//
//	boss     admin
//	hostco   reseller of boss, with the SSH tick and "SSH access for users"
//	alice    user of hostco, with the SSH tick
//	alan     user of hostco, without the SSH tick
type fixture struct {
	t        *testing.T
	database *sql.DB
	store    *accounts.Store
	settings *settings.Store
	root     *standIn
	service  *Service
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
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, settings.Schema, Schema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	root := &standIn{files: map[string][]rootapi.SSHKey{}, server: rootapi.SSHServer{Ports: []int{22}, PasswordAuthentication: "yes"}}
	now := func() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC) }
	fixture := &fixture{t: t, database: database, store: store, settings: settingsStore, root: root, service: New(database, store, root, settingsStore, now)}
	withSSH := accounts.Limits{SSH: true, SSHForUsers: true}
	fixture.addAccount("boss", accounts.RoleAdmin, "boss", accounts.UnlimitedLimits())
	fixture.addAccount("hostco", accounts.RoleReseller, "boss", withSSH)
	fixture.addAccount("alice", accounts.RoleUser, "hostco", accounts.Limits{SSH: true})
	fixture.addAccount("alan", accounts.RoleUser, "hostco", accounts.Limits{})
	return fixture
}

func (fixture *fixture) addAccount(username string, role accounts.Role, creator string, limits accounts.Limits) {
	fixture.t.Helper()
	encoded, err := json.Marshal(limits)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
			package_name, suspended, not_finished, sessions_count_from)
		VALUES (?, ?, ?, ?, '', ?, '', '', 0, 0, 0)`, username, string(role), creator, username+"@example.com", string(encoded))
}

func (fixture *fixture) setLimits(username string, limits accounts.Limits) {
	fixture.t.Helper()
	encoded, err := json.Marshal(limits)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec("UPDATE accounts SET limits = ? WHERE username = ?", string(encoded), username)
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) storedKeys() []string {
	fixture.t.Helper()
	rows, err := fixture.database.Query("SELECT login || ' ' || name FROM ssh_keys ORDER BY number")
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	var stored []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			fixture.t.Fatal(err)
		}
		stored = append(stored, row)
	}
	return stored
}

func (fixture *fixture) addKey(name, login string, seed byte) {
	fixture.t.Helper()
	if err := fixture.service.AddKey(ctx, TypedKey{Name: name, Line: keyLine(seed), Login: login}, nil); err != nil {
		fixture.t.Fatal(err)
	}
}

// keyLine is the public key line of a throwaway Ed25519 key made from one byte, with a comment.
func keyLine(seed byte) string {
	public := ed25519.NewKeyFromSeed(slices.Repeat([]byte{seed}, ed25519.SeedSize)).Public().(ed25519.PublicKey)
	var wire []byte
	for _, field := range [][]byte{[]byte("ssh-ed25519"), public} {
		wire = binary.BigEndian.AppendUint32(wire, uint32(len(field)))
		wire = append(wire, field...)
	}
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(wire) + " someone@laptop"
}

func fingerprintOf(t *testing.T, line string) string {
	t.Helper()
	key, err := carerules.ParseKeyLine(line)
	if err != nil {
		t.Fatal(err)
	}
	return key.Fingerprint()
}

func wantFieldError(t *testing.T, err error, field string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field {
		t.Fatalf("got %v, want a refusal at field %q", err, field)
	}
}

func wantAsked(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("the root service was asked for %q, want %q", got, want)
	}
}

// Rule: an account has shell access when it is finished, not kept out, its own SSH tick is on (an
// admin needs none), and, for a user a reseller created, that reseller's tick for users is on.
func TestHasShellAccess(t *testing.T) {
	admin := accounts.Account{Role: accounts.RoleAdmin}
	reseller := accounts.Account{Role: accounts.RoleReseller, Limits: accounts.Limits{SSH: true, SSHForUsers: true}}
	resellerWithoutUsersTick := accounts.Account{Role: accounts.RoleReseller, Limits: accounts.Limits{SSH: true}}
	suspendedReseller := reseller
	suspendedReseller.Suspended = true
	ticked := accounts.Limits{SSH: true}
	for _, test := range []struct {
		name    string
		account accounts.Account
		creator accounts.Account
		want    bool
	}{
		{"an admin without a tick", accounts.Account{Role: accounts.RoleAdmin}, admin, true},
		{"a suspended admin", accounts.Account{Role: accounts.RoleAdmin, Suspended: true}, admin, false},
		{"an admin that is not finished", accounts.Account{Role: accounts.RoleAdmin, NotFinished: true}, admin, false},
		{"a reseller with the tick", accounts.Account{Role: accounts.RoleReseller, Limits: ticked}, admin, true},
		{"a reseller without the tick", accounts.Account{Role: accounts.RoleReseller}, admin, false},
		{"a suspended reseller with the tick", accounts.Account{Role: accounts.RoleReseller, Limits: ticked, Suspended: true}, admin, false},
		{"a user with both ticks", accounts.Account{Role: accounts.RoleUser, Limits: ticked}, reseller, true},
		{"a user without its tick", accounts.Account{Role: accounts.RoleUser}, reseller, false},
		{"a user whose reseller lacks the tick for users", accounts.Account{Role: accounts.RoleUser, Limits: ticked}, resellerWithoutUsersTick, false},
		{"a user whose reseller is suspended", accounts.Account{Role: accounts.RoleUser, Limits: ticked}, suspendedReseller, false},
		{"a suspended user", accounts.Account{Role: accounts.RoleUser, Limits: ticked, Suspended: true}, reseller, false},
		{"a user that is not finished", accounts.Account{Role: accounts.RoleUser, Limits: ticked, NotFinished: true}, reseller, false},
		{"a user an admin created, with its tick", accounts.Account{Role: accounts.RoleUser, Limits: ticked}, admin, true},
	} {
		if got := HasShellAccess(test.account, test.creator); got != test.want {
			t.Errorf("%s: shell access %v, want %v", test.name, got, test.want)
		}
	}
}

// Rule: a key is checked by the key rule and the name by its rule before anything is sent; a
// login must be root or an account with shell access.
func TestAddKeyRefusals(t *testing.T) {
	fixture := newFixture(t)
	for _, test := range []struct {
		name  string
		typed TypedKey
		field string
	}{
		{"no name", TypedKey{Name: "", Line: keyLine(1), Login: RootLogin}, FieldName},
		{"a name of two lines", TypedKey{Name: "a\nb", Line: keyLine(1), Login: RootLogin}, FieldName},
		{"an option before the type", TypedKey{Name: "laptop", Line: `command="x" ` + keyLine(1), Login: RootLogin}, FieldKey},
		{"a line break in the key", TypedKey{Name: "laptop", Line: strings.Replace(keyLine(1), "AAAA", "AA\nAA", 1), Login: RootLogin}, FieldKey},
		{"a login without shell access", TypedKey{Name: "laptop", Line: keyLine(1), Login: "alan"}, FieldLogin},
		{"a login that is no account", TypedKey{Name: "laptop", Line: keyLine(1), Login: "nosuch"}, FieldLogin},
	} {
		wantFieldError(t, fixture.service.AddKey(ctx, test.typed, nil), test.field)
	}
	wantAsked(t, fixture.root.requests())
	if stored := fixture.storedKeys(); len(stored) != 0 {
		t.Errorf("refused keys were stored: %q", stored)
	}
}

// Rule: adding a key sends the login's whole key list, type and base64 without the comment, and
// stores the row once the root service took it; a key the login has already, and a 21st key,
// are refused.
func TestAddKeyWritesTheWholeList(t *testing.T) {
	fixture := newFixture(t)
	fixture.addKey("laptop", RootLogin, 1)
	fixture.addKey("desktop", RootLogin, 2)
	wantAsked(t, fixture.root.requests(), "keys root 1", "keys root 2")
	file := fixture.root.fileOf(RootLogin)
	if want := strings.TrimSuffix(keyLine(2), " someone@laptop"); len(file) != 2 || file[1].Type+" "+file[1].Key != want {
		t.Errorf("root's file holds %v, want the two keys without comment", file)
	}

	fixture.addKey("deploy", "alice", 1)
	wantAsked(t, fixture.root.requests(), "access alice true 1")

	wantFieldError(t, fixture.service.AddKey(ctx, TypedKey{Name: "again", Line: keyLine(1), Login: RootLogin}, nil), FieldKey)
	for seed := byte(3); seed <= carerules.MaxKeysPerLogin; seed++ {
		fixture.addKey("key "+strconv.Itoa(int(seed)), RootLogin, seed)
	}
	wantFieldError(t, fixture.service.AddKey(ctx, TypedKey{Name: "one too many", Line: keyLine(99), Login: RootLogin}, nil), FieldKey)
	if stored := fixture.storedKeys(); len(stored) != carerules.MaxKeysPerLogin+1 || stored[2] != "alice deploy" {
		t.Errorf("the rows are %q", stored)
	}
}

// Rule: when the root service refuses a key file, the row is not stored (and so is taken back).
func TestAKeyFileThatIsNotTakenStoresNothing(t *testing.T) {
	fixture := newFixture(t)
	fixture.root.failing("keys root", &rootapi.RefusedError{Reason: rootapi.CodeFailed})
	err := fixture.service.AddKey(ctx, TypedKey{Name: "laptop", Line: keyLine(1), Login: RootLogin}, nil)
	var failed *steps.FailedError
	if !errors.As(err, &failed) {
		t.Fatalf("got %v, want a failed step", err)
	}
	if stored := fixture.storedKeys(); len(stored) != 0 {
		t.Errorf("the rows are %q, want none", stored)
	}

	fixture.root.failing("", nil)
	fixture.addKey("laptop", RootLogin, 1)
	fixture.root.failing("keys root", &rootapi.RefusedError{Reason: rootapi.CodeFailed})
	if err := fixture.service.DeleteKey(ctx, []string{"1"}, nil); !errors.As(err, &failed) {
		t.Fatalf("got %v, want a failed step", err)
	}
	if stored := fixture.storedKeys(); !slices.Equal(stored, []string{"root laptop"}) {
		t.Errorf("after a refused delete the rows are %q", stored)
	}
}

// Rule: a delete takes one key by its number, written as a number is written, and sends the rest
// of its login's keys.
func TestDeleteKey(t *testing.T) {
	fixture := newFixture(t)
	fixture.addKey("laptop", RootLogin, 1)
	fixture.addKey("desktop", RootLogin, 2)
	fixture.addKey("deploy", "alice", 1)
	fixture.root.requests()
	for _, ticked := range [][]string{nil, {"9"}, {"01"}, {"+1"}, {"1", "2"}, {"one"}} {
		if err := fixture.service.DeleteKey(ctx, ticked, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("deleting %q: %v, want not allowed", ticked, err)
		}
	}
	wantAsked(t, fixture.root.requests())

	if err := fixture.service.DeleteKey(ctx, []string{"1"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.DeleteKey(ctx, []string{"3"}, nil); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, fixture.root.requests(), "keys root 1", "access alice true 0")
	if stored := fixture.storedKeys(); !slices.Equal(stored, []string{"root desktop"}) {
		t.Errorf("the rows are %q", stored)
	}
}

// Rule: when a package loses the SSH tick, the account and the users it created that lose shell
// access with it get the shell nologin and no key file; their rows stay.
func TestLosingTheTickTakesShellAccess(t *testing.T) {
	fixture := newFixture(t)
	fixture.addKey("deploy", "alice", 1)
	fixture.root.requests()

	fixture.setLimits("hostco", accounts.Limits{SSH: true})
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, fixture.root.requests(),
		"access hostco true 0", "access alan false 0", "access alice false 0", "unlock hostco", "unlock alan", "unlock alice")
	if file := fixture.root.fileOf("alice"); file != nil {
		t.Errorf("alice keeps the key file %v", file)
	}
	if stored := fixture.storedKeys(); !slices.Equal(stored, []string{"alice deploy"}) {
		t.Errorf("the rows are %q", stored)
	}
	wantFieldError(t, fixture.service.AddKey(ctx, TypedKey{Name: "more", Line: keyLine(2), Login: "alice"}, nil), FieldLogin)

	fixture.setLimits("hostco", accounts.Limits{SSH: true, SSHForUsers: true})
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	if file := fixture.root.fileOf("alice"); len(file) != 1 {
		t.Errorf("alice's key file is %v after the tick came back, want its one key", file)
	}
}

// Rule: suspending an account writes the shells of it and of its users, then locks the system
// user of each; unsuspending unlocks them. The locks run also when a shell could not be written.
func TestSuspendAndUnsuspendInOrder(t *testing.T) {
	fixture := newFixture(t)
	fixture.addKey("deploy", "alice", 1)
	fixture.root.requests()

	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, fixture.root.requests(),
		"access hostco false 0", "access alan false 0", "access alice false 0", "lock hostco", "lock alan", "lock alice")

	fixture.exec("UPDATE accounts SET suspended = 0 WHERE username = 'hostco'")
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, fixture.root.requests(),
		"access hostco true 0", "access alan false 0", "access alice true 1", "unlock hostco", "unlock alan", "unlock alice")

	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alice'")
	fixture.root.failing("access", &rootapi.RefusedError{Reason: rootapi.CodeFailed})
	if err := fixture.service.FollowAccount(ctx, "alice"); err == nil {
		t.Fatal("a shell that was not written went unnoticed")
	}
	wantAsked(t, fixture.root.requests(), "access alice false 0", "lock alice")
}

// Rule: before an account's suspended mark is stored, the system users of it and of the users
// it created are locked, while the mark is not there yet; a lock that fails fails it.
func TestLockBeforeKeptOut(t *testing.T) {
	fixture := newFixture(t)
	if err := fixture.service.LockBeforeKeptOut(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, fixture.root.requests(), "lock hostco", "lock alan", "lock alice")

	fixture.root.failing("lock", &rootapi.RefusedError{Reason: rootapi.CodeFailed})
	if err := fixture.service.LockBeforeKeptOut(ctx, "alice"); err == nil {
		t.Error("a lock that failed went unnoticed")
	}
}

// Rule: at the start the panel writes the SSH server's file with the setting, root's key file,
// and the shell and the lock of every finished account; without an SSH server the first two pass.
func TestBringInStep(t *testing.T) {
	fixture := newFixture(t)
	fixture.addKey("laptop", RootLogin, 1)
	if err := fixture.settings.SetSSHPasswordLogins(ctx, rootapi.PasswordLoginsOff); err != nil {
		t.Fatal(err)
	}
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alan'")
	fixture.addAccount("newbie", accounts.RoleUser, "hostco", accounts.Limits{SSH: true})
	fixture.exec("UPDATE accounts SET not_finished = 1 WHERE username = 'newbie'")
	fixture.root.requests()

	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, fixture.root.requests(), "server off", "keys root 1",
		"access alan false 0", "lock alan", "access alice true 0", "unlock alice", "access boss true 0", "unlock boss", "access hostco true 0", "unlock hostco")

	fixture.root.failing("server", &rootapi.RefusedError{Reason: rootapi.CodeUnreachable})
	if err := fixture.service.BringInStep(ctx, nil); err != nil {
		t.Fatalf("without an SSH server: %v", err)
	}
	if asked := fixture.root.requests(); len(asked) != 10 {
		t.Errorf("without an SSH server the start asked for %q, want every account still", asked)
	}
}

// Rule: the switch is stored once the SSH server took it, and not when it refused.
func TestSetPasswordLogins(t *testing.T) {
	fixture := newFixture(t)
	fixture.root.failing("server", &rootapi.RefusedError{Reason: rootapi.CodeFailed})
	if err := fixture.service.SetPasswordLogins(ctx, true, nil); err == nil {
		t.Fatal("a refused file went unnoticed")
	}
	if word := fixture.settings.Current().Text(settings.SSHPasswordLogins); word != "" {
		t.Fatalf("after a refusal the setting is %q", word)
	}
	fixture.root.failing("", nil)
	if err := fixture.service.SetPasswordLogins(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.SetPasswordLogins(ctx, false, nil); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, fixture.root.requests(), "server off", "server off", "server on")
	if word := fixture.settings.Current().Text(settings.SSHPasswordLogins); word != rootapi.PasswordLoginsOn {
		t.Errorf("the setting is %q, want on", word)
	}
}

// Rule: the overview lists the panel's keys, then root's own, each with the newest login of its
// login and fingerprint; without an SSH server it says so and lists nothing.
func TestOverview(t *testing.T) {
	fixture := newFixture(t)
	fixture.addKey("laptop", RootLogin, 1)
	fixture.addKey("deploy", "alice", 1)
	laptop := fingerprintOf(t, keyLine(1))
	ownKey, _ := carerules.ParseKeyLine(keyLine(5))
	fixture.root.server = rootapi.SSHServer{
		PasswordAuthentication: "no",
		RootKeys: []rootapi.RootKey{{
			SSHKey: rootapi.SSHKey{Type: ownKey.Type, Key: ownKey.Base64()}, Fingerprint: ownKey.Fingerprint(), Comment: "old laptop", File: "/root/.ssh/authorized_keys",
		}},
		KeyUses: []rootapi.KeyUse{{Login: RootLogin, Fingerprint: laptop, MomentUnix: 100}, {Login: RootLogin, Fingerprint: laptop, MomentUnix: 300}},
	}
	overview, err := fixture.service.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !overview.IsInstalled || !overview.ArePasswordLoginsOff || len(overview.Keys) != 3 {
		t.Fatalf("the overview is %+v", overview)
	}
	if first := overview.Keys[0]; first.Name != "laptop" || first.Fingerprint != laptop || first.LastUsed.Unix() != 300 || first.IsRootsOwn() {
		t.Errorf("the first row is %+v, want root's laptop last used at 300", first)
	}
	if second := overview.Keys[1]; second.Login != "alice" || !second.LastUsed.IsZero() {
		t.Errorf("alice's key, which shares the fingerprint, is %+v, want never used", second)
	}
	if own := overview.Keys[2]; !own.IsRootsOwn() || own.Name != "old laptop" || own.Number != 0 {
		t.Errorf("the key of root's own file is %+v", own)
	}

	fixture.root.readFailed = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	if overview, err := fixture.service.Overview(ctx); err != nil || overview.IsInstalled {
		t.Errorf("without an SSH server: %+v, %v", overview, err)
	}
}

// Rule: Add key offers root and every account with shell access.
func TestLogins(t *testing.T) {
	fixture := newFixture(t)
	logins, err := fixture.service.Logins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{RootLogin, "alice", "boss", "hostco"}; !slices.Equal(logins, want) {
		t.Errorf("the logins are %q, want %q", logins, want)
	}
}

// Rule: an account's delete removes its rows and no other.
func TestRemoveKeysOf(t *testing.T) {
	fixture := newFixture(t)
	fixture.addKey("laptop", RootLogin, 1)
	fixture.addKey("deploy", "alice", 1)
	if err := fixture.service.RemoveKeysOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if stored := fixture.storedKeys(); !slices.Equal(stored, []string{"root laptop"}) {
		t.Errorf("the rows are %q", stored)
	}
}
