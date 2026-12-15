package web

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backups"
	"serverpanel/internal/rootapi"
)

func (fake *fakeBackupRoot) ReadBackupManifest(ctx context.Context, fields rootapi.BackupFileFields) ([]byte, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	manifest, isBackup := fake.manifests[fields.File]
	if !isBackup {
		return nil, &rootapi.RefusedError{Reason: rootapi.CodeNotBackup}
	}
	return manifest, nil
}

func (fake *fakeBackupRoot) StartRestoreBackup(ctx context.Context, fields rootapi.RestoreBackupFields) (backups.RestoreRun, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.restoreAsked = append(fake.restoreAsked, fields)
	if fake.refusal != nil {
		return nil, fake.refusal
	}
	return fakeRestoreRun{result: fake.restored}, nil
}

type fakeRestoreRun struct {
	result rootapi.RestoreResult
}

func (run fakeRestoreRun) FinishRestore(ctx context.Context, onProgress func(rootapi.BackupProgress) error) (rootapi.RestoreResult, []string, error) {
	return run.result, []string{"restored the backup"}, nil
}

const restoreRoute = "/user/backups/restore"

// putBackupFile lists a backup of the account whose manifest holds manifest.
func (panel *testPanel) putBackupFile(name string, manifest backupfile.Manifest) {
	panel.t.Helper()
	manifest.Version = backupfile.ManifestVersion
	encoded, err := json.Marshal(manifest)
	if err != nil {
		panel.t.Fatal(err)
	}
	panel.backupRoot.lock.Lock()
	defer panel.backupRoot.lock.Unlock()
	if panel.backupRoot.manifests == nil {
		panel.backupRoot.manifests = map[string][]byte{}
	}
	panel.backupRoot.manifests[name] = encoded
}

func restoreForm(file string, parts ...string) url.Values {
	form := url.Values{"file": {file}}
	for _, part := range parts {
		form.Set(part, "on")
	}
	return form
}

// 112 as drawn: the parts the backup holds in their groups and order, every box ticked, the line
// under them and the two buttons; a part that is not in the backup, and a name that is no part,
// are not listed. The plan's sentence follows the drawn one.
func TestRestorePageAsDrawn(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	panel.putBackups("alice", fileEntry(testBackup, 100, "600"))
	panel.putBackupFile(testBackup, backupfile.Manifest{Username: "alice", Parts: []string{
		backupfile.PartDatabases, backupfile.PartEmailSettings, backupfile.PartVacationMessages, backupfile.PartAutoresponders,
		backupfile.PartForwarders, backupfile.PartPOPAccounts, "passwords",
	}})

	page := alice.get(restoreRoute + "?file=" + testBackup)
	wantStatus(t, page, http.StatusOK)
	body := page.Body.String()
	wantInOrder(t, body,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user/backups" class="pf-v6-c-breadcrumb__link">Create / restore backups</a>`,
		`<a class="pf-v6-c-breadcrumb__link pf-m-current" aria-current="page">Select restore options</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Select restore options</h1>`,
		"What is restored replaces what the account has now. Files that were added since the backup stay.",
		`action="/user/backups/restore"`, `name="file" value="`+testBackup+`"`, testBackup,
		"E-mail", `name="pop_accounts" checked`, "POP accounts", `name="forwarders" checked`, "Forwarders",
		`name="autoresponders" checked`, "Autoresponders", `name="vacation_messages" checked`, "Vacation messages",
		`name="email_settings" checked`, "E-mail settings",
		"Databases", `name="databases" checked`, "All user databases",
		"Parts that are not in this backup are not listed.",
		"Restore selected items", `href="/user/backups"`, "Cancel")
	wantNone(t, contentOf(t, body), "Website data", "Domains directory", "Subdomain lists", "FTP accounts", "FTP settings", "passwords")
}

// "Restore selected items" starts the restore in the background and goes back to 111 with its
// notice; the settings go through the pages' own functions, each change with its page's entry,
// and the card "Last result" says what the restore did.
func TestARestoreRunsInTheBackground(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.putBackups("alice", fileEntry(testBackup, 100, "600"))
	panel.putBackupFile(testBackup, backupfile.Manifest{
		Username: "alice", Parts: []string{backupfile.PartDomainsDirectory, backupfile.PartForwarders},
		Domains:    []string{"alice.example.org", "old.example.org"},
		Forwarders: map[string][]backupfile.Forwarder{"alice.example.org": {{Name: "sales", Destination: "a@example.net"}}},
	})
	panel.backupRoot.restored = rootapi.RestoreResult{Written: rootapi.RestoredFiles{Files: 3, Folders: 1, Ending: rootapi.EndedWhole}}
	soFar := len(panel.logged())

	wantRedirect(t, alice.post(restoreRoute, restoreForm(testBackup, backupfile.PartDomainsDirectory, backupfile.PartForwarders)), backupsPath+"?notice=restore-started")
	panel.backups.Wait()
	asked := panel.backupRoot.restoreAsked
	if len(asked) != 1 || asked[0].File != testBackup || !slices.Equal(asked[0].Domains, []string{"alice.example.org"}) {
		t.Errorf("the root service was asked %+v", asked)
	}
	if got := strings.TrimSpace(panel.rowsOf("mail_forwarders")); got != "alice.example.org sales a@example.net" {
		t.Errorf("the forwarders are %q", got)
	}
	ended := alice.get(backupsPath + "?notice=restore-started").Body.String()
	wantAll(t, ended, "Restore started")
	wantInOrder(t, ended, "Last result", "Done", "Restored from "+testBackup+".",
		"Skipped, since they are not finished domains of this account now: old.example.org.",
		"Forwarders: 0 set, 1 created, 0 left out.", "Written: 3 files, 1 folders and 0 links.")
	written := panel.logged()[soFar:]
	for _, want := range []logged{did("Restore alice from a backup", "alice", "alice"), did("Create forwarder sales@alice.example.org", "alice", "alice")} {
		if !slices.Contains(written, want) {
			t.Errorf("Activity is %+v, want %+v among it", written, want)
		}
	}
}

// Refusals: a name 111 does not list, on both routes; a reseller acting while 023 does not let
// it; a file that is no backup and one made for another account, said on 111 with the name
// escaped; no part ticked; a restore while another long job runs.
func TestRestoresThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains()
	const notABackup, foreign = "backup-Dec-3-2026-1.tar.gz", "backup-Dec-4-2026-1.tar.gz"
	panel.putBackups("alice", fileEntry(testBackup, 100, "600"), fileEntry(notABackup, 100, "600"), fileEntry(foreign, 100, "600"), fileEntry("notes.txt", 10, "600"))
	panel.putBackupFile(testBackup, backupfile.Manifest{Username: "alice", Parts: []string{backupfile.PartFTPSettings}})
	panel.putBackupFile(foreign, backupfile.Manifest{Username: "<b>bob</b>", Parts: []string{backupfile.PartFTPSettings}})

	for _, file := range []string{"notes.txt", "../" + testBackup, "<script>x</script>", ""} {
		wantStatus(t, alice.get(restoreRoute+"?file="+url.QueryEscape(file)), http.StatusForbidden)
		refused := alice.post(restoreRoute, restoreForm(file, backupfile.PartFTPSettings))
		wantStatus(t, refused, http.StatusForbidden)
		wantNone(t, refused.Body.String(), "<script>x")
	}
	if len(panel.backupRoot.restoreAsked) != 0 {
		t.Error("a refused name reached the root service")
	}

	notBackup := alice.get(restoreRoute + "?file=" + notABackup)
	wantStatus(t, notBackup, http.StatusUnprocessableEntity)
	wantAll(t, notBackup.Body.String(), backupfile.ErrNotBackup.Error(), "Create a backup")
	madeForBob := alice.get(restoreRoute + "?file=" + foreign)
	wantStatus(t, madeForBob, http.StatusUnprocessableEntity)
	wantAll(t, madeForBob.Body.String(), "This backup was made for the account &lt;b&gt;bob&lt;/b&gt;.")
	wantNone(t, madeForBob.Body.String(), "<b>bob")

	noPart := alice.post(restoreRoute, restoreForm(testBackup))
	wantStatus(t, noPart, http.StatusUnprocessableEntity)
	wantInOrder(t, noPart.Body.String(), "Select restore options", "Tick at least one part.", `name="ftp_settings"`, "Restore selected items")

	panel.setBackupSettings(false, 60)
	asHostco := panel.visitorAs("hostco")
	wantRedirect(t, asHostco.post("/reseller/users/alice/sign-in-as", nil), "/")
	wantStatus(t, asHostco.get(restoreRoute+"?file="+testBackup), http.StatusForbidden)
	wantStatus(t, asHostco.post(restoreRoute, restoreForm(testBackup, backupfile.PartFTPSettings)), http.StatusForbidden)

	release := make(chan struct{})
	panel.backupRoot.hold = release
	wantRedirect(t, alice.post(backupsPath+"/create", allParts()), backupsPath+"?notice=backup-started")
	busy := alice.post(restoreRoute, restoreForm(testBackup, backupfile.PartFTPSettings))
	wantStatus(t, busy, http.StatusServiceUnavailable)
	if busy.Header().Get("Retry-After") != "10" {
		t.Errorf("Retry-After is %q", busy.Header().Get("Retry-After"))
	}
	wantAll(t, busy.Body.String(), "Another backup, restore or deployment is running. Try again in a moment.")
	close(release)
	panel.backups.Wait()
	if len(panel.backupRoot.restoreAsked) != 0 {
		t.Error("a refused restore reached the root service")
	}
}

// Rule: a restore makes a database or database user of the backup only when its name begins with
// the account's prefix; another name is left out with the sentence, and nothing is created.
func TestARestoreLeavesOutDatabasesOfAnotherPrefix(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	panel.putBackups("alice", fileEntry(testBackup, 100, "600"))
	panel.putBackupFile(testBackup, backupfile.Manifest{
		Username: "alice", Parts: []string{backupfile.PartDatabases},
		Databases: []backupfile.Database{
			{Name: "bob12_shop", Users: []string{"bob12_shop"}},
			{Name: "alice_shop", Users: []string{"alice_shop", "bob12_other"}},
		},
	})

	wantRedirect(t, alice.post(restoreRoute, restoreForm(testBackup, backupfile.PartDatabases)), backupsPath+"?notice=restore-started")
	panel.backups.Wait()

	wantInOrder(t, alice.get(backupsPath).Body.String(), "Last result", "All user databases: 2 set, 0 created, 2 left out.",
		"bob12_shop was left out: The name does not begin with this account&#39;s prefix.",
		"bob12_other was left out: The name does not begin with this account&#39;s prefix.")
	if rows := panel.rowsOf("databases"); strings.Contains(rows, "bob12") || strings.Contains(panel.rowsOf("database_users"), "bob12") {
		t.Errorf("the databases are %q, want none made from another prefix's", rows)
	}
}
