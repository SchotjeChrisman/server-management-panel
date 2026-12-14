package backups

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/databases"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

var ctx = context.Background()

var errNotAnswered = errors.New("connect: no such file")

// Rule (023): a reseller acting as one of its users is refused while resellers may not back up
// their users; an admin acting, and the account's own session, never are.
func TestTheResellerSettingInEveryCombination(t *testing.T) {
	for _, actingRole := range []accounts.Role{"", accounts.RoleAdmin, accounts.RoleReseller} {
		for _, resellersMay := range []bool{true, false} {
			isRefused := actingRole == accounts.RoleReseller && !resellersMay
			if err := refusalOfSession(actingRole, resellersMay); errors.Is(err, ErrResellersNotAllowed) != isRefused {
				t.Errorf("acting %q, resellers may %t: %v", actingRole, resellersMay, err)
			}
		}
	}
}

// Rule (023): the threshold binds an account of the role user, unless an admin acts as it: 0 is
// off, 100 and no disk space limit are always; otherwise the account is refused at the limit
// times N by 100, rounded down, or more, as the last count of disk space found it.
func TestTheThresholdInEveryCombination(t *testing.T) {
	limited := accounts.Limits{DiskSpaceMB: accounts.Limit{Value: 1000}}
	unlimited := accounts.UnlimitedLimits()
	const limitBytes = 1000 * 1024 * 1024
	const farOver = 1 << 50
	cases := []struct {
		role       accounts.Role
		actingRole accounts.Role
		limits     accounts.Limits
		percent    int
		used       int64
		want       error
	}{
		{accounts.RoleUser, "", limited, 60, 0, nil},
		{accounts.RoleUser, "", limited, 60, limitBytes*60/100 - 1, nil},
		{accounts.RoleUser, "", limited, 60, limitBytes * 60 / 100, &OverThresholdError{Percent: 60}},
		{accounts.RoleUser, accounts.RoleReseller, limited, 60, limitBytes * 60 / 100, &OverThresholdError{Percent: 60}},
		{accounts.RoleUser, accounts.RoleAdmin, limited, 60, farOver, nil},
		{accounts.RoleUser, "", limited, 0, 0, ErrBackupsOff},
		{accounts.RoleUser, accounts.RoleReseller, limited, 0, 0, ErrBackupsOff},
		{accounts.RoleUser, accounts.RoleAdmin, limited, 0, 0, nil},
		{accounts.RoleUser, "", limited, 100, farOver, nil},
		{accounts.RoleUser, "", unlimited, 60, farOver, nil},
		{accounts.RoleUser, "", accounts.Limits{DiskSpaceMB: accounts.Limit{Value: 1}}, 33, 1024 * 1024 * 33 / 100, &OverThresholdError{Percent: 33}},
		{accounts.RoleUser, "", accounts.Limits{DiskSpaceMB: accounts.Limit{Value: 1}}, 33, 1024*1024*33/100 - 1, nil},
		{accounts.RoleUser, "", accounts.Limits{DiskSpaceMB: accounts.Limit{Value: 0}}, 60, 0, &OverThresholdError{Percent: 60}},
		{accounts.RoleReseller, "", limited, 0, farOver, nil},
		{accounts.RoleReseller, accounts.RoleAdmin, limited, 60, farOver, nil},
		{accounts.RoleAdmin, "", limited, 0, farOver, nil},
	}
	for _, test := range cases {
		service := &Service{diskBytes: func(context.Context, string) (int64, error) { return test.used, nil }}
		owner := accounts.Account{Role: test.role, Limits: test.limits}
		err := service.checkThreshold(ctx, owner, test.actingRole, test.percent)
		var over *OverThresholdError
		if gotOver := errors.As(err, &over); gotOver != errors.As(test.want, &over) || (!gotOver && !errors.Is(err, test.want)) || (gotOver && err.Error() != test.want.Error()) {
			t.Errorf("%s acted for by %q at %d %% with %d bytes used: %v, want %v", test.role, test.actingRole, test.percent, test.used, err, test.want)
		}
	}
}

// standIn stands in for the root service. A backup waits on release when it is set.
type standIn struct {
	lock     sync.Mutex
	asked    []rootapi.CreateBackupFields
	startErr error
	finish   func() (rootapi.BackupResult, []string, error)
	// progress is how many progress lines a backup sends before its end.
	progress int
	release  chan struct{}
	// doorAnswers are what close_database_doors answers, one after the other; the last stays.
	doorAnswers []error
	doorsAsked  int
	manifest    []byte
	// backupFile is the manifest the backup file to restore holds; restore is what a restore
	// answers, and restoreAsked what it was asked.
	backupFile   []byte
	restore      func() (rootapi.RestoreResult, []string, error)
	restoreAsked []rootapi.RestoreBackupFields
	// databaseFinish is what an export or an import answers, and databaseAsked what each was
	// asked.
	databaseFinish func() (rootapi.DatabaseJobResult, []string, error)
	databaseAsked  []rootapi.DatabaseJobFields
	// startContexts are the contexts each backup, export and import was started with.
	startContexts []context.Context
}

func (fake *standIn) StartCreateBackup(ctx context.Context, fields rootapi.CreateBackupFields) (BackupRun, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, fields)
	fake.startContexts = append(fake.startContexts, ctx)
	if fake.startErr != nil {
		return nil, fake.startErr
	}
	return fakeRun{fake}, nil
}

func (fake *standIn) CloseDatabaseDoors(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	answer := fake.doorAnswers[min(fake.doorsAsked, len(fake.doorAnswers)-1)]
	fake.doorsAsked++
	return nil, answer
}

type fakeRun struct {
	fake *standIn
}

func (run fakeRun) FinishBackup(ctx context.Context, manifest []byte, onProgress func(rootapi.BackupProgress) error) (rootapi.BackupResult, []string, error) {
	run.fake.lock.Lock()
	run.fake.manifest = manifest
	release, progress, finish := run.fake.release, run.fake.progress, run.fake.finish
	run.fake.lock.Unlock()
	if release != nil {
		<-release
	}
	for range progress {
		if err := onProgress(rootapi.BackupProgress{Entries: 1}); err != nil {
			return rootapi.BackupResult{}, nil, err
		}
	}
	return finish()
}

// reader stands in for the packages that keep what a backup holds.
type reader struct {
	databases []backupfile.Database
	rowsErr   error
}

func (reader reader) Domains(ctx context.Context, username string) ([]string, []string, error) {
	return []string{username + ".example"}, []string{username + ".example"}, nil
}

func (reader reader) Databases(ctx context.Context, username string) ([]backupfile.Database, error) {
	return reader.databases, nil
}

func (reader reader) Rows(ctx context.Context, manifest *backupfile.Manifest) error {
	manifest.Subdomains = map[string][]string{manifest.Domains[0]: {"blog"}}
	return reader.rowsErr
}

// watcher stands in for an Activity entry: it notes what it was told, and asks to stop once
// isStopAsked is set.
type watcher struct {
	lock        sync.Mutex
	told        []string
	isStopAsked bool
}

func (watcher *watcher) note(text string) {
	watcher.lock.Lock()
	defer watcher.lock.Unlock()
	watcher.told = append(watcher.told, text)
}

func (watcher *watcher) Begin(ctx context.Context, subject string, steps []string) {
	watcher.note("begin " + subject + ": " + strings.Join(steps, ", "))
}

func (watcher *watcher) StepStarts(ctx context.Context, position int) bool {
	watcher.note(fmt.Sprint("start ", position))
	return true
}

func (watcher *watcher) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
	watcher.note(fmt.Sprintf("ended %d failed=%t %q", position, hasFailed, output))
}

func (watcher *watcher) End(ctx context.Context, hasFailed bool) {
	watcher.note(fmt.Sprintf("end failed=%t", hasFailed))
}

func (watcher *watcher) EndStopped(ctx context.Context) {
	watcher.note("end stopped")
}

func (watcher *watcher) IsStopAsked(ctx context.Context) bool {
	watcher.lock.Lock()
	defer watcher.lock.Unlock()
	return watcher.isStopAsked
}

func (watcher *watcher) notes() string {
	watcher.lock.Lock()
	defer watcher.lock.Unlock()
	return strings.Join(watcher.told, "; ")
}

type fixture struct {
	t           *testing.T
	database    *sql.DB
	store       *accounts.Store
	rootService *standIn
	service     *Service
	// disk is the last counted disk space of each account, in bytes.
	disk map[string]int64
}

var clock = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

// newFixture is the backups with boss (admin), hostco (reseller) and alice (its user, with a disk
// space limit of 1000 MB), with 023 at its defaults.
func newFixture(t *testing.T, contents reader) *fixture {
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
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, databases.Schema, Schema, DatabaseBackupsSchema); err != nil {
		t.Fatal(err)
	}
	settingsStore, err := settings.Open(ctx, database)
	if err != nil {
		t.Fatal(err)
	}
	rootService := &standIn{
		finish: func() (rootapi.BackupResult, []string, error) {
			return rootapi.BackupResult{File: "backup-Dec-12-2026-1.tar.gz"}, nil, nil
		},
		doorAnswers: []error{nil},
	}
	service := New(database, store, settingsStore, rootService, contents, func() time.Time { return clock })
	service.doorRetry = time.Millisecond
	t.Cleanup(service.Wait)
	fixture := &fixture{t: t, database: database, store: store, rootService: rootService, service: service, disk: map[string]int64{}}
	service.CallToReadDiskSpace(func(_ context.Context, username string) (int64, error) { return fixture.disk[username], nil })
	limited := accounts.UnlimitedLimits()
	limited.DiskSpaceMB = accounts.Limit{Value: 1000}
	for _, account := range []struct {
		username, role, creator string
		limits                  accounts.Limits
	}{{"boss", "admin", "boss", accounts.UnlimitedLimits()}, {"hostco", "reseller", "boss", accounts.UnlimitedLimits()}, {"alice", "user", "hostco", limited}} {
		limits, err := json.Marshal(account.limits)
		if err != nil {
			t.Fatal(err)
		}
		fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
				package_name, suspended, not_finished, sessions_count_from)
			VALUES (?, ?, ?, ?, '', ?, '', '', 0, 0, 0)`, account.username, account.role, account.creator, account.username+"@example.com", string(limits))
	}
	return fixture
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) session(username, actingFor string) Session {
	fixture.t.Helper()
	account, found, err := fixture.store.Account(ctx, username)
	if err != nil || !found {
		fixture.t.Fatalf("the account %s: %v, %v", username, found, err)
	}
	return Session{Account: account, ActingFor: actingFor}
}

func (fixture *fixture) job(username string) Job {
	fixture.t.Helper()
	job, found, err := fixture.service.Job(ctx, username)
	if err != nil || !found {
		fixture.t.Fatalf("the job of %s: %v, %v", username, found, err)
	}
	return job
}

// A backup: the manifest from panel-web's rows, the request with the domains, the pasted ones
// and each database's first user, the entry's two steps, and the row done with the result. A
// database without a user is named as not dumped.
func TestABackupIsMadeInTheBackground(t *testing.T) {
	contents := reader{databases: []backupfile.Database{{Name: "alice_shop", Users: []string{"alice_admin", "alice_shop"}}, {Name: "alice_blog", Users: []string{}}}}
	fixture := newFixture(t, contents)
	told := &watcher{}
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartDatabases, backupfile.PartDomainsDirectory, backupfile.PartSubdomainLists}, told); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()

	asked := fixture.rootService.asked[0]
	wantFields := rootapi.CreateBackupFields{
		Username: "alice", Destination: rootapi.DestinationHome, Parts: []string{backupfile.PartDomainsDirectory, backupfile.PartSubdomainLists, backupfile.PartDatabases},
		Domains: []string{"alice.example"}, Pasted: []string{"alice.example"},
		Databases: []rootapi.BackupDatabase{{Name: "alice_shop", User: "alice_admin"}},
	}
	if fmt.Sprint(asked) != fmt.Sprint(wantFields) {
		t.Errorf("the root service was asked\n%+v, want\n%+v", asked, wantFields)
	}
	manifest, err := backupfile.ReadManifest(fixture.rootService.manifest, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !manifest.Made.Equal(clock) || len(manifest.Databases) != 2 || manifest.Subdomains["alice.example"][0] != "blog" {
		t.Errorf("the manifest is %+v", manifest)
	}
	if got, want := told.notes(), `begin alice: Read settings, Write backup; start 0; ended 0 failed=false []; start 1; ended 1 failed=false []; end failed=false`; got != want {
		t.Errorf("the entry was told\n%s, want\n%s", got, want)
	}
	job := fixture.job("alice")
	if job.State != Done || job.File != "backup-Dec-12-2026-1.tar.gz" || !slices.Equal(job.ResultLines()[1:], []string{"The database alice_blog was not backed up: Create a database user first."}) {
		t.Errorf("the row is %+v with %q", job, job.ResultLines())
	}
}

// Rule: a backup, an export and an import go on after the page's request has ended: the root
// service ends a long job whose connection closes.
func TestALongJobOutlivesTheRequest(t *testing.T) {
	fixture := shopFixture(t)
	starts := map[string]func(context.Context) error{
		"backup": func(request context.Context) error {
			return fixture.service.Create(request, fixture.session("alice", ""), []string{backupfile.PartFTPSettings}, &watcher{})
		},
		"export": func(request context.Context) error {
			return fixture.service.Export(request, fixture.session("alice", ""), "alice_shop", &watcher{})
		},
		"import": func(request context.Context) error {
			return fixture.service.Import(request, fixture.session("alice", ""), "alice_shop", "dump.sql", &watcher{})
		},
	}
	for kind, start := range starts {
		request, endRequest := context.WithCancel(ctx)
		if err := start(request); err != nil {
			t.Fatalf("the %s: %v", kind, err)
		}
		endRequest()
		fixture.service.Wait()
		started := fixture.rootService.startContexts[len(fixture.rootService.startContexts)-1]
		if started.Err() != nil {
			t.Errorf("the %s was started on the request's context, which ends with the request", kind)
		}
	}
}

// Rule: one long job per account, refused from panel-web's own row; another account is not.
func TestOneLongJobPerAccount(t *testing.T) {
	fixture := newFixture(t, reader{})
	fixture.rootService.release = make(chan struct{})
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartFTPSettings}, &watcher{}); err != nil {
		t.Fatal(err)
	}
	if fixture.job("alice").State != Running {
		t.Error("the row of a backup that runs does not read running")
	}
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartFTPSettings}, &watcher{}); !errors.Is(err, ErrBusy) {
		t.Errorf("a second backup of alice answered %v, want busy", err)
	}
	if err := fixture.service.Create(ctx, fixture.session("hostco", ""), []string{backupfile.PartFTPSettings}, &watcher{}); err != nil {
		t.Errorf("a backup of hostco beside alice's answered %v", err)
	}
	if len(fixture.rootService.asked) != 2 {
		t.Errorf("the root service was asked %d times, want 2: the second of alice is refused before", len(fixture.rootService.asked))
	}
	close(fixture.rootService.release)
}

// Rule: the root service's busy is ErrBusy and leaves the row as it was; its other refusals,
// and a manifest over its cap, are the account's last result.
func TestARefusedStart(t *testing.T) {
	fixture := newFixture(t, reader{})
	fixture.rootService.startErr = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartFTPSettings}, &watcher{}); !errors.Is(err, ErrBusy) {
		t.Errorf("busy answered %v", err)
	}
	if _, found, _ := fixture.service.Job(ctx, "alice"); found {
		t.Error("a busy refusal wrote a row")
	}
	fixture.rootService.startErr = &rootapi.RefusedError{Reason: rootapi.CodeKeyGone}
	told := &watcher{}
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartFTPSettings}, told); err != nil {
		t.Fatal(err)
	}
	job := fixture.job("alice")
	if want := "Backups are not possible until the administrator has repaired this server's key file."; job.State != Failed || !slices.Equal(job.ResultLines(), []string{want}) {
		t.Errorf("the row is %+v with %q", job, job.ResultLines())
	}
	if !strings.HasSuffix(told.notes(), "end failed=true") {
		t.Errorf("the entry was told %s", told.notes())
	}
}

// Rule: no part ticked is refused at the field; a name that is no part was not sent by the page.
func TestTheTickedParts(t *testing.T) {
	fixture := newFixture(t, reader{})
	var fieldError *accounts.FieldError
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), nil, &watcher{}); !errors.As(err, &fieldError) || fieldError.Field != FieldParts {
		t.Errorf("no part answered %v", err)
	}
	for _, parts := range [][]string{{"passwords"}, {backupfile.PartDatabases, backupfile.PartDatabases}} {
		if err := fixture.service.Create(ctx, fixture.session("alice", ""), parts, &watcher{}); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("%q answered %v", parts, err)
		}
	}
	if len(fixture.rootService.asked) != 0 {
		t.Error("a refused request reached the root service")
	}
}

// Rule: the settings of 023 refuse before anything starts: a reseller acting while it may not,
// and a user while the threshold is 0.
func TestTheSettingsRefuseBeforeTheJob(t *testing.T) {
	fixture := newFixture(t, reader{})
	off := map[settings.Key]string{settings.BackupMaxDiskUsagePercent: "0", settings.ReleaseChannel: releaserules.Stable}
	if err := fixture.service.settings.Save(ctx, settings.CardAdministrator, off); err != nil {
		t.Fatal(err)
	}
	parts := []string{backupfile.PartFTPSettings}
	if err := fixture.service.Create(ctx, fixture.session("alice", "hostco"), parts, &watcher{}); !errors.Is(err, ErrResellersNotAllowed) {
		t.Errorf("hostco acting as alice answered %v", err)
	}
	if err := fixture.service.CheckSession(ctx, fixture.session("alice", "hostco")); !errors.Is(err, ErrResellersNotAllowed) {
		t.Errorf("the page for hostco acting as alice answered %v", err)
	}
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), parts, &watcher{}); !errors.Is(err, ErrBackupsOff) {
		t.Errorf("alice at 0 %% answered %v", err)
	}
	if err := fixture.service.Create(ctx, fixture.session("alice", "boss"), parts, &watcher{}); err != nil {
		t.Errorf("boss acting as alice at 0 %% answered %v", err)
	}
	fixture.service.Wait()
	if asked := fixture.rootService.asked; len(asked) != 1 {
		t.Errorf("the root service was asked %+v, want boss's backup only", asked)
	}
}

// Rule: a user whose last counted disk space is at the threshold or over it is refused with the
// percent of 023 before the job starts: no row, no entry, nothing asked of the root service. An
// account not counted yet takes 0 and backs up.
func TestOverTheThreshold(t *testing.T) {
	fixture := newFixture(t, reader{})
	parts := []string{backupfile.PartFTPSettings}
	const allowed = 1000 * 1024 * 1024 * 60 / 100
	fixture.disk["alice"] = allowed
	told := &watcher{}
	var over *OverThresholdError
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), parts, told); !errors.As(err, &over) || err.Error() != "Backups are allowed below 60 % disk usage." {
		t.Fatalf("alice at the threshold answered %v", err)
	}
	if _, found, err := fixture.service.Job(ctx, "alice"); err != nil || found || told.notes() != "" || len(fixture.rootService.asked) != 0 {
		t.Errorf("a refused backup left a row (%t, %v), an entry %q or a request %+v", found, err, told.notes(), fixture.rootService.asked)
	}
	fixture.disk["alice"] = allowed - 1
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), parts, &watcher{}); err != nil {
		t.Errorf("alice just under the threshold answered %v", err)
	}
	fixture.service.Wait()
}

// Rule: an admin's stop is seen at a progress line: the connection is closed, the entry ends as
// stopped and so does the row.
func TestAStopAtAProgressLine(t *testing.T) {
	fixture := newFixture(t, reader{})
	fixture.rootService.progress = 3
	told := &watcher{isStopAsked: true}
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartFTPSettings}, told); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if job := fixture.job("alice"); job.State != Stopped || !slices.Equal(job.ResultLines(), []string{"The backup was stopped."}) {
		t.Errorf("the row is %+v", job)
	}
	if !strings.HasSuffix(told.notes(), `ended 1 failed=true ["The backup was stopped."]; end stopped`) {
		t.Errorf("the entry was told %s", told.notes())
	}
}

// Rule: when the connection of a job with a database breaks before the answer, panel-web asks
// for the doors to be closed until the root service answers, and only then the row reads failed.
// Without a database it asks nothing.
func TestABrokenConnectionClosesTheDoorsFirst(t *testing.T) {
	contents := reader{databases: []backupfile.Database{{Name: "alice_shop", Users: []string{"alice_shop"}}}}
	fixture := newFixture(t, contents)
	fixture.rootService.finish = func() (rootapi.BackupResult, []string, error) { return rootapi.BackupResult{}, nil, errNotAnswered }
	fixture.rootService.doorAnswers = []error{errNotAnswered, errNotAnswered, &rootapi.RefusedError{Reason: rootapi.CodeFailed}}
	fixture.rootService.release = make(chan struct{})
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartDatabases}, &watcher{}); err != nil {
		t.Fatal(err)
	}
	close(fixture.rootService.release)
	fixture.service.Wait()
	if fixture.rootService.doorsAsked != 3 {
		t.Errorf("the doors were asked to be closed %d times, want until the third answered", fixture.rootService.doorsAsked)
	}
	if job := fixture.job("alice"); job.State != Failed || job.Result.Problem != "The panel did not hear back from the root service." {
		t.Errorf("the row is %+v", job)
	}

	fixture = newFixture(t, reader{})
	fixture.rootService.finish = func() (rootapi.BackupResult, []string, error) { return rootapi.BackupResult{}, nil, errNotAnswered }
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartDatabases}, &watcher{}); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if fixture.rootService.doorsAsked != 0 {
		t.Error("a backup without a database asked for doors to be closed")
	}
}

// Rule: a job that read "running" when the panel started reads failed, and the next one starts.
func TestAJobLeftRunningAtTheStart(t *testing.T) {
	fixture := newFixture(t, reader{})
	fixture.exec(`INSERT INTO account_jobs (username, kind, state, started, ended, file, result) VALUES ('alice', 'backup', 'running', 1, 0, '', '{}')`)
	if err := fixture.service.FailRunning(ctx); err != nil {
		t.Fatal(err)
	}
	if job := fixture.job("alice"); job.State != Failed || job.Result.Problem != "The panel was restarted." {
		t.Errorf("the row is %+v", job)
	}
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartFTPSettings}, &watcher{}); err != nil {
		t.Errorf("the next backup answered %v", err)
	}
}

// The sentences of the card "Last result".
func TestTheResultSentences(t *testing.T) {
	done := Job{State: Done, Result: Result{Backup: rootapi.BackupResult{
		File: "backup-Dec-12-2026-1.tar.gz", Size: 1536, Files: 12, Folders: 3, Links: 1,
		BadNames: rootapi.Tally{Count: 2}, SpecialFiles: rootapi.Tally{Count: 1, Names: []string{"run/fifo"}},
		Unreadable: rootapi.Tally{Count: 3, Names: []string{"a", "b"}}, Changed: rootapi.Tally{Count: 1, Names: []string{"log"}},
		NotDumped: []rootapi.NotDumped{{Database: "alice_shop", Reason: "mariadb-dump: Got error: 1045"}},
	}}}
	want := []string{
		"backup-Dec-12-2026-1.tar.gz was written, 1.5 KB: 12 files, 3 folders and 1 links.",
		"Left out for their name: 2.",
		"Special files left out: 1, among them run/fifo.",
		"Could not be read: 3, among them a, b.",
		"Changed while they were read: 1, among them log.",
		"The database alice_shop was not backed up: mariadb-dump: Got error: 1045",
	}
	if got := done.ResultLines(); !slices.Equal(got, want) {
		t.Errorf("a done job says\n%q, want\n%q", got, want)
	}
	for code, sentence := range map[string]string{
		rootapi.CodeLowSpace: "Less than 10 % of the disk is free.", rootapi.CodeDiskFull: "The disk is full.",
		rootapi.CodeExists:  "There are 99 backups of today already. Delete one or rename it.",
		rootapi.CodeTooMany: "The home holds more than 2000000 entries, more than one backup holds.",
	} {
		if got := sentenceFor(&rootapi.RefusedError{Reason: code}); got != sentence {
			t.Errorf("%s says %q, want %q", code, got, sentence)
		}
	}
	if (Job{State: Running}).ResultLines() != nil {
		t.Error("a running job has a result")
	}
}
