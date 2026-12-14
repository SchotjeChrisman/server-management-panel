package web

import (
	"net/http"
	"net/url"
	"testing"

	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
)

const (
	deploymentsOfAlice = "/user/domains/alice.example.org/deployments"
	testCommit         = "a41c9e2b7be0d15c09f3aa0123456789abcdef01"
	gitHubAddress      = "git@github.com:example/site.git"
	// gitHubHostKey is a host key line ssh-keygen made.
	gitHubHostKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1"
)

// addGitHub puts github.com on port 22 into Source control as the admin does.
func (panel *testPanel) addGitHub() {
	panel.t.Helper()
	answer := panel.visitorAs("boss").post(sourceControlPage.Path+"/add", url.Values{"host": {"github.com"}, "port": {""}, "keys": {gitHubHostKey}})
	wantRedirect(panel.t, answer, sourceControlPage.Path+"?notice=git-server-added")
}

func repositoryFields(repository string) url.Values {
	return url.Values{"repository": {repository}, "branch": {"main"}}
}

// holdDeployments makes the root service's deploy wait until the function it returns is called,
// and answer result then.
func (panel *testPanel) holdDeployments(result rootapi.DeployResult) (release func()) {
	started, released := make(chan struct{}), make(chan struct{})
	panel.rootService.lock.Lock()
	panel.rootService.deployResult = result
	panel.rootService.whileDeploying = func() {
		started <- struct{}{}
		<-released
	}
	panel.rootService.lock.Unlock()
	return func() {
		<-started
		released <- struct{}{}
	}
}

func (panel *testPanel) answerDeployments(result rootapi.DeployResult) {
	panel.rootService.lock.Lock()
	defer panel.rootService.lock.Unlock()
	panel.rootService.deployResult = result
	panel.rootService.whileDeploying = nil
}

// Deployments as drawn on 142: before a repository only "Set up"; the first save makes the key;
// then the repository, the deploy key with Copy, the script and the history with "Deploy now",
// which reloads every 2 seconds while a deployment runs. The commit's message and the output
// are escaped like every text.
func TestDeploymentsArePutTogetherAndRun(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.addGitHub()

	wantInOrder(t, alice.get(deploymentsOfAlice).Body.String(),
		`<a class="pf-v6-c-breadcrumb__link pf-m-current" aria-current="page">Deployments</a>`,
		"No repository yet.", `href="`+deploymentsOfAlice+`/edit"`, "Set up")
	wantAll(t, alice.get("/user?domain=alice.example.org").Body.String(), `<a href="`+deploymentsOfAlice+`">Deployments</a>`)
	wantInOrder(t, alice.get(deploymentsOfAlice+"/edit").Body.String(),
		"Edit repository", `name="repository" value=""`, `placeholder="git@github.com:example/site.git"`, `name="branch" value="main"`, "Save", "Cancel")

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(deploymentsOfAlice+"/edit", repositoryFields(gitHubAddress)), deploymentsOfAlice+"?notice=repository-saved")
	if since := panel.askedSince(asked); since != "make deploy key of alice.example.org of alice replace=false" {
		t.Errorf("the root service was asked %q, want the deploy key made", since)
	}
	saved := alice.get(deploymentsOfAlice + "?notice=repository-saved").Body.String()
	wantAll(t, saved, "Repository saved")
	wantInOrder(t, saved,
		"Repository", "Edit", gitHubAddress, "Branch", "main",
		"Deploys", "When Deploy now is pressed or the API is called",
		"Keeps", "The last 20 deployments; each can be deployed again",
		"Deploy key", `data-copy="deploy-key"`, "Copy", "Add this key to the repository as a read-only deploy key.",
		`id="deploy-key">ssh-ed25519 `+asText.Replace(testDeployKey)+` alice.example.org deploy key</code>`, "Make a new key",
		"Deploy script", `name="script"`, "Save script",
		"History", "Deploy now", "Remove deployment",
		`scope="col">Commit</th>`, `scope="col">Message</th>`, `scope="col">Started</th>`, `scope="col">Took</th>`, `scope="col">Result</th>`,
	)
	wantRedirect(t, alice.post(deploymentsOfAlice+"/script", url.Values{"script": {"npm ci\r\n"}}), deploymentsOfAlice+"?notice=script-saved")
	wantRedirect(t, alice.post(deploymentsOfAlice+"/key", nil), deploymentsOfAlice+"?notice=key-made")

	hostile := "<script>alert(1)</script>"
	release := panel.holdDeployments(rootapi.DeployResult{EndedWell: true, Commit: testCommit, Message: hostile, Output: "== fetch\n" + hostile + "\n"})
	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(deploymentsOfAlice+"/deploy", nil), deploymentsOfAlice+"?notice=deployment-started")
	running := alice.get(deploymentsOfAlice)
	if running.Header().Get("Refresh") != "2" {
		t.Errorf("while a deployment runs the page has Refresh %q, want 2", running.Header().Get("Refresh"))
	}
	wantAll(t, running.Body.String(), "Running")
	release()
	panel.deployments.Wait()
	if since := panel.askedSince(asked); since != `deploy alice.example.org of alice from `+gitHubAddress+` main commit=""` {
		t.Errorf("the root service was asked %q", since)
	}

	ended := alice.get(deploymentsOfAlice)
	if ended.Header().Get("Refresh") != "" {
		t.Error("the page still reloads after the deployment ended")
	}
	wantAll(t, ended.Body.String(), "a41c9e2", "&lt;script&gt;alert(1)&lt;/script&gt;", "Live", "Show output", "Deploy this commit again")
	wantNone(t, ended.Body.String(), hostile)
	output := alice.get(deploymentsOfAlice + "/1").Body.String()
	wantInOrder(t, output, "Deployment 1", "Live", "Started by alice at", "== fetch\n&lt;script&gt;alert(1)&lt;/script&gt;", "Back to Deployments")
	wantNone(t, output, hostile)

	panel.answerDeployments(rootapi.DeployResult{EndedWell: true, Commit: testCommit, Message: "Again"})
	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(deploymentsOfAlice+"/1/again", nil), deploymentsOfAlice+"?notice=deployment-started")
	panel.deployments.Wait()
	if since := panel.askedSince(asked); since != `deploy alice.example.org of alice from `+gitHubAddress+` main commit="`+testCommit+`"` {
		t.Errorf("again asked the root service %q", since)
	}
	wantInOrder(t, alice.get(deploymentsOfAlice).Body.String(), "Again", "Live", "Replaced")

	wantRedirect(t, alice.post(deploymentsOfAlice+"/remove", nil), deploymentsOfAlice+"?notice=deployment-removed")
	if rows := panel.rowsOf("deployments") + panel.rowsOf("deployment_runs"); rows != "" {
		t.Errorf("after Remove the tables hold %q", rows)
	}
	wantAll(t, alice.get(deploymentsOfAlice).Body.String(), "No repository yet.")
}

// Rule: a deployment number that is not the domain's is 403; an address whose host the admin did
// not add is refused under its field; a deployment while one of the account runs is 503 with
// Retry-After 10; nothing of this changes what is stored.
func TestDeploymentsThatAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	panel.addGitHub()

	notAdded := alice.post(deploymentsOfAlice+"/edit", repositoryFields("git@gitlab.com:example/<b>.git"))
	wantStatus(t, notAdded, statusRefusedForm)
	wantAll(t, notAdded.Body.String(), fieldErrorMark("repository"), "Give an SSH address", `value="git@gitlab.com:example/&lt;b&gt;.git"`)
	wantAll(t, alice.post(deploymentsOfAlice+"/edit", repositoryFields("git@gitlab.com:example/site.git")).Body.String(),
		"The administrator has not added gitlab.com to Source control.")

	wantRedirect(t, alice.post(deploymentsOfAlice+"/edit", repositoryFields(gitHubAddress)), deploymentsOfAlice+"?notice=repository-saved")
	wantRedirect(t, alice.post("/user/domains/shop.example.org/deployments/edit", repositoryFields(gitHubAddress)), "/user/domains/shop.example.org/deployments?notice=repository-saved")
	release := panel.holdDeployments(rootapi.DeployResult{EndedWell: true, Commit: testCommit})
	wantRedirect(t, alice.post(deploymentsOfAlice+"/deploy", nil), deploymentsOfAlice+"?notice=deployment-started")
	busy := alice.post("/user/domains/shop.example.org/deployments/deploy", nil)
	wantStatus(t, busy, http.StatusServiceUnavailable)
	if busy.Header().Get("Retry-After") != "10" {
		t.Errorf("Retry-After is %q, want 10", busy.Header().Get("Retry-After"))
	}
	wantAll(t, busy.Body.String(), "Another backup, restore or deployment is running. Try again in a moment.")
	release()
	panel.deployments.Wait()

	before := panel.state()
	for _, path := range []string{"/user/domains/shop.example.org/deployments/1", "/user/domains/shop.example.org/deployments/01", deploymentsOfAlice + "/2"} {
		wantStatus(t, alice.get(path), http.StatusForbidden)
	}
	wantStatus(t, alice.post("/user/domains/shop.example.org/deployments/1/again", nil), http.StatusForbidden)
	wantStatus(t, panel.visitorAs("bobby").get(deploymentsOfAlice), http.StatusForbidden)
	wantStatus(t, panel.visitorAs("bobby").post(deploymentsOfAlice+"/deploy", nil), http.StatusForbidden)
	tooLong := alice.post(deploymentsOfAlice+"/script", url.Values{"script": {string(make([]byte, deployrules.MaxScriptBytes+1))}})
	wantStatus(t, tooLong, statusRefusedForm)
	if panel.state() != before {
		t.Error("a refused request changed what is stored")
	}
}
