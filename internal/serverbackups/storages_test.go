package serverbackups

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// Host key lines and the public half of a key ssh-keygen made.
const (
	ed25519Key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1"
	ecdsaKey   = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBBceU6m78qUlQMuWk76ikK2LG3lywCwOjFjg5YbpXhVrydzKSOwuPcYmaTn9qfMK9aP1++ZjEJBBcik9VQQ2Zlw="
	publicKey  = "AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1"
)

// checkMoment is the clock of every test here.
var checkMoment = time.Date(2026, time.December, 12, 10, 40, 0, 0, time.UTC)

// standIn stands in for the root service: it notes what it was asked and answers a check with
// checkErr and checkOutput.
type standIn struct {
	lock        sync.Mutex
	asked       []string
	checked     []rootapi.StorageFields
	failKey     error
	checkErr    error
	checkOutput []string
	// sendErrs are what send_backup answers, one after the other; nil once they are used up.
	sendErrs  []error
	removeErr error
}

func (fake *standIn) note(request string) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, request)
}

func (fake *standIn) requests() []string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return slices.Clone(fake.asked)
}

func (fake *standIn) MakeStorageKey(ctx context.Context, fields rootapi.StorageKeyFields) (rootapi.DeployKey, []string, error) {
	fake.note(fmt.Sprintf("make key %d replace=%t", fields.Storage, fields.Replace))
	if fake.failKey != nil {
		return rootapi.DeployKey{}, nil, fake.failKey
	}
	return rootapi.DeployKey{PublicKey: publicKey}, nil, nil
}

func (fake *standIn) RemoveStorageKey(ctx context.Context, fields rootapi.StorageNumberFields) ([]string, error) {
	fake.note(fmt.Sprintf("remove key %d", fields.Storage))
	return nil, fake.failKey
}

func (fake *standIn) CheckStorage(ctx context.Context, fields rootapi.StorageFields) ([]string, error) {
	fake.note(fmt.Sprintf("check %d", fields.Storage))
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.checked = append(fake.checked, fields)
	return fake.checkOutput, fake.checkErr
}

func (fake *standIn) SendBackup(ctx context.Context, fields rootapi.SendBackupFields) ([]string, error) {
	fake.note(fmt.Sprintf("send %s of %s to %d", fields.Run, fields.Username, fields.Storage))
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if len(fake.sendErrs) == 0 {
		return []string{"sent"}, nil
	}
	err := fake.sendErrs[0]
	fake.sendErrs = fake.sendErrs[1:]
	return []string{"sftp said no"}, err
}

func (fake *standIn) RemoveStored(ctx context.Context, fields rootapi.RemoveStoredFields) ([]string, error) {
	names := make([]string, len(fields.Files))
	for position, file := range fields.Files {
		names[position] = file.Run + "-" + file.Username
	}
	fake.note(fmt.Sprintf("remove stored %s at %d", strings.Join(names, "+"), fields.Storage))
	return nil, fake.removeErr
}

func (fake *standIn) RemoveRun(ctx context.Context, fields rootapi.RunFields) ([]string, error) {
	fake.note("remove run " + fields.Run)
	return nil, fake.removeErr
}

// fixture is the service with what it works on: the database, the settings, the stand-ins of
// the root service and of the accounts' backups, and a clock the test moves.
type fixture struct {
	t           *testing.T
	database    *sql.DB
	settings    *settings.Store
	rootService *standIn
	backups     *accountBackups
	service     *Service

	lock  sync.Mutex
	clock time.Time
}

func (fixture *fixture) now() time.Time {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	return fixture.clock
}

func (fixture *fixture) setClock(moment time.Time) {
	fixture.lock.Lock()
	defer fixture.lock.Unlock()
	fixture.clock = moment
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
	if err := accounts.UpgradeSchema(ctx, database, accounts.Schema, settings.Schema); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, Schema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{t: t, database: database, settings: settingsStore, rootService: &standIn{}, backups: &accountBackups{answers: map[string][]error{}}, clock: checkMoment}
	fixture.service = New(database, store, settingsStore, fixture.rootService, fixture.backups, fixture.now)
	fixture.service.busyPause, fixture.service.sendBusyPause = time.Millisecond, time.Millisecond
	t.Cleanup(fixture.service.Wait)
	return fixture
}

func newService(t *testing.T) (*Service, *standIn) {
	t.Helper()
	fixture := newFixture(t)
	return fixture.service, fixture.rootService
}

func storageBox() TypedStorage {
	return TypedStorage{Name: "Storage Box", Host: "u123456.storage.example", Port: "23", User: "u123456", Folder: "/srv/backups", Keys: ed25519Key + "\r\n" + ecdsaKey + "\r\n"}
}

func (service *Service) storages(t *testing.T) []Storage {
	t.Helper()
	storages, err := service.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return storages
}

func addStorageBox(t *testing.T, service *Service) int64 {
	t.Helper()
	number, err := service.Add(ctx, storageBox())
	if err != nil {
		t.Fatal(err)
	}
	return number
}

// Rule: "This server" is always there as row 1, without fields.
func TestThisServerIsRowOne(t *testing.T) {
	service, _ := newService(t)

	storages := service.storages(t)
	if len(storages) != 1 || storages[0].Number != 1 || storages[0].Name != "This server" || storages[0].Kind != KindThisServer {
		t.Errorf("the storages are %+v, want This server alone", storages)
	}
	for _, text := range []string{"1", "2", "02", "+2", ""} {
		if _, err := service.SFTPNumbered(ctx, text); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("SFTPNumbered(%q) answered %v, want not allowed", text, err)
		}
	}
}

// Rule: Add storage has the root service make a new key for the next number and stores the
// storage with the public half, not checked yet; an empty port is 22 and an empty folder
// "backups".
func TestAddStorage(t *testing.T) {
	service, rootService := newService(t)

	if number := addStorageBox(t, service); number != 2 {
		t.Errorf("the storage got the number %d, want 2", number)
	}
	typed := storageBox()
	typed.Name, typed.Port, typed.Folder = "Second", "", ""
	if number, err := service.Add(ctx, typed); number != 3 || err != nil {
		t.Fatalf("the second storage got %d, %v", number, err)
	}

	if asked := rootService.requests(); !slices.Equal(asked, []string{"make key 2 replace=true", "make key 3 replace=true"}) {
		t.Errorf("the root service was asked %q", asked)
	}
	box, err := service.SFTPNumbered(ctx, "2")
	if err != nil {
		t.Fatal(err)
	}
	if box.Name != "Storage Box" || box.Host != "u123456.storage.example" || box.Port != 23 || box.User != "u123456" ||
		box.Folder != "/srv/backups" || box.KeyLines() != ed25519Key+"\n"+ecdsaKey || box.PublicKey != publicKey ||
		box.Reach != NotCheckedYet || !box.Checked.IsZero() {
		t.Errorf("the storage is stored as %+v", box)
	}
	second, err := service.SFTPNumbered(ctx, "3")
	if err != nil || second.Port != 22 || second.Folder != "backups" {
		t.Errorf("the second storage is %+v, %v; want port 22 and the folder backups", second, err)
	}
}

// Rule: every field of Add storage is checked by its rule, the name is unique and at most 20
// storages are kept; a refused add stores nothing and asks the root service nothing.
func TestAddStorageRefusals(t *testing.T) {
	with := func(change func(typed *TypedStorage)) TypedStorage {
		typed := storageBox()
		change(&typed)
		return typed
	}
	tests := map[string]struct {
		typed TypedStorage
		field string
	}{
		"no name":             {with(func(typed *TypedStorage) { typed.Name = "" }), FieldName},
		"a name of 51":        {with(func(typed *TypedStorage) { typed.Name = strings.Repeat("a", 51) }), FieldName},
		"a name with a tab":   {with(func(typed *TypedStorage) { typed.Name = "a\tb" }), FieldName},
		"This server":         {with(func(typed *TypedStorage) { typed.Name = "This server" }), FieldName},
		"an address as host":  {with(func(typed *TypedStorage) { typed.Host = "192.0.2.10" }), FieldHost},
		"port 65536":          {with(func(typed *TypedStorage) { typed.Port = "65536" }), FieldPort},
		"a user with a space": {with(func(typed *TypedStorage) { typed.User = "u1 2" }), FieldUser},
		"a user with -":       {with(func(typed *TypedStorage) { typed.User = "-u" }), FieldUser},
		"a folder with ..":    {with(func(typed *TypedStorage) { typed.Folder = "a/../b" }), FieldFolder},
		"a folder of 9":       {with(func(typed *TypedStorage) { typed.Folder = "a/b/c/d/e/f/g/h/i" }), FieldFolder},
		"no host key":         {with(func(typed *TypedStorage) { typed.Keys = "" }), FieldKeys},
		"a host before a key": {with(func(typed *TypedStorage) { typed.Keys = "storage.example " + ed25519Key }), FieldKeys},
	}
	for about, test := range tests {
		t.Run(about, func(t *testing.T) {
			service, rootService := newService(t)

			_, err := service.Add(ctx, test.typed)

			var fieldError *accounts.FieldError
			if !errors.As(err, &fieldError) || fieldError.Field != test.field {
				t.Errorf("answered %v, want a refusal at %s", err, test.field)
			}
			if len(service.storages(t)) != 1 || len(rootService.requests()) != 0 {
				t.Errorf("stored %+v and asked %q", service.storages(t), rootService.requests())
			}
		})
	}

	service, _ := newService(t)
	addStorageBox(t, service)
	if _, err := service.Add(ctx, storageBox()); !isRefusalAt(err, FieldName) {
		t.Errorf("a second storage of one name was answered %v", err)
	}
	for number := range 18 {
		typed := storageBox()
		typed.Name = fmt.Sprintf("Box %d", number)
		if _, err := service.Add(ctx, typed); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.Add(ctx, with(func(typed *TypedStorage) { typed.Name = "The 21st" })); !isRefusalAt(err, "") {
		t.Errorf("a 21st storage was answered %v", err)
	}
}

func isRefusalAt(err error, field string) bool {
	var fieldError *accounts.FieldError
	return errors.As(err, &fieldError) && fieldError.Field == field
}

// Rule: when the root service makes no key, nothing is added.
func TestAddStorageWithoutAKey(t *testing.T) {
	service, rootService := newService(t)
	rootService.failKey = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}

	_, err := service.Add(ctx, storageBox())

	var failed *sites.FailedError
	if !errors.As(err, &failed) || failed.Reason != "The root service did not make the storage's key; nothing was added." {
		t.Errorf("answered %v", err)
	}
	if len(service.storages(t)) != 1 {
		t.Errorf("stored %+v", service.storages(t))
	}
}

// Rule: an edit takes the fields of Add storage again and keeps the storage's number and its key,
// asks the root service nothing, and the status goes back to "Not checked yet".
func TestEditKeepsTheNumberAndTheKey(t *testing.T) {
	service, rootService := newService(t)
	number := addStorageBox(t, service)
	if _, err := service.Check(ctx, number); err != nil {
		t.Fatal(err)
	}
	asked := len(rootService.requests())

	moved := TypedStorage{Name: "Moved box", Host: "u123456.elsewhere.example", Port: "", User: "u654321", Folder: "panel", Keys: ecdsaKey}
	if err := service.Edit(ctx, number, moved); err != nil {
		t.Fatal(err)
	}

	box, err := service.SFTPNumbered(ctx, "2")
	if err != nil {
		t.Fatal(err)
	}
	if box.Number != 2 || box.PublicKey != publicKey || box.Name != "Moved box" || box.Host != "u123456.elsewhere.example" ||
		box.Port != 22 || box.User != "u654321" || box.Folder != "panel" || box.KeyLines() != ecdsaKey || box.Reach != NotCheckedYet {
		t.Errorf("after the edit the storage is %+v", box)
	}
	if len(rootService.requests()) != asked {
		t.Errorf("the edit asked the root service %q", rootService.requests()[asked:])
	}
	if err := service.Edit(ctx, 1, moved); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("an edit of This server was answered %v", err)
	}
	if err := service.Edit(ctx, 3, moved); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("an edit of a storage that is not there was answered %v", err)
	}
	moved.Name = "This server"
	if err := service.Edit(ctx, number, moved); !isRefusalAt(err, FieldName) {
		t.Errorf("an edit to the name of This server was answered %v", err)
	}
}

// Rule: a delete has the root service remove the storage's key, then removes the row; when the
// key stays, so does the row. "This server" is never deleted.
func TestDeleteStorage(t *testing.T) {
	service, rootService := newService(t)
	number := addStorageBox(t, service)

	rootService.failKey = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	if err := service.Delete(ctx, number); err == nil {
		t.Error("a delete whose key stayed was answered nil")
	}
	if len(service.storages(t)) != 2 {
		t.Error("the row went without its key")
	}

	rootService.failKey = nil
	if err := service.Delete(ctx, number); err != nil {
		t.Fatal(err)
	}
	if len(service.storages(t)) != 1 || rootService.requests()[len(rootService.requests())-1] != "remove key 2" {
		t.Errorf("stored %+v, asked %q", service.storages(t), rootService.requests())
	}
	if err := service.Delete(ctx, 1); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a delete of This server was answered %v", err)
	}
}

// Rule: a check sends the storage's fields; it stores "Reachable" or, when the transfer failed,
// "Not reachable" with sftp's lines, with the moment either way. Busy and other refusals store
// nothing.
func TestCheckStorage(t *testing.T) {
	service, rootService := newService(t)
	number := addStorageBox(t, service)

	result, err := service.Check(ctx, number)
	if err != nil || !result.IsReachable {
		t.Fatalf("answered %+v, %v", result, err)
	}
	want := rootapi.StorageFields{Storage: 2, Host: "u123456.storage.example", Port: 23, User: "u123456", Folder: "/srv/backups", Keys: []string{ed25519Key, ecdsaKey}}
	if sent := rootService.checked[0]; sent.Storage != want.Storage || sent.Host != want.Host || sent.Port != want.Port ||
		sent.User != want.User || sent.Folder != want.Folder || !slices.Equal(sent.Keys, want.Keys) {
		t.Errorf("sent %+v, want %+v", sent, want)
	}
	if box, _ := service.SFTPNumbered(ctx, "2"); box.Reach != Reachable || !box.Checked.Equal(checkMoment) {
		t.Errorf("after the check the storage is %+v", box)
	}

	rootService.checkErr = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	rootService.checkOutput = []string{"Permission denied (publickey).", "Connection closed"}
	result, err = service.Check(ctx, number)
	if err != nil || result.IsReachable || !slices.Equal(result.Lines, rootService.checkOutput) {
		t.Errorf("answered %+v, %v", result, err)
	}
	if box, _ := service.SFTPNumbered(ctx, "2"); box.Reach != NotReachable {
		t.Errorf("after the failed check the storage is %+v", box)
	}

	for _, code := range []string{rootapi.CodeBusy, rootapi.CodeUnreachable, rootapi.CodeMissing} {
		service, rootService := newService(t)
		number := addStorageBox(t, service)
		rootService.checkErr = &rootapi.RefusedError{Reason: code}

		_, err := service.Check(ctx, number)

		var failed *sites.FailedError
		if wantBusy := code == rootapi.CodeBusy; errors.Is(err, ErrBusy) != wantBusy || (!wantBusy && !errors.As(err, &failed)) {
			t.Errorf("a check answered %s was answered %v", code, err)
		}
		if box, _ := service.SFTPNumbered(ctx, "2"); box.Reach != NotCheckedYet {
			t.Errorf("a check answered %s stored %+v", code, box)
		}
	}
	if _, err := service.Check(ctx, 1); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("a check of This server was answered %v", err)
	}
}
