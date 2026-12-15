package web

import (
	"net/http"
	"net/url"
	"testing"

	"serverpanel/internal/rootapi"
)

const storageBoxHost = "u123456.your-storagebox.de"

func storageFields(name string) url.Values {
	return url.Values{"name": {name}, "host": {storageBoxHost}, "port": {"23"}, "user": {"u123456"}, "folder": {""}, "keys": {gitHubHostKey}}
}

// Backup storage as 038 becomes: "This server" and the SFTP storages, Add storage, the page of a
// storage with the public half of its key, Check, Edit and Delete.
func TestBackupStorage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantInOrder(t, boss.get("/admin").Body.String(),
		sidebarLink("/admin/api-tokens", "API tokens"), sidebarLink("/admin/backup-storage", "Backup storage"), sidebarLink("/admin/source-control", "Source control"))
	wantInOrder(t, boss.get(backupStoragePage.Path).Body.String(),
		"Backup storage", "Places backups can be sent to. The panel signs in there with a key of its own; the private half stays on this server and is never shown.",
		`href="/admin/backup-storage/add"`, "Add storage", "1 - 1 of 1",
		`scope="col">Name</th>`, `scope="col">Kind</th>`, `scope="col">Address</th>`, `scope="col">Used</th>`, `scope="col">Status</th>`,
		"This server", "This server", "This server&#39;s disk", "0 bytes", "Reachable",
	)
	wantInOrder(t, boss.get(backupStoragePage.Path+"/add").Body.String(),
		"Add storage", "no password is asked for", `name="name"`, `name="host"`, `placeholder="u123456.your-storagebox.de"`,
		`name="port"`, "Empty for 22.", `name="user"`, `name="folder"`, "Empty for backups.", `name="keys"`, "ssh-keyscan", "Add", "Cancel")

	asked := panel.rootService.requests()
	wantRedirect(t, boss.post(backupStoragePage.Path+"/add", storageFields("Storage Box")), "/admin/backup-storage/2?notice=storage-added")
	if since := panel.askedSince(asked); since != "make storage key 2 replace=true" {
		t.Errorf("the add asked the root service %q", since)
	}
	added := boss.get("/admin/backup-storage/2?notice=storage-added").Body.String()
	wantAll(t, added, "Storage added")
	wantInOrder(t, added,
		"Storage Box", "SFTP", "Edit", "Check", "Delete",
		"Host", storageBoxHost, "Port", "23", "User", "u123456", "Folder", "backups",
		"Host key fingerprints", fingerprintOf(t, gitHubHostKey), "Status", "Not checked yet",
		"Public key", "Copy", "Add this line to the authorized keys of u123456 at "+storageBoxHost+", then press Check.",
		"ssh-ed25519 "+asText.Replace(testDeployKey)+" server-panel backup storage 2",
	)
	wantInOrder(t, boss.get(backupStoragePage.Path).Body.String(),
		"1 - 2 of 2", "This server", `<a href="/admin/backup-storage/2">Storage Box</a>`, "SFTP", storageBoxHost+":23", "0 bytes", "Not checked yet",
		`action="/admin/backup-storage/2/check"`, `href="/admin/backup-storage/2/edit"`, `action="/admin/backup-storage/2/delete"`)

	asked = panel.rootService.requests()
	wantRedirect(t, boss.post(storagePath(2)+"/check", nil), "/admin/backup-storage/2?notice=storage-checked")
	if since := panel.askedSince(asked); since != "check storage 2 at u123456@"+storageBoxHost+":23/backups" {
		t.Errorf("the check asked the root service %q", since)
	}
	wantAll(t, boss.get(storagePath(2)).Body.String(), "Reachable, ")

	wantInOrder(t, boss.get(storagePath(2)+"/edit").Body.String(),
		"Edit Storage Box", "Files that were sent before stay where they were sent.", `value="Storage Box"`, `value="`+storageBoxHost+`"`, `value="23"`, `value="backups"`)
	asked = panel.rootService.requests()
	wantRedirect(t, boss.post(storagePath(2)+"/edit", storageFields("Moved box")), "/admin/backup-storage/2?notice=storage-saved")
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("the edit asked the root service %q", since)
	}
	wantAll(t, boss.get(storagePath(2)).Body.String(), "Moved box", "Not checked yet", "server-panel backup storage 2")

	asked = panel.rootService.requests()
	wantRedirect(t, boss.post(storagePath(2)+"/delete", nil), "/admin/backup-storage?notice=storage-deleted")
	if since := panel.askedSince(asked); since != "remove storage key 2" {
		t.Errorf("the delete asked the root service %q", since)
	}
	if rows := panel.rowsOf("backup_storages"); rows != "1 This server server  0     0 0\n" {
		t.Errorf("after the delete the table holds %q", rows)
	}
}

// Rule: a check that finds a storage not reachable stores that and shows sftp's lines at once,
// each byte outside the printable ones written '?' and escaped; one refused busy answers 503
// with Retry-After.
func TestCheckOfAStorageThatIsNotReachable(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post(backupStoragePage.Path+"/add", storageFields("Storage Box")), "/admin/backup-storage/2?notice=storage-added")
	panel.rootService.lock.Lock()
	panel.rootService.failCheckStorage = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	panel.rootService.checkStorageOutput = []string{"<script>alert(1)</script>\x1b[31m", "Permission denied (publickey)."}
	panel.rootService.lock.Unlock()

	answer := boss.post(storagePath(2)+"/check", nil)

	wantStatus(t, answer, http.StatusOK)
	wantInOrder(t, answer.Body.String(), "Not reachable, ",
		"What sftp said", "&lt;script&gt;alert(1)&lt;/script&gt;?[31m\nPermission denied (publickey).", "The panel could not sign in to "+storageBoxHost)
	wantNone(t, answer.Body.String(), "<script>alert(1)")
	wantAll(t, boss.get(backupStoragePage.Path).Body.String(), "Not reachable")

	panel.rootService.lock.Lock()
	panel.rootService.failCheckStorage = &rootapi.RefusedError{Reason: rootapi.CodeBusy}
	panel.rootService.lock.Unlock()
	busy := boss.post(storagePath(2)+"/check", nil)
	wantStatus(t, busy, http.StatusServiceUnavailable)
	if busy.Header().Get("Retry-After") != "10" {
		t.Errorf("a busy check answered Retry-After %q", busy.Header().Get("Retry-After"))
	}
	wantAll(t, busy.Body.String(), "Another backup, restore or deployment is running. Try again in a moment.")
}

// Rule: fields that break their rule come back under their field, escaped, and nothing is stored
// or asked; "This server", a storage that is not there and another level get 403.
func TestStoragesThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	before, asked := panel.stateBesideActivity(), panel.rootService.requests()

	for field, value := range map[string]string{"name": "", "host": "<b>", "port": "0", "user": "-oProxyCommand=x", "folder": "../etc", "keys": "<b> " + gitHubHostKey} {
		fields := storageFields("Storage Box")
		fields.Set(field, value)
		answer := boss.post(backupStoragePage.Path+"/add", fields)
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), fieldErrorMark(field))
		wantNone(t, answer.Body.String(), "<b>")
	}
	refused := boss.post(backupStoragePage.Path+"/add", storageFields("This server"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "A storage of this name is in the list already.")

	for _, path := range []string{"/1", "/1/edit", "/3", "/02"} {
		wantStatus(t, boss.get(backupStoragePage.Path+path), http.StatusForbidden)
	}
	for _, path := range []string{"/1/edit", "/1/check", "/1/delete", "/3/check"} {
		wantStatus(t, boss.post(backupStoragePage.Path+path, storageFields("Other")), http.StatusForbidden)
	}
	wantStatus(t, panel.visitorAs("hostco").get(backupStoragePage.Path), http.StatusForbidden)

	if panel.stateBesideActivity() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %q", panel.askedSince(asked))
	}
}
