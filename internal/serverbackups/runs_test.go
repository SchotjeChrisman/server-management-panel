package serverbackups

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/backups"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// accountBackups stands in for package backups: each account's backup answers the errors given
// for it, one after the other, and ends well once they are used up.
type accountBackups struct {
	lock    sync.Mutex
	answers map[string][]error
	asked   []string
	keptOut map[string]bool
	// release, when set, holds every backup until it is closed.
	release chan struct{}
}

const fileBytes = 100

func (fake *accountBackups) BackUpForRun(ctx context.Context, username, run string, isStopAsked func() bool) (backups.RunBackup, error) {
	fake.lock.Lock()
	fake.asked = append(fake.asked, username)
	var err error
	if answers := fake.answers[username]; len(answers) > 0 {
		err, fake.answers[username] = answers[0], answers[1:]
	}
	release, isKeptOut := fake.release, fake.keptOut[username]
	fake.lock.Unlock()
	if release != nil {
		<-release
	}
	if isStopAsked() {
		return backups.RunBackup{Output: []string{"The backup was stopped."}}, errors.New("stopped")
	}
	if err != nil {
		return backups.RunBackup{Output: []string{err.Error()}}, err
	}
	return backups.RunBackup{
		Result: rootapi.BackupResult{File: username + ".tar.gz", Size: fileBytes}, Output: []string{"wrote " + run},
		Domains: 2, Databases: 1, IsWithoutDatabases: isKeptOut,
	}, nil
}

func (fake *accountBackups) askedOf() []string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return slices.Clone(fake.asked)
}

// runWatcher stands in for the run's Activity entry: it notes what it was told, and asks to stop
// once isStopAsked is set.
type runWatcher struct {
	lock        sync.Mutex
	told        []string
	isStopAsked bool
}

const testEntry = 7

func (watcher *runWatcher) note(text string) {
	watcher.lock.Lock()
	defer watcher.lock.Unlock()
	watcher.told = append(watcher.told, text)
}

func (watcher *runWatcher) Begin(ctx context.Context, subject string, steps []string) {
	watcher.note("begin: " + strings.Join(steps, ", "))
}

func (watcher *runWatcher) StepStarts(ctx context.Context, position int) bool {
	if watcher.IsStopAsked(ctx) {
		return false
	}
	watcher.note(fmt.Sprint("start ", position))
	return true
}

func (watcher *runWatcher) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
	watcher.note(fmt.Sprintf("ended %d failed=%t %q", position, hasFailed, output))
}

func (watcher *runWatcher) End(ctx context.Context, hasFailed bool) {
	watcher.note(fmt.Sprintf("end failed=%t", hasFailed))
}

func (watcher *runWatcher) EndStopped(ctx context.Context) { watcher.note("end stopped") }

func (watcher *runWatcher) IsStopAsked(ctx context.Context) bool {
	watcher.lock.Lock()
	defer watcher.lock.Unlock()
	return watcher.isStopAsked
}

func (watcher *runWatcher) Entry() int64 { return testEntry }

func (watcher *runWatcher) notes() string {
	watcher.lock.Lock()
	defer watcher.lock.Unlock()
	return strings.Join(watcher.told, "; ")
}

func (fixture *fixture) exec(statement string, values ...any) {
	fixture.t.Helper()
	if _, err := fixture.database.Exec(statement, values...); err != nil {
		fixture.t.Fatal(err)
	}
}

// addAccounts adds finished admins; a name that ends in "-new" is not finished.
func (fixture *fixture) addAccounts(usernames ...string) {
	fixture.t.Helper()
	for _, username := range usernames {
		fixture.exec(`INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
				package_name, suspended, not_finished, sessions_count_from)
			VALUES (?, 'admin', ?, '', '', '{}', '', '', 0, ?, 0)`, username, username, strings.HasSuffix(username, "-new"))
	}
}

// runNow starts a run of "Back up now" and waits for its end.
func (fixture *fixture) runNow(watcher *runWatcher) {
	fixture.t.Helper()
	if err := fixture.service.Start(ctx, "chris", false, watcher); err != nil {
		fixture.t.Fatal(err)
	}
	fixture.service.Wait()
}

func (fixture *fixture) runs() []Run {
	fixture.t.Helper()
	runs, err := fixture.service.Runs(ctx)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return runs
}

// filesLie returns where each file of the run lies, by username.
func (fixture *fixture) filesLie(run int64) map[string]int64 {
	fixture.t.Helper()
	files, err := fixture.service.runFiles(ctx, run)
	if err != nil {
		fixture.t.Fatal(err)
	}
	lying := map[string]int64{}
	for _, file := range files {
		lying[file.username] = file.storage
	}
	return lying
}

// sendToStorageBox adds the SFTP storage 2 and has the schedule send there.
func (fixture *fixture) sendToStorageBox() {
	fixture.t.Helper()
	addStorageBox(fixture.t, fixture.service)
	fixture.saveSchedule(map[settings.Key]string{settings.BackupStorage: "2"})
}

// saveSchedule saves the schedule with these fields changed from a schedule that is off.
func (fixture *fixture) saveSchedule(changed map[settings.Key]string) {
	fixture.t.Helper()
	typed := map[settings.Key]string{settings.BackupHour: "0", settings.BackupDailyKept: "14", settings.BackupWeeklyKept: "8", settings.BackupStorage: "1"}
	for key, value := range changed {
		typed[key] = value
	}
	if err := fixture.service.SaveSchedule(ctx, typed); err != nil {
		fixture.t.Fatal(err)
	}
}

// Rule: a run backs up every finished account in the order of their usernames into the run, as
// one Activity entry with a step each; the row sums the files and reads Complete.
func TestARunBacksUpEveryFinishedAccount(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("bob", "alice", "carol-new")
	watcher := &runWatcher{}
	fixture.runNow(watcher)

	if asked := fixture.backups.askedOf(); !slices.Equal(asked, []string{"alice", "bob"}) {
		t.Errorf("backed up %q, want alice and bob", asked)
	}
	run := fixture.runs()[0]
	want := Run{
		Number: run.Number, Name: "20261212-104000", Started: checkMoment, Ended: checkMoment, StartedBy: "chris", Storage: 1, StorageName: "This server",
		State: RunComplete, Domains: 4, Databases: 2, Bytes: 2 * fileBytes, Entry: testEntry, Files: 2, FilesAtStorage: 2,
	}
	if run.Started.Equal(want.Started) && run.Ended.Equal(want.Ended) {
		run.Started, run.Ended = want.Started, want.Ended
	}
	if run != want {
		t.Errorf("the row is\n%+v, want\n%+v", run, want)
	}
	if got := watcher.notes(); !strings.HasPrefix(got, "begin: Back up alice, Back up bob; start 0; ") || !strings.HasSuffix(got, "end failed=false") {
		t.Errorf("the entry was told %s", got)
	}
	if lying := fixture.filesLie(run.Number); lying["alice"] != 1 || lying["bob"] != 1 {
		t.Errorf("the files lie at %v, want this server", lying)
	}
	if used := fixture.service.storages(t)[0].Used; used != 2*fileBytes {
		t.Errorf("This server holds %d bytes, want %d", used, 2*fileBytes)
	}
}

// Rule: one run at a time; "Back up now" during a run is refused.
func TestBackUpNowDuringARunIsRefused(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	fixture.backups.release = make(chan struct{})
	if err := fixture.service.Start(ctx, "chris", false, &runWatcher{}); err != nil {
		t.Fatal(err)
	}
	fixture.setClock(checkMoment.Add(time.Minute))
	if err := fixture.service.Start(ctx, "chris", false, &runWatcher{}); !errors.Is(err, ErrRunRuns) {
		t.Errorf("a second run: %v, want ErrRunRuns", err)
	}
	close(fixture.backups.release)
	fixture.service.Wait()
	if err := fixture.service.Start(ctx, "chris", false, &runWatcher{}); err != nil {
		t.Errorf("a run after the first ended: %v", err)
	}
}

// Rule: a run left running at a start reads failed, and "Back up now" works again.
func TestARunLeftRunningAtAStartReadsFailed(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec(`INSERT INTO backup_runs (run, scheduled, started, ended, started_by, storage, state, domains, databases, bytes, entry)
		VALUES ('20261211-030000', 1, 1, 0, 'Panel', 1, 'running', 0, 0, 0, 0)`)
	if err := fixture.service.Start(ctx, "chris", false, &runWatcher{}); !errors.Is(err, ErrRunRuns) {
		t.Fatalf("a run beside the one that reads running: %v, want ErrRunRuns", err)
	}
	if err := fixture.service.FailRunning(ctx); err != nil {
		t.Fatal(err)
	}
	if run := fixture.runs()[0]; run.State != RunFailed || !run.Ended.Equal(checkMoment) {
		t.Errorf("the run left running is %+v, want failed", run)
	}
	fixture.runNow(&runWatcher{})
	if runs := fixture.runs(); len(runs) != 2 || runs[0].State != RunComplete {
		t.Errorf("the runs are %+v, want a second that is complete", runs)
	}
}

// Rule: an account answered busy is asked again at the end of the run; after the third time its
// step fails by name and the run reads Failed.
func TestABusyAccountIsAskedAgainAtTheEnd(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bob")
	fixture.backups.answers["alice"] = []error{backups.ErrBusy}
	fixture.runNow(&runWatcher{})
	if asked := fixture.backups.askedOf(); !slices.Equal(asked, []string{"alice", "bob", "alice"}) {
		t.Errorf("asked %q, want alice again at the end", asked)
	}
	if run := fixture.runs()[0]; run.State != RunComplete || run.Bytes != 2*fileBytes {
		t.Errorf("the run is %+v, want complete with both files", run)
	}

	fixture = newFixture(t)
	fixture.addAccounts("alice", "bob")
	fixture.backups.answers["alice"] = slices.Repeat([]error{backups.ErrBusy}, 1+maxBusyAsks)
	watcher := &runWatcher{}
	fixture.runNow(watcher)
	if asked := fixture.backups.askedOf(); !slices.Equal(asked, []string{"alice", "bob", "alice", "alice", "alice"}) {
		t.Errorf("asked %q, want alice four times in all", asked)
	}
	if run := fixture.runs()[0]; run.State != RunFailed {
		t.Errorf("the run is %+v, want failed", run)
	}
	if got := watcher.notes(); !strings.Contains(got, `ended 0 failed=true ["Another backup or restore of alice was still running."]; end failed=true`) {
		t.Errorf("the entry was told %s", got)
	}
}

// Rule: with an SFTP storage each file is sent when it is made; one whose send failed stays on
// this server and is named, the later accounts are still sent, and the run reads Failed. "Used"
// sums what lies at each storage.
func TestASFTPRunSendsEachFile(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bob")
	fixture.sendToStorageBox()
	fixture.rootService.sendErrs = []error{&rootapi.RefusedError{Reason: rootapi.CodeFailed}}
	watcher := &runWatcher{}
	fixture.runNow(watcher)

	run := fixture.runs()[0]
	for _, want := range []string{"send " + run.Name + " of alice to 2", "send " + run.Name + " of bob to 2"} {
		if !slices.Contains(fixture.rootService.requests(), want) {
			t.Errorf("asked %q, want %q", fixture.rootService.requests(), want)
		}
	}
	if run.State != RunFailed || run.Storage != 2 || run.StorageName != "Storage Box" {
		t.Errorf("the run is %+v, want failed at Storage Box", run)
	}
	if lying := fixture.filesLie(run.Number); lying["alice"] != 1 || lying["bob"] != 2 {
		t.Errorf("the files lie at %v, want alice's here and bob's at the storage", lying)
	}
	if got := run.WhereStored(); got != "Storage Box and this server" {
		t.Errorf("the run's files are at %q", got)
	}
	got := watcher.notes()
	if !strings.HasPrefix(got, "begin: Back up alice, Send alice to Storage Box, Back up bob, Send bob to Storage Box;") ||
		!strings.Contains(got, "The file of alice stays on this server") {
		t.Errorf("the entry was told %s", got)
	}
	if storages := fixture.service.storages(t); storages[0].Used != fileBytes || storages[1].Used != fileBytes {
		t.Errorf("used %d and %d, want %d each", storages[0].Used, storages[1].Used, fileBytes)
	}
}

// Rule: a run whose every send failed says its files are on this server, not at its storage.
func TestARunWhoseSendsAllFailedIsStoredHere(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bob")
	fixture.sendToStorageBox()
	failed := &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	fixture.rootService.sendErrs = []error{failed, failed}
	fixture.runNow(&runWatcher{})
	if got := fixture.runs()[0].WhereStored(); got != "This server" {
		t.Errorf("the run's files are at %q, want This server", got)
	}
}

// Rule: a send that finds another transfer running is asked again.
func TestASendWaitsForAnotherTransfer(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	fixture.sendToStorageBox()
	fixture.rootService.sendErrs = []error{&rootapi.RefusedError{Reason: rootapi.CodeBusy}}
	fixture.runNow(&runWatcher{})
	if run := fixture.runs()[0]; run.State != RunComplete || fixture.filesLie(run.Number)["alice"] != 2 {
		t.Errorf("the run is %+v, want complete with the file at the storage", run)
	}
}

// Rule: a stop asked in Activity ends the run before its next step, and the row reads Stopped.
func TestAStopEndsTheRun(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bob")
	watcher := &runWatcher{isStopAsked: true}
	fixture.runNow(watcher)
	if run := fixture.runs()[0]; run.State != RunStopped {
		t.Errorf("the run is %+v, want stopped", run)
	}
	if asked := fixture.backups.askedOf(); len(asked) != 0 {
		t.Errorf("backed up %q after the stop", asked)
	}
	if got := watcher.notes(); !strings.HasSuffix(got, "end stopped") {
		t.Errorf("the entry was told %s", got)
	}
}

// Rule: a kept-out account's step says its databases are not in the backup.
func TestAKeptOutAccountsStepSaysSo(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	fixture.backups.keptOut = map[string]bool{"alice": true}
	watcher := &runWatcher{}
	fixture.runNow(watcher)
	if got := watcher.notes(); !strings.Contains(got, "The databases of alice are not in the backup") {
		t.Errorf("the entry was told %s", got)
	}
}

// Rule: "Delete" removes the run's files at the storage they were sent to, then the run here,
// then the row; a run that runs is not deleted.
func TestDeleteRun(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice", "bob")
	fixture.sendToStorageBox()
	fixture.runNow(&runWatcher{})
	run := fixture.runs()[0]
	asked := len(fixture.rootService.requests())

	if err := fixture.service.DeleteRun(ctx, run.Number); err != nil {
		t.Fatal(err)
	}
	want := []string{"remove stored " + run.Name + "-alice+" + run.Name + "-bob at 2", "remove run " + run.Name}
	if got := fixture.rootService.requests()[asked:]; !slices.Equal(got, want) {
		t.Errorf("asked %q, want %q", got, want)
	}
	if runs := fixture.runs(); len(runs) != 0 {
		t.Errorf("the runs are %+v, want none", runs)
	}
	if used := fixture.service.storages(t)[1].Used; used != 0 {
		t.Errorf("the storage holds %d bytes", used)
	}
	fixture.exec(`INSERT INTO backup_runs (run, scheduled, started, ended, started_by, storage, state, domains, databases, bytes, entry)
		VALUES ('20261211-030000', 1, 1, 0, 'Panel', 1, 'running', 0, 0, 0, 0)`)
	if err := fixture.service.DeleteRun(ctx, fixture.runs()[0].Number); err == nil || err.Error() != errRunRunsNow.Error() {
		t.Errorf("the delete of a run that runs: %v", err)
	}
}

// Rule: a delete that finds another transfer running answers busy and keeps the run.
func TestDeleteRunWhileATransferRuns(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	fixture.sendToStorageBox()
	fixture.runNow(&runWatcher{})
	fixture.rootService.removeErr = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	if err := fixture.service.DeleteRun(ctx, fixture.runs()[0].Number); !errors.Is(err, ErrBusy) {
		t.Errorf("answered %v, want ErrBusy", err)
	}
	if runs := fixture.runs(); len(runs) != 1 {
		t.Errorf("the runs are %+v, want the one", runs)
	}
}

// Rule: a storage that the schedule or a run's row names cannot be deleted.
func TestAStorageInUseStays(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	fixture.sendToStorageBox()
	if err := fixture.service.Delete(ctx, 2); err == nil || err.Error() != errNamedBySchedule.Error() {
		t.Errorf("the delete of the schedule's storage: %v", err)
	}
	fixture.runNow(&runWatcher{})
	fixture.saveSchedule(map[settings.Key]string{settings.BackupStorage: "1"})
	if err := fixture.service.Delete(ctx, 2); err == nil || !strings.HasPrefix(err.Error(), "1 run of the server's backups names this storage.") {
		t.Errorf("the delete of a storage a run names: %v", err)
	}
	if err := fixture.service.DeleteRun(ctx, fixture.runs()[0].Number); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Delete(ctx, 2); err != nil {
		t.Errorf("the delete of a storage nothing names: %v", err)
	}
}

// Rule: the schedule starts a run when one is due, as started by whom it is told; after the run
// the scheduled runs that are not kept are deleted, and a run of "Back up now" never is.
func TestAScheduledRunDeletesWhatIsNotKept(t *testing.T) {
	fixture := newFixture(t)
	fixture.addAccounts("alice")
	fixture.saveSchedule(map[settings.Key]string{settings.BackupScheduleOn: "on", settings.BackupDailyKept: "1", settings.BackupWeeklyKept: "0"})
	for _, run := range []string{"20261210-030000", "20261211-030000"} {
		fixture.exec(`INSERT INTO backup_runs (run, scheduled, started, ended, started_by, storage, state, domains, databases, bytes, entry)
			VALUES (?, 1, ?, 1, 'Panel', 1, 'complete', 0, 0, 0, 0)`, run, mustParseRun(t, run).UnixNano())
	}
	fixture.exec(`INSERT INTO backup_runs (run, scheduled, started, ended, started_by, storage, state, domains, databases, bytes, entry)
		VALUES ('20261209-120000', 0, ?, 1, 'chris', 1, 'complete', 0, 0, 0, 0)`, mustParseRun(t, "20261209-120000").UnixNano())

	watcher := &runWatcher{}
	if err := fixture.service.StartIfDue(ctx, "Panel", watcher); err != nil {
		t.Fatal(err)
	}
	fixture.service.Wait()
	var names []string
	for _, run := range fixture.runs() {
		names = append(names, run.Name)
	}
	if want := []string{"20261212-104000", "20261209-120000"}; !slices.Equal(names, want) {
		t.Errorf("the runs are %q, want %q", names, want)
	}
	for _, removed := range []string{"remove run 20261210-030000", "remove run 20261211-030000"} {
		if !slices.Contains(fixture.rootService.requests(), removed) {
			t.Errorf("asked %q, want %q", fixture.rootService.requests(), removed)
		}
	}
	if run := fixture.runs()[0]; !run.IsScheduled || run.StartedBy != "Panel" {
		t.Errorf("the run is %+v, want scheduled and started by the panel", run)
	}
	if err := fixture.service.StartIfDue(ctx, "Panel", &runWatcher{}); err != nil || len(fixture.runs()) != 2 {
		t.Errorf("a second look the same day: %v, %d runs", err, len(fixture.runs()))
	}
}

func mustParseRun(t *testing.T, run string) time.Time {
	t.Helper()
	moment, err := time.Parse("20060102-150405", run)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}
