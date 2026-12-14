package backups

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

func (fake *standIn) StartExportDatabase(ctx context.Context, fields rootapi.DatabaseJobFields) (DatabaseJobRun, error) {
	return fake.startDatabaseJob(ctx, fields)
}

func (fake *standIn) StartImportDatabase(ctx context.Context, fields rootapi.DatabaseJobFields) (DatabaseJobRun, error) {
	return fake.startDatabaseJob(ctx, fields)
}

func (fake *standIn) startDatabaseJob(ctx context.Context, fields rootapi.DatabaseJobFields) (DatabaseJobRun, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.databaseAsked = append(fake.databaseAsked, fields)
	fake.startContexts = append(fake.startContexts, ctx)
	if fake.startErr != nil {
		return nil, fake.startErr
	}
	return fakeRun{fake}, nil
}

func (run fakeRun) FinishDatabaseJob(ctx context.Context, onProgress func(rootapi.BackupProgress) error) (rootapi.DatabaseJobResult, []string, error) {
	run.fake.lock.Lock()
	progress, finish := run.fake.progress, run.fake.databaseFinish
	run.fake.lock.Unlock()
	for range progress {
		if err := onProgress(rootapi.BackupProgress{Bytes: 1, Database: "alice_shop"}); err != nil {
			return rootapi.DatabaseJobResult{}, nil, err
		}
	}
	return finish()
}

const shopExport = "alice_shop-Dec-12-2026-1.sql.gz"

// shopFixture is the fixture with alice's databases as rows: alice_shop with two users and
// alice_blog without one.
func shopFixture(t *testing.T) *fixture {
	t.Helper()
	contents := reader{databases: []backupfile.Database{{Name: "alice_shop", Users: []string{"alice_admin", "alice_shop"}}, {Name: "alice_blog", Users: []string{}}}}
	fixture := newFixture(t, contents)
	for _, database := range contents.databases {
		fixture.exec("INSERT INTO databases (name, username, not_finished) VALUES (?, 'alice', 0)", database.Name)
	}
	fixture.rootService.databaseFinish = func() (rootapi.DatabaseJobResult, []string, error) {
		return rootapi.DatabaseJobResult{File: shopExport, Size: 1536}, []string{"exported"}, nil
	}
	return fixture
}

func (fixture *fixture) lastBackups() map[string]bool {
	fixture.t.Helper()
	moments, err := fixture.service.LastBackups(ctx, "alice")
	if err != nil {
		fixture.t.Fatal(err)
	}
	backedUp := map[string]bool{}
	for database, moment := range moments {
		backedUp[database] = moment.Equal(clock)
	}
	return backedUp
}

// An export: the request signs in as the first of the database's users by name, the entry has
// its one step, the row reads done with the file, and the database's last backup is the end of
// the job.
func TestAnExportIsMadeInTheBackground(t *testing.T) {
	fixture := shopFixture(t)
	told := &watcher{}
	if err := fixture.service.Export(ctx, fixture.session("alice", ""), "alice_shop", told); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if want := (rootapi.DatabaseJobFields{Username: "alice", Database: "alice_shop", User: "alice_admin"}); fixture.rootService.databaseAsked[0] != want {
		t.Errorf("the root service was asked %+v, want %+v", fixture.rootService.databaseAsked[0], want)
	}
	if got, want := told.notes(), `begin alice_shop: Write export; start 0; ended 0 failed=false ["exported"]; end failed=false`; got != want {
		t.Errorf("the entry was told\n%s, want\n%s", got, want)
	}
	job := fixture.job("alice")
	if job.Kind != KindExport || job.State != Done || job.File != shopExport || !job.IsAbout("alice_shop") || job.IsAbout("alice_blog") {
		t.Errorf("the row is %+v", job)
	}
	if want := []string{shopExport + " was written, 1.5 KB."}; !slices.Equal(job.ResultLines(), want) {
		t.Errorf("the row says %q, want %q", job.ResultLines(), want)
	}
	if got := fixture.lastBackups(); len(got) != 1 || !got["alice_shop"] {
		t.Errorf("the last backups are %v, want alice_shop's at the job's end", got)
	}
}

// Rule: an import whose client stopped reads failed with the client's last line on the page, and
// not in Activity; it backs nothing up.
func TestAnImportThatStopped(t *testing.T) {
	fixture := shopFixture(t)
	const clientLine = "ERROR 1227 (42000) at line 3: Access denied"
	fixture.rootService.databaseFinish = func() (rootapi.DatabaseJobResult, []string, error) {
		return rootapi.DatabaseJobResult{Problem: clientLine}, []string{`the import of "dump.sql" into the database alice_shop stopped`}, nil
	}
	told := &watcher{}
	if err := fixture.service.Import(ctx, fixture.session("alice", ""), "alice_shop", "dump.sql", told); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if asked := fixture.rootService.databaseAsked[0]; asked.Path != "dump.sql" || asked.User != "alice_admin" {
		t.Errorf("the root service was asked %+v", asked)
	}
	job := fixture.job("alice")
	if want := []string{"The import stopped: " + clientLine}; job.Kind != KindImport || job.State != Failed || job.File != "dump.sql" || !slices.Equal(job.ResultLines(), want) {
		t.Errorf("the row is %+v saying %q", job, job.ResultLines())
	}
	if notes := told.notes(); strings.Contains(notes, clientLine) || !strings.HasSuffix(notes, "end failed=true") {
		t.Errorf("the entry was told %s", notes)
	}
	if len(fixture.lastBackups()) != 0 {
		t.Error("an import backed a database up")
	}

	fixture.rootService.databaseFinish = func() (rootapi.DatabaseJobResult, []string, error) { return rootapi.DatabaseJobResult{}, nil, nil }
	if err := fixture.service.Import(ctx, fixture.session("alice", ""), "alice_shop", "backups/"+shopExport, &watcher{}); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if job := fixture.job("alice"); job.State != Done || !slices.Equal(job.ResultLines(), []string{"Imported."}) {
		t.Errorf("the row is %+v saying %q", job, job.ResultLines())
	}
}

// Rule: an export or an import is refused before anything starts for a database the page did not
// offer, one without a user, a path that is no file of the home ending in .sql or .sql.gz, a
// reseller acting while it may not, and while another long job of the account runs.
func TestDatabaseJobsRefusedBeforeTheyStart(t *testing.T) {
	fixture := shopFixture(t)
	session := fixture.session("alice", "")
	if err := fixture.service.Export(ctx, session, "bob_shop", &watcher{}); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("another account's database: %v", err)
	}
	if err := fixture.service.Export(ctx, session, "alice_blog", &watcher{}); !errors.Is(err, ErrNoDatabaseUser) || err.Error() != "Create a database user first." {
		t.Errorf("a database without a user: %v", err)
	}
	for _, path := range []string{"", "dump.txt", "../dump.sql", "/etc/dump.sql", "a//dump.sql"} {
		var fieldError *accounts.FieldError
		if err := fixture.service.Import(ctx, session, "alice_shop", path, &watcher{}); !errors.As(err, &fieldError) || fieldError.Field != FieldPath {
			t.Errorf("the path %q: %v", path, err)
		}
	}
	resellersMayNot := map[settings.Key]string{settings.BackupMaxDiskUsagePercent: "60", settings.ReleaseChannel: releaserules.Stable}
	if err := fixture.service.settings.Save(ctx, settings.CardAdministrator, resellersMayNot); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Export(ctx, fixture.session("alice", "hostco"), "alice_shop", &watcher{}); !errors.Is(err, ErrResellersNotAllowed) {
		t.Errorf("hostco acting as alice: %v", err)
	}
	fixture.rootService.release = make(chan struct{})
	if err := fixture.service.Create(ctx, session, []string{backupfile.PartFTPSettings}, &watcher{}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Import(ctx, session, "alice_shop", "dump.sql", &watcher{}); !errors.Is(err, ErrBusy) {
		t.Errorf("an import beside a backup: %v", err)
	}
	close(fixture.rootService.release)
	fixture.service.Wait()
	if len(fixture.rootService.databaseAsked) != 0 {
		t.Errorf("the root service was asked %+v", fixture.rootService.databaseAsked)
	}

	fixture.rootService.startErr = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	if err := fixture.service.Export(ctx, session, "alice_shop", &watcher{}); !errors.Is(err, ErrBusy) {
		t.Errorf("the root service's busy: %v", err)
	}
	if job := fixture.job("alice"); job.Kind != KindBackup {
		t.Errorf("a busy refusal wrote the row %+v", job)
	}
}

// Rule: an import whose path the root service refuses as invalid in its first answer, a folder, a
// FIFO or a link out of the home, is refused like a path that breaks the rule, so the form shows
// it; the row is not written.
func TestAnImportOfNoFileIsRefusedOnTheForm(t *testing.T) {
	fixture := shopFixture(t)
	fixture.rootService.startErr = &rootapi.RefusedError{Reason: rootapi.CodeInvalid}
	var fieldError *accounts.FieldError
	if err := fixture.service.Import(ctx, fixture.session("alice", ""), "alice_shop", "folder.sql", &watcher{}); !errors.As(err, &fieldError) || fieldError.Field != FieldPath {
		t.Errorf("a path the root service refused: %v, want the path's field error", err)
	}
	if _, found, err := fixture.service.Job(ctx, "alice"); found || err != nil {
		t.Errorf("a refused path wrote a row (%v)", err)
	}

	// The door is open by the time of that answer, so one that never comes asks for it to close.
	fixture.rootService.startErr = errNotAnswered
	fixture.rootService.doorAnswers = []error{errNotAnswered, nil}
	if err := fixture.service.Import(ctx, fixture.session("alice", ""), "alice_shop", "dump.sql", &watcher{}); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if fixture.rootService.doorsAsked != 2 {
		t.Errorf("after a first answer that never came the doors were asked to be closed %d times, want until the second answered", fixture.rootService.doorsAsked)
	}
}

// Rule: a refusal of the root service is the account's last result in the page's words: a
// database user MariaDB does not have, a file that is not there.
func TestARefusedDatabaseJob(t *testing.T) {
	fixture := shopFixture(t)
	fixture.rootService.startErr = &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	if err := fixture.service.Export(ctx, fixture.session("alice", ""), "alice_shop", &watcher{}); err != nil {
		t.Fatal(err)
	}
	if job := fixture.job("alice"); job.State != Failed || job.Result.Problem != "Create a database user first." {
		t.Errorf("the row is %+v", job)
	}
	fixture.rootService.startErr = nil
	fixture.rootService.databaseFinish = func() (rootapi.DatabaseJobResult, []string, error) {
		return rootapi.DatabaseJobResult{}, nil, &rootapi.RefusedError{Reason: rootapi.CodeNotFile}
	}
	if err := fixture.service.Import(ctx, fixture.session("alice", ""), "alice_shop", "pipe.sql", &watcher{}); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if job := fixture.job("alice"); job.State != Failed || job.Result.Problem != "This is not a file." {
		t.Errorf("the row is %+v", job)
	}
}

// Rule: when the connection of an export breaks before the answer, panel-web asks for the doors
// to be closed until the root service answers; an admin's stop ends the row as stopped.
func TestABrokenOrStoppedDatabaseJob(t *testing.T) {
	fixture := shopFixture(t)
	fixture.rootService.databaseFinish = func() (rootapi.DatabaseJobResult, []string, error) {
		return rootapi.DatabaseJobResult{}, nil, errNotAnswered
	}
	fixture.rootService.doorAnswers = []error{errNotAnswered, nil}
	if err := fixture.service.Export(ctx, fixture.session("alice", ""), "alice_shop", &watcher{}); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if fixture.rootService.doorsAsked != 2 {
		t.Errorf("the doors were asked to be closed %d times, want until the second answered", fixture.rootService.doorsAsked)
	}
	if job := fixture.job("alice"); job.State != Failed || job.Result.Problem != "The panel did not hear back from the root service." {
		t.Errorf("the row is %+v", job)
	}

	fixture.rootService.progress = 1
	told := &watcher{isStopAsked: true}
	if err := fixture.service.Export(ctx, fixture.session("alice", ""), "alice_shop", told); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if job := fixture.job("alice"); job.State != Stopped || job.Result.Problem != "The export was stopped." {
		t.Errorf("the row is %+v", job)
	}
	if !strings.HasSuffix(told.notes(), `ended 0 failed=true ["The export was stopped."]; end stopped`) {
		t.Errorf("the entry was told %s", told.notes())
	}
}

// Rule: a backup of the account is the last backup of each database it holds a dump of, not of
// one it left out; a database that goes takes its moment with it.
func TestABackupIsTheLastBackupOfItsDumps(t *testing.T) {
	fixture := shopFixture(t)
	fixture.exec("INSERT INTO databases (name, username, not_finished) VALUES ('alice_stats', 'alice', 0)")
	fixture.service.reader = reader{databases: []backupfile.Database{
		{Name: "alice_shop", Users: []string{"alice_shop"}}, {Name: "alice_stats", Users: []string{"alice_stats"}}, {Name: "alice_blog", Users: []string{}},
	}}
	fixture.rootService.finish = func() (rootapi.BackupResult, []string, error) {
		return rootapi.BackupResult{File: "backup-Dec-12-2026-1.tar.gz", NotDumped: []rootapi.NotDumped{{Database: "alice_stats", Reason: "mariadb-dump: Got error: 1045"}}}, nil, nil
	}
	if err := fixture.service.Create(ctx, fixture.session("alice", ""), []string{backupfile.PartDatabases}, &watcher{}); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	if got := fixture.lastBackups(); len(got) != 1 || !got["alice_shop"] {
		t.Errorf("the last backups are %v, want alice_shop's alone", got)
	}
	fixture.exec("DELETE FROM databases WHERE name = 'alice_shop'")
	fixture.exec("INSERT INTO databases (name, username, not_finished) VALUES ('alice_shop', 'alice', 0)")
	if got := fixture.lastBackups(); len(got) != 0 {
		t.Errorf("a database made again under its name has the last backups %v", got)
	}
}
