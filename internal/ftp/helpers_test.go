package ftp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// The operations of the stand-in root service, as a test names the one that fails.
const (
	setAccount     = "set"
	removeAccounts = "remove"
	removeFolder   = "remove-folder"
	makeFolders    = "make-folders"
	readFile       = "read"
	writeFile      = "write"
	deleteEntries  = "delete"
	writeServer    = "write-server"
	removeAll      = "remove-all"
	lockFTP        = "lock"
	endProcesses   = "end"
)

// fakeRootService stands in for the root service: it writes down what it was asked and fails
// where a test says so. Reading a file is not written down, since it changes nothing.
type fakeRootService struct {
	lock     sync.Mutex
	asked    []string
	failures map[string]error
	// files are the files of the homes by "<username>/<path>"; a path that is not in it is not
	// there.
	files map[string]string
	// readRefusals are the codes reading a path is refused with, by "<username>/<path>".
	readRefusals map[string]string
	// notDeleted is the code delete_entries leaves each name with; empty: deleted.
	notDeleted string
}

func (fake *fakeRootService) answer(operation string, details ...string) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, strings.Join(append([]string{operation}, details...), " "))
	return nil, fake.failures[operation]
}

func (fake *fakeRootService) SetFTPAccount(ctx context.Context, fields rootapi.FTPAccountFields) ([]string, error) {
	return fake.answer(setAccount, fields.Username, fields.Access, fields.Local+"@"+fields.Domain, "password="+fields.Password, fmt.Sprintf("locked=%t", fields.Locked))
}

func (fake *fakeRootService) RemoveFTPAccounts(ctx context.Context, fields rootapi.FTPAccountsFields) ([]string, error) {
	return fake.answer(removeAccounts, fields.Username, fields.Domain, strings.Join(fields.Locals, "+"))
}

func (fake *fakeRootService) RemoveEmptyFolder(ctx context.Context, fields rootapi.PathFields) error {
	_, err := fake.answer(removeFolder, fields.Username, fields.Path)
	return err
}

func (fake *fakeRootService) MakeAnonymousFolders(ctx context.Context, fields rootapi.AnonymousFoldersFields) error {
	_, err := fake.answer(makeFolders, fields.Username, fields.Domain, fmt.Sprintf("upload=%t", fields.Upload))
	return err
}

func (fake *fakeRootService) ReadFile(ctx context.Context, fields rootapi.ReadFileFields) (rootapi.FileHeader, io.ReadCloser, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	key := fields.Username + "/" + fields.Path
	if err := fake.failures[readFile]; err != nil {
		return rootapi.FileHeader{}, nil, err
	}
	if code, isRefused := fake.readRefusals[key]; isRefused {
		return rootapi.FileHeader{}, nil, &rootapi.RefusedError{Reason: code}
	}
	content, isThere := fake.files[key]
	switch {
	case !isThere:
		return rootapi.FileHeader{}, nil, &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	case int64(len(content)) > fields.MaxBytes:
		return rootapi.FileHeader{}, nil, &rootapi.RefusedError{Reason: rootapi.CodeTooLarge}
	}
	return rootapi.FileHeader{Size: int64(len(content))}, io.NopCloser(strings.NewReader(content)), nil
}

func (fake *fakeRootService) WriteFile(ctx context.Context, fields rootapi.WriteFileFields, content io.Reader) error {
	text, err := io.ReadAll(content)
	if err != nil {
		return err
	}
	if int64(len(text)) > fields.MaxBytes {
		return &rootapi.RefusedError{Reason: rootapi.CodeTooLarge}
	}
	if _, err := fake.answer(writeFile, fields.Username, fields.Folder+"/"+fields.Name, fmt.Sprintf("%q", text)); err != nil {
		return err
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.files[fields.Username+"/"+fields.Folder+"/"+fields.Name] = string(text)
	return nil
}

func (fake *fakeRootService) DeleteEntries(ctx context.Context, fields rootapi.EntriesFields) (rootapi.Outcome, error) {
	if _, err := fake.answer(deleteEntries, fields.Username, fields.Folder, strings.Join(fields.Names, "+")); err != nil {
		return rootapi.Outcome{}, err
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	var outcome rootapi.Outcome
	for _, name := range fields.Names {
		if fake.notDeleted != "" {
			outcome.NotDone = append(outcome.NotDone, rootapi.NotDone{Name: name, Code: fake.notDeleted})
			continue
		}
		delete(fake.files, fields.Username+"/"+fields.Folder+"/"+name)
		outcome.Done++
	}
	return outcome, nil
}

func (fake *fakeRootService) WriteFTPServer(ctx context.Context, fields rootapi.FTPServerFields) ([]string, error) {
	details := []string{fmt.Sprintf("stall=%d upload-bytes=%d", fields.StallSeconds, fields.AnonymousUploadBytes)}
	for _, anonymous := range fields.Anonymous {
		details = append(details, fmt.Sprintf("%s/%s@%s upload=%t", anonymous.Username, anonymous.Domain, anonymous.Address, anonymous.Upload))
	}
	return fake.answer(writeServer, details...)
}

func (fake *fakeRootService) RemoveAllFTP(ctx context.Context, fields rootapi.DomainFields) ([]string, error) {
	if fields.Domain == "" {
		return fake.answer(removeAll, fields.Username)
	}
	return fake.answer(removeAll, fields.Username, fields.Domain)
}

func (fake *fakeRootService) LockFTP(ctx context.Context, fields rootapi.LockFTPFields) ([]string, error) {
	return fake.answer(lockFTP, fields.Username, fmt.Sprintf("locked=%t", fields.Locked))
}

func (fake *fakeRootService) EndAccountProcesses(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	return fake.answer(endProcesses, fields.Username)
}

// The two ways the root service fails: it answers that it will not, or no answer comes.
var (
	refusal     = &rootapi.RefusedError{Reason: "the root service says no"}
	notAnswered = errors.New("the socket closed")
)

const (
	aliceDomain   = "alice.example.org"
	unfinished    = "alice.example.net"
	alanDomain    = "alan.example.org"
	goodPassword  = "correct-horse-battery"
	otherPassword = "another-password-1"
)

// fixture is the FTP accounts on a database file of their own, with these accounts, each without
// limits until a test sets some:
//
//	boss     admin
//	hostco   reseller, made by boss
//	alice    user of hostco, with aliceDomain finished and unfinished not
//	alan     user of hostco, with alanDomain
type fixture struct {
	t           *testing.T
	database    *sql.DB
	store       *accounts.Store
	rootService *fakeRootService
	domains     *sites.Service
	settings    *settings.Store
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
	if err := accounts.UpgradeSchema(ctx, database, settings.Schema); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, ips.Schema, sites.Schema, sites.CertificateSchema, Schema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	rootService := &fakeRootService{failures: map[string]error{}, files: map[string]string{}, readRefusals: map[string]string{}}
	fixture := &fixture{t: t, database: database, store: store, rootService: rootService, settings: settingsStore}
	// The sites and the addresses are only read here, and the sites lend their lock: no job of
	// theirs runs.
	fixture.domains = sites.New(database, store, nil, nil, nil, nil, nil)
	addresses := ips.New(database, store, nil, nil, nil, nil)
	fixture.service = New(database, store, fixture.domains, addresses, settingsStore, rootService)

	fixture.addAccount("boss", accounts.RoleAdmin, "boss")
	fixture.addAccount("hostco", accounts.RoleReseller, "boss")
	fixture.addAccount("alice", accounts.RoleUser, "hostco")
	fixture.addAccount("alan", accounts.RoleUser, "hostco")
	fixture.addDomain("alice", aliceDomain, false)
	fixture.addDomain("alice", unfinished, true)
	fixture.addDomain("alan", alanDomain, false)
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

// setFTPLimit gives an account a limit of FTP accounts.
func (fixture *fixture) setFTPLimit(username string, limit int64) {
	fixture.t.Helper()
	limits := accounts.UnlimitedLimits()
	limits.FTPAccounts = accounts.Limit{Value: limit}
	encoded, err := json.Marshal(limits)
	if err != nil {
		fixture.t.Fatal(err)
	}
	fixture.exec("UPDATE accounts SET limits = ? WHERE username = ?", string(encoded), username)
}

func (fixture *fixture) suspend(username string) {
	fixture.t.Helper()
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = ?", username)
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) addDomain(username, name string, isNotFinished bool) {
	fixture.t.Helper()
	fixture.exec(`INSERT INTO domains (name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors)
		VALUES (?, ?, 0, ?, 256, 64, 60, 1, 0)`, name, username, isNotFinished)
}

// addRow writes the row of an FTP account as Create does.
func (fixture *fixture) addRow(domain, local, access string) {
	fixture.t.Helper()
	fixture.exec("INSERT INTO ftp_accounts (domain, local, access) VALUES (?, ?, ?)", domain, local, access)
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

func (fixture *fixture) domain(name string) sites.Domain {
	fixture.t.Helper()
	all, err := fixture.domains.All(ctx)
	if err != nil {
		fixture.t.Fatal(err)
	}
	for _, domain := range all {
		if domain.Name == name {
			return domain
		}
	}
	fixture.t.Fatalf("there is no domain %s", name)
	return sites.Domain{}
}

// rows is the FTP accounts of a domain as a text to compare: "ftp:up, domain:web".
func (fixture *fixture) rows(domain string) string {
	fixture.t.Helper()
	stored, err := fixture.service.rowsOf(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	var texts []string
	for _, account := range stored {
		texts = append(texts, string(account.access)+":"+account.local)
	}
	return strings.Join(texts, ", ")
}

func (fixture *fixture) wantRows(domain, want string) {
	fixture.t.Helper()
	if got := fixture.rows(domain); got != want {
		fixture.t.Errorf("the FTP accounts of %s are %q, want %q", domain, got, want)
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

// wantRefusedAt wants a refusal to show under this field that says this.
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

// watcher writes down what a job tells it, as Activity would show it.
type watcher struct {
	told []string
}

func (watcher *watcher) Begin(ctx context.Context, subject string, steps []string) {
	watcher.told = append(watcher.told, subject+": "+strings.Join(steps, "; "))
}

func (watcher *watcher) StepStarts(ctx context.Context, position int) bool { return true }

func (watcher *watcher) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
}

func (watcher *watcher) End(ctx context.Context, hasFailed bool) {}
