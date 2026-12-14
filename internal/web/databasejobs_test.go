package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/backups"
	"serverpanel/internal/rootapi"
)

const (
	exportShopRoute = shopRoute + "/export"
	importShopRoute = shopRoute + "/import"
	shopExport      = "alice_shop-Dec-12-2026-1.sql.gz"
)

func (fake *fakeBackupRoot) StartExportDatabase(ctx context.Context, fields rootapi.DatabaseJobFields) (backups.DatabaseJobRun, error) {
	return fake.startDatabaseJob(fields)
}

func (fake *fakeBackupRoot) StartImportDatabase(ctx context.Context, fields rootapi.DatabaseJobFields) (backups.DatabaseJobRun, error) {
	return fake.startDatabaseJob(fields)
}

func (fake *fakeBackupRoot) startDatabaseJob(fields rootapi.DatabaseJobFields) (backups.DatabaseJobRun, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.databaseAsked = append(fake.databaseAsked, fields)
	if fake.refusal != nil {
		return nil, fake.refusal
	}
	return fakeBackupRun{hold: fake.hold, databaseResult: fake.databaseResult}, nil
}

func (run fakeBackupRun) FinishDatabaseJob(ctx context.Context, onProgress func(rootapi.BackupProgress) error) (rootapi.DatabaseJobResult, []string, error) {
	if run.hold != nil {
		<-run.hold
	}
	return run.databaseResult, nil, nil
}

func (fake *fakeBackupRoot) databaseJobsAsked() []rootapi.DatabaseJobFields {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.databaseAsked
}

// "Export" on 109 signs in as the database's first user, leads back to 109 with the notice that
// links to /backups, and while it runs 109 says so and loads again; then the card says what was
// written, and 107 and 109 show the end of the export as Last backup. The acting phrase is in
// milestone 2's table.
func TestAnExportRunsInTheBackground(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	alice := panel.aliceWithDatabases("shop")
	panel.addDatabaseUserRow("alice_admin", "alice_shop", false)
	release := make(chan struct{})
	panel.backupRoot.hold = release
	panel.backupRoot.databaseResult = rootapi.DatabaseJobResult{File: shopExport, Size: 2048}

	wantRedirect(t, alice.post(exportShopRoute, nil), shopRoute+"?notice=export-started")
	if asked := panel.backupRoot.databaseJobsAsked(); len(asked) != 1 || asked[0] != (rootapi.DatabaseJobFields{Username: "alice", Database: "alice_shop", User: "alice_admin"}) {
		t.Errorf("the root service was asked %+v", asked)
	}
	running := alice.get(shopRoute + "?notice=export-started")
	if running.Header().Get("Refresh") != secondsBetweenReloads {
		t.Errorf("Refresh is %q while the export runs", running.Header().Get("Refresh"))
	}
	wantInOrder(t, running.Body.String(), "Last backup", "Never", "An export or import of this database is running.",
		"Export started", "The file goes into /backups.", `href="/user/files?path=backups"`, "Open /backups")
	second := alice.post(importShopRoute, url.Values{backups.FieldPath: {"dump.sql"}})
	wantStatus(t, second, http.StatusServiceUnavailable)
	if second.Header().Get("Retry-After") != backupBusyRetrySeconds {
		t.Errorf("Retry-After is %q", second.Header().Get("Retry-After"))
	}
	wantAll(t, second.Body.String(), "Another backup, restore or deployment is running. Try again in a moment.", `href="/user/databases/alice_shop"`)

	close(release)
	panel.backups.Wait()
	ended := alice.get(shopRoute)
	if ended.Header().Get("Refresh") != "" {
		t.Error("109 still loads again after the export ended")
	}
	wantInOrder(t, ended.Body.String(), "Last backup", momentText(clock.Now()), "Last result", "Done", shopExport+" was written, 2 KB.")
	wantInOrder(t, alice.get(databasesRoute).Body.String(), rowOf("alice_shop"), cellOf("Last backup", momentText(clock.Now())))

	entries, err := panel.activity.Entries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if newest := entries[0]; newest.What != "Export database alice_shop" || newest.For != "alice" {
		t.Errorf("the export's entry is %+v", newest)
	}
	if phrase := activityPhrases["POST /user/databases/{database}/export"]; phrase.what != "Export a database" {
		t.Errorf("the acting phrase of Export is %q", phrase.what)
	}
	if phrase := activityPhrases["POST /user/databases/{database}/import"]; phrase.what != "Import a database" {
		t.Errorf("the acting phrase of Import is %q", phrase.what)
	}
}

// Import: the form with its one field and its sentence; a path that breaks the rule is refused
// under the field; one that keeps it leads back to 109 with the notice, and the client's last
// line of an import that stopped is on 109, escaped.
func TestAnImportOfAFile(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")

	form := alice.get(importShopRoute).Body.String()
	wantInOrder(t, form, `<a href="/user/databases/alice_shop" class="pf-v6-c-breadcrumb__link">alice_shop</a>`,
		`id="page-title">Import</h1>`, "Tables in the file replace tables of the same name.",
		`action="/user/databases/alice_shop/import"`, "File in your home folder", `name="path"`)

	for _, path := range []string{"", "dump.txt", "../dump.sql"} {
		refused := alice.post(importShopRoute, url.Values{backups.FieldPath: {path}})
		wantStatus(t, refused, statusRefusedForm)
		wantAll(t, refused.Body.String(), "Name a file in your home folder whose name ends in .sql or .sql.gz.")
	}

	panel.backupRoot.databaseResult = rootapi.DatabaseJobResult{Problem: "ERROR 1064 at line 1: near '<b>bold</b>'"}
	wantRedirect(t, alice.post(importShopRoute, url.Values{backups.FieldPath: {"site/dump.sql.gz"}}), shopRoute+"?notice=import-started")
	if asked := panel.backupRoot.databaseJobsAsked(); len(asked) != 1 || asked[0].Path != "site/dump.sql.gz" || asked[0].User != "alice_shop" {
		t.Errorf("the root service was asked %+v", asked)
	}
	panel.backups.Wait()
	page := alice.get(shopRoute).Body.String()
	wantInOrder(t, page, "Last backup", "Never", "Last result", "Failed", "The import stopped: ERROR 1064 at line 1: near &#39;&lt;b&gt;bold&lt;/b&gt;&#39;")
	wantNone(t, page, "<b>bold</b>")
}

// Refusals: a database without a user says so on 109; a reseller acting as its user while 023
// does not let it is refused on each route; the root service's busy is 503.
func TestDatabaseJobsThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	wantRedirect(t, alice.post(deleteShopUsersRoute, url.Values{"ticked": {"alice_shop"}}), shopRoute+"?notice=database-users-deleted")

	alone := alice.post(exportShopRoute, nil)
	wantStatus(t, alone, statusRefusedForm)
	wantAll(t, alone.Body.String(), "Create a database user first.", `<h2 class="pf-v6-c-card__title-text">alice_shop</h2>`)
	if asked := panel.backupRoot.databaseJobsAsked(); len(asked) != 0 {
		t.Errorf("the root service was asked %+v", asked)
	}

	panel.setBackupSettings(false, 60)
	asHostco := panel.visitorAs("hostco")
	wantRedirect(t, asHostco.post("/reseller/users/alice/sign-in-as", nil), "/")
	for name, code := range map[string]int{
		"export":      asHostco.post(exportShopRoute, nil).Code,
		"import page": asHostco.get(importShopRoute).Code,
		"import":      asHostco.post(importShopRoute, url.Values{backups.FieldPath: {"dump.sql"}}).Code,
	} {
		if code != http.StatusForbidden {
			t.Errorf("%s for a reseller acting as alice: status %d, want 403", name, code)
		}
	}

	panel.setBackupSettings(true, 60)
	shop := panel.aliceWithDatabases("blog")
	panel.backupRoot.lock.Lock()
	panel.backupRoot.refusal = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	panel.backupRoot.lock.Unlock()
	busy := shop.post(databasesRoute+"/alice_blog/export", nil)
	wantStatus(t, busy, http.StatusServiceUnavailable)
	if !strings.Contains(busy.Body.String(), "Another backup, restore or deployment is running.") {
		t.Error("the busy answer does not say so")
	}
	wantStatus(t, alice.post(databasesRoute+"/bob_shop/export", nil), http.StatusForbidden)
}
