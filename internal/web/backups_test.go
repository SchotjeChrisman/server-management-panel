package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/backups"
	"serverpanel/internal/databases"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// fakeBackupRoot stands in for the root service's long jobs: it writes down each backup it was
// asked for, refuses with refusal when set, and ends each backup with result once it is let go.
type fakeBackupRoot struct {
	lock    sync.Mutex
	asked   []rootapi.CreateBackupFields
	refusal error
	result  rootapi.BackupResult
	// hold, when set, keeps every backup running until it is closed.
	hold chan struct{}
	// manifests are the manifests of the backup files by name; restored is what every restore
	// answers, and restoreAsked what each was asked.
	manifests    map[string][]byte
	restored     rootapi.RestoreResult
	restoreAsked []rootapi.RestoreBackupFields
	// databaseResult is what every export and import answers, and databaseAsked what each was
	// asked.
	databaseResult rootapi.DatabaseJobResult
	databaseAsked  []rootapi.DatabaseJobFields
}

func (fake *fakeBackupRoot) StartCreateBackup(ctx context.Context, fields rootapi.CreateBackupFields) (backups.BackupRun, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, fields)
	if fake.refusal != nil {
		return nil, fake.refusal
	}
	return fakeBackupRun{result: fake.result, hold: fake.hold}, nil
}

func (fake *fakeBackupRoot) CloseDatabaseDoors(ctx context.Context, fields rootapi.UserFields) ([]string, error) {
	return nil, nil
}

func (fake *fakeBackupRoot) lastAsked() rootapi.CreateBackupFields {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	if len(fake.asked) == 0 {
		return rootapi.CreateBackupFields{}
	}
	return fake.asked[len(fake.asked)-1]
}

type fakeBackupRun struct {
	result         rootapi.BackupResult
	hold           chan struct{}
	databaseResult rootapi.DatabaseJobResult
}

func (run fakeBackupRun) FinishBackup(ctx context.Context, manifest []byte, onProgress func(rootapi.BackupProgress) error) (rootapi.BackupResult, []string, error) {
	if run.hold != nil {
		<-run.hold
	}
	return run.result, []string{"wrote the backup"}, nil
}

// noBackupRows reads nothing of an account for a manifest but its one domain,
// <username>.example.org, and its databases with their users, which an export and an import
// sign in as: the web tests look at the page.
type noBackupRows struct {
	databases *databases.Service
}

func (noBackupRows) Domains(ctx context.Context, username string) ([]string, []string, error) {
	return []string{username + ".example.org"}, nil, nil
}

func (rows noBackupRows) Databases(ctx context.Context, username string) ([]backupfile.Database, error) {
	return rows.databases.FinishedWithUsers(ctx, username)
}

func (noBackupRows) Rows(ctx context.Context, manifest *backupfile.Manifest) error {
	return nil
}

const testBackup = "backup-Dec-2-2026-1.tar.gz"

// allParts is the create form with every part ticked, as the page first shows it.
func allParts() url.Values {
	form := url.Values{}
	for _, part := range backupfile.Parts {
		form.Set(part, "on")
	}
	return form
}

// putBackups puts the folder of backups into the home of the account, with these files.
func (panel *testPanel) putBackups(username string, entries ...rootapi.Entry) {
	panel.home.lock.Lock()
	defer panel.home.lock.Unlock()
	panel.home.folders[homeKey(username, "backups")] = entries
}

func (panel *testPanel) setBackupSettings(resellersMay bool, percent int) {
	panel.t.Helper()
	typed := map[settings.Key]string{settings.BackupMaxDiskUsagePercent: strconv.Itoa(percent), settings.ReleaseChannel: releaserules.Stable}
	if resellersMay {
		typed[settings.ResellersBackUpUsers] = "on"
	}
	if err := panel.settings.Save(context.Background(), settings.CardAdministrator, typed); err != nil {
		panel.t.Fatal(err)
	}
}

// 111 as drawn: the parts in their four groups, every box ticked, the restore card with the
// listed backups, and the backups with Download and Delete; plus the line about larger files and
// the home link after the databases (and DNS records, where the account has them) and before
// Error pages. A file that is no backup is not listed.
func TestBackupsPageAsDrawn(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.putBackups("alice", fileEntry(testBackup, 1288490188, "600"), fileEntry("notes.txt", 10, "600"), folderEntry("backup-Dec-1-2026-1.tar.gz"))

	page := alice.get(backupsPath).Body.String()
	wantInOrder(t, page,
		`<a class="pf-v6-c-breadcrumb__link pf-m-current" aria-current="page">Create / restore backups</a>`,
		"Create a backup",
		"Website data", `name="domains_directory" checked`, "Domains directory", `name="subdomain_lists" checked`, "Subdomain lists",
		"E-mail", "POP accounts", "Forwarders", "Autoresponders", "Vacation messages", "E-mail settings",
		"FTP", "FTP accounts", "FTP settings", "Databases", `name="databases" checked`, "All user databases",
		"E-mail settings are the filters and the catch-all address. FTP accounts do not include the files in their folders.",
		`pf-m-primary panel-compact-button`, "Create backup",
		"Restore", `action="/user/backups/restore"`, `panel-restore-choice`, "Backup file", `<option value="`+testBackup+`"`, "Select restore options",
		"Your current backups", `href="/user/files/upload?path=backups"`, "Upload a backup",
		"Stored in /backups on this server. Download them: a backup on the server is lost with the server.",
		"Larger than 10 MB? Send it into /backups by FTP.",
		"File", "Created", "Size", testBackup, "2 December 09:40", "1.2 GB",
		`href="/user/files/download?path=backups%2F`+testBackup+`"`, "Download", "Delete")
	wantNone(t, page, "notes.txt", "backup-Dec-1-2026-1.tar.gz", "Last result", "Only the newest 200")

	wantInOrder(t, alice.get("/user?domain=alice.example.org").Body.String(),
		`<h2 class="pf-v6-c-card__title-text">Files and data</h2>`, "MySQL databases", `<a href="/user/backups">Create / restore backups</a>`)
}

// Rule: only the newest 200 backups are listed, with a line that says where the others are.
func TestBackupsPageListsTheNewest200(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	var entries []rootapi.Entry
	for day := 1; day <= 201; day++ {
		entry := fileEntry("backup-Jan-1-2026-"+strconv.Itoa(day)+".tar.gz", 100, "600")
		entry.ModifiedUnix = changedAt + int64(day)
		entries = append(entries, entry)
	}
	panel.putBackups("alice", entries...)
	page := alice.get(backupsPath).Body.String()
	wantAll(t, page, "backup-Jan-1-2026-201.tar.gz", "backup-Jan-1-2026-2.tar.gz",
		"Only the newest 200 backups are shown. The older ones are in /backups in the file manager; they appear here when newer ones are deleted.")
	wantNone(t, page, ">backup-Jan-1-2026-1.tar.gz<")
}

// Rule: a backup's name is the account's own text and comes out escaped, in the list, the restore
// choice, the row menu and the card "Last result".
func TestABackupNameComesOutEscaped(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	const name = `"><img src=x onerror=alert(1)>.tar.gz`
	panel.putBackups("alice", fileEntry(name, 100, "600"))
	panel.backupRoot.result = rootapi.BackupResult{File: name}
	wantRedirect(t, alice.post(backupsPath+"/create", allParts()), backupsPath+"?notice=backup-started")
	panel.backups.Wait()

	page := alice.get(backupsPath).Body.String()
	wantNone(t, page, "<img src=x")
	wantAll(t, page, "&lt;img src=x onerror=alert(1)&gt;.tar.gz was written",
		`<option value="&#34;&gt;&lt;img src=x onerror=alert(1)&gt;.tar.gz"`, "Actions for &#34;&gt;&lt;img src=x onerror=alert(1)&gt;.tar.gz")
}

// "Create backup" sends the ticked parts and the threshold of 023 and runs in the background:
// while it runs the page says so and loads again every 2 seconds, a second backup is answered
// 503, and afterwards the card "Last result" says what the backup holds. The entry in Activity
// is the job's.
func TestABackupRunsInTheBackground(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	release := make(chan struct{})
	panel.backupRoot.hold = release
	panel.backupRoot.result = rootapi.BackupResult{File: testBackup, Size: 2048, Files: 3, Folders: 2, Links: 1,
		SpecialFiles: rootapi.Tally{Count: 1, Names: []string{"domains/x/fifo"}}}

	wantRedirect(t, alice.post(backupsPath+"/create", allParts()), backupsPath+"?notice=backup-started")
	asked := panel.backupRoot.lastAsked()
	if asked.Username != "alice" || len(asked.Parts) != len(backupfile.Parts) {
		t.Errorf("the root service was asked %+v, want every part of alice", asked)
	}
	running := alice.get(backupsPath + "?notice=backup-started")
	if running.Header().Get("Refresh") != secondsBetweenReloads {
		t.Errorf("Refresh is %q while the backup runs", running.Header().Get("Refresh"))
	}
	wantAll(t, running.Body.String(), "Backup started", "A backup, restore, export or import of this account is running.")

	second := alice.post(backupsPath+"/create", allParts())
	wantStatus(t, second, http.StatusServiceUnavailable)
	if second.Header().Get("Retry-After") != "10" {
		t.Errorf("Retry-After is %q", second.Header().Get("Retry-After"))
	}
	wantAll(t, second.Body.String(), "Another backup, restore or deployment is running. Try again in a moment.")

	close(release)
	panel.backups.Wait()
	ended := alice.get(backupsPath)
	if ended.Header().Get("Refresh") != "" {
		t.Error("the page still loads again after the backup ended")
	}
	wantInOrder(t, ended.Body.String(), "Last result", "Done",
		testBackup+" was written, 2 KB: 3 files, 2 folders and 1 links.", "Special files left out: 1, among them domains/x/fifo.")
	entries, err := panel.activity.Entries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first := entries[len(entries)-1]; first.What != "Back up alice" || first.For != "alice" || first.Result != activity.Done {
		t.Errorf("the backup's entry is %+v", first)
	}
}

// Refusals: no part ticked; a reseller acting as its user while 023 does not let it, on every
// route; a user while the threshold is 0, but not an admin acting as the user; a name the page
// does not list; the root service's busy.
func TestBackupsThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	panel.putBackups("alice", fileEntry(testBackup, 100, "600"))

	refused := alice.post(backupsPath+"/create", url.Values{})
	wantStatus(t, refused, http.StatusUnprocessableEntity)
	wantAll(t, refused.Body.String(), "Tick at least one part.")

	panel.setBackupSettings(false, 60)
	asHostco := panel.visitorAs("hostco")
	wantRedirect(t, asHostco.post("/reseller/users/alice/sign-in-as", nil), "/")
	for _, answer := range []struct {
		name   string
		answer func() int
	}{
		{"the page", func() int { return asHostco.get(backupsPath).Code }},
		{"create", func() int { return asHostco.post(backupsPath+"/create", allParts()).Code }},
		{"delete", func() int { return asHostco.post(backupsPath+"/delete", url.Values{"file": {testBackup}}).Code }},
	} {
		if code := answer.answer(); code != http.StatusForbidden {
			t.Errorf("%s for a reseller acting as alice: status %d, want 403", answer.name, code)
		}
	}
	wantAll(t, asHostco.get(backupsPath).Body.String(), "The administrator does not let resellers back up or restore their users.")

	panel.setBackupSettings(false, 0)
	off := alice.post(backupsPath+"/create", allParts())
	wantStatus(t, off, http.StatusUnprocessableEntity)
	wantAll(t, off.Body.String(), "The administrator has turned backups by users off.")
	asBoss := panel.visitorAs("boss")
	wantRedirect(t, asBoss.post("/admin/users/alice/sign-in-as", nil), "/")
	wantRedirect(t, asBoss.post(backupsPath+"/create", allParts()), backupsPath+"?notice=backup-started")
	panel.backups.Wait()

	wantStatus(t, alice.post(backupsPath+"/delete", url.Values{"file": {"notes.txt"}}), http.StatusForbidden)
	wantStatus(t, alice.post(backupsPath+"/delete", url.Values{"file": {"../" + testBackup}}), http.StatusForbidden)

	panel.setBackupSettings(true, 100)
	panel.backupRoot.lock.Lock()
	panel.backupRoot.refusal = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	panel.backupRoot.lock.Unlock()
	busy := alice.post(backupsPath+"/create", allParts())
	wantStatus(t, busy, http.StatusServiceUnavailable)
	wantAll(t, busy.Body.String(), "Another backup, restore or deployment is running. Try again in a moment.")
}

// A user at the threshold of 023 is refused with its sentence and no job starts; below it the backup starts.
func TestABackupOverTheThresholdIsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	panel.setBackupSettings(false, 60)
	limit := panel.account("alice").Limits.DiskSpaceMB.Value
	allowed := limit * 1024 * 1024 * 60 / 100

	panel.backupDiskBytes.Store(allowed)
	over := alice.post(backupsPath+"/create", allParts())
	wantStatus(t, over, http.StatusUnprocessableEntity)
	wantAll(t, over.Body.String(), "Backups are allowed below 60 % disk usage.")
	if asked := panel.backupRoot.lastAsked(); asked.Username != "" {
		t.Errorf("a refused backup asked the root service %+v", asked)
	}

	panel.backupDiskBytes.Store(allowed - 1)
	wantRedirect(t, alice.post(backupsPath+"/create", allParts()), backupsPath+"?notice=backup-started")
	panel.backups.Wait()
}

// "Delete" on a row deletes that one name in backups.
func TestABackupIsDeleted(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	panel.putBackups("alice", fileEntry(testBackup, 100, "600"))
	before := panel.home.requests()
	wantRedirect(t, alice.post(backupsPath+"/delete", url.Values{"file": {testBackup}}), backupsPath+"?notice=backup-deleted")
	if since := strings.TrimPrefix(strings.TrimPrefix(panel.home.requests(), before), ", "); since != `delete alice "backups" ["`+testBackup+`"]` {
		t.Errorf("the home was asked %q", since)
	}
	wantAll(t, alice.get(backupsPath+"?notice=backup-deleted").Body.String(), "Backup deleted")
}
