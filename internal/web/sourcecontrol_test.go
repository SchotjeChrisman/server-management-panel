package web

import (
	"net/url"
	"testing"

	"serverpanel/internal/deployrules"
)

// gitHubECDSAKey is a second host key line ssh-keygen made.
const gitHubECDSAKey = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBBceU6m78qUlQMuWk76ikK2LG3lywCwOjFjg5YbpXhVrydzKSOwuPcYmaTn9qfMK9aP1++ZjEJBBcik9VQQ2Zlw="

func fingerprintOf(t *testing.T, line string) string {
	t.Helper()
	key, isKey := deployrules.ParseHostKey(line)
	if !isKey {
		t.Fatalf("%q is no host key line", line)
	}
	return asText.Replace(key.Fingerprint())
}

// Source control as 039 becomes: the git servers with their fingerprints and how many sites
// deploy from each, "Add a git server", the edit of a server's host key lines, and the deploy
// keys in use. Every save has known_hosts written whole; a server a site deploys from is not
// deleted.
func TestSourceControl(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantAll(t, boss.get("/admin").Body.String(), sidebarLink("/admin/source-control", "Source control"))
	wantInOrder(t, boss.get(sourceControlPage.Path+"/add").Body.String(),
		"Add a git server", `name="host"`, `placeholder="github.com"`, `name="port"`, "Empty for 22.", `name="keys"`, "ssh-keyscan", "Add", "Cancel")

	asked := panel.rootService.requests()
	panel.addGitHub()
	if since := panel.askedSince(asked); since != "write git hosts: github.com:22 with 1 keys" {
		t.Errorf("the root service was asked %q", since)
	}
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, alice.post(deploymentsOfAlice+"/edit", repositoryFields(gitHubAddress)), deploymentsOfAlice+"?notice=repository-saved")

	wantInOrder(t, boss.get(sourceControlPage.Path).Body.String(),
		"Source control", "Add a git server", "Delete selected",
		`scope="col">Host</th>`, `scope="col">Fingerprints</th>`, `scope="col">Used by</th>`,
		rowOf("1"), `<a href="/admin/source-control/1/edit">github.com</a>`, fingerprintOf(t, gitHubHostKey), "1 site",
		"Deploy keys in use", `scope="col">Domain</th>`, `scope="col">Account</th>`, `scope="col">Fingerprint</th>`,
		"alice.example.org", "alice", fingerprintOf(t, "ssh-ed25519 "+testDeployKey),
	)

	wantAll(t, boss.get(sourceControlPage.Path+"/1/edit").Body.String(), "Edit github.com", "only the host key lines change", asText.Replace(gitHubHostKey))
	asked = panel.rootService.requests()
	wantRedirect(t, boss.post(sourceControlPage.Path+"/1/edit", url.Values{"keys": {gitHubHostKey + "\r\n" + gitHubECDSAKey}}), sourceControlPage.Path+"?notice=git-server-saved")
	if since := panel.askedSince(asked); since != "write git hosts: github.com:22 with 2 keys" {
		t.Errorf("the edit asked the root service %q", since)
	}
	wantAll(t, boss.get(sourceControlPage.Path).Body.String(), fingerprintOf(t, gitHubECDSAKey))

	refused := boss.post(sourceControlPage.Path+"/delete", ticked("1"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "1 site deploys from this server.")
	wantStatus(t, boss.post(sourceControlPage.Path+"/delete", ticked("2")), 403)
	wantStatus(t, boss.get(sourceControlPage.Path+"/2/edit"), 403)

	wantRedirect(t, alice.post(deploymentsOfAlice+"/remove", nil), deploymentsOfAlice+"?notice=deployment-removed")
	wantRedirect(t, boss.post(sourceControlPage.Path+"/delete", ticked("1")), sourceControlPage.Path+"?notice=git-servers-deleted")
	if rows := panel.rowsOf("git_servers"); rows != "" {
		t.Errorf("after the delete the table holds %q", rows)
	}
}

// Rule: a host, a port or key lines that break their rule come back under their field, escaped,
// and nothing is written.
func TestGitServersThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	before, asked := panel.state(), panel.rootService.requests()

	for field, fields := range map[string]url.Values{
		"host": {"host": {"<b>"}, "port": {""}, "keys": {gitHubHostKey}},
		"port": {"host": {"github.com"}, "port": {"0"}, "keys": {gitHubHostKey}},
		"keys": {"host": {"github.com"}, "port": {""}, "keys": {"github.com " + gitHubHostKey}},
	} {
		answer := boss.post(sourceControlPage.Path+"/add", fields)
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), fieldErrorMark(field))
		wantNone(t, answer.Body.String(), "<b>")
	}
	wantStatus(t, panel.visitorAs("hostco").get(sourceControlPage.Path), 403)

	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused add changed what is stored or reached the root service: %q", panel.askedSince(asked))
	}
}
