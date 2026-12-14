package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/usage"
)

const (
	deployedDomain          = "alice.example"
	otherDeployedDomain     = "shop.example"
	domainWithoutRepository = "blog.example"
	unfinishedDomain        = "coming.example"
	deployedCommit          = "a41c9e2b7be0d15c09f3aa0123456789abcdef01"
)

// deployingRootService stands in for the root service: a deployment ends well, or waits on
// release while isHolding is set.
type deployingRootService struct {
	lock      sync.Mutex
	deployed  []rootapi.DeployFields
	isHolding bool
	release   chan struct{}
}

func (fake *deployingRootService) MakeDeployKey(context.Context, rootapi.DeployKeyFields) (rootapi.DeployKey, []string, error) {
	return rootapi.DeployKey{}, nil, nil
}

func (fake *deployingRootService) Deploy(ctx context.Context, fields rootapi.DeployFields) (rootapi.DeployResult, []string, error) {
	fake.lock.Lock()
	fake.deployed = append(fake.deployed, fields)
	isHolding := fake.isHolding
	fake.lock.Unlock()
	if isHolding {
		<-fake.release
	}
	return rootapi.DeployResult{EndedWell: true, Commit: deployedCommit, Message: "<b>Fix</b> header", Output: "== fetch\n"}, nil, nil
}

func (fake *deployingRootService) deployedDomains() []string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	var domains []string
	for _, fields := range fake.deployed {
		domains = append(domains, fields.Domain+" of "+fields.Username)
	}
	return domains
}

// everyGitServer stands in for Source control with every git server added.
type everyGitServer struct{}

func (everyGitServer) IsAdded(context.Context, deployrules.Place) (bool, error) { return true, nil }

func decodeAt[T any](t *testing.T, answer *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if answer.Code != status {
		t.Fatalf("status %d, want %d: %s", answer.Code, status, answer.Body)
	}
	var body T
	decoder := json.NewDecoder(answer.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		t.Fatalf("the answer %s: %v", answer.Body, err)
	}
	return body
}

func deploymentsAddress(domain string) string {
	return "/api/v1/domains/" + domain + "/deployments"
}

// Rule: the POST starts what "Deploy now" starts, for the domain's account, answers 202 with
// the number, names the token as who started it and writes no Activity entry; the GET answers
// commit, message, started, took and result.
func TestATokenStartsADeploymentAndFollowsIt(t *testing.T) {
	fixture := newFixture(t)
	started := decodeAt[startedDeployment](t, fixture.call("POST", deploymentsAddress(deployedDomain), bearer(fixture.writeToken)), http.StatusAccepted)
	fixture.deployments.Wait()

	if started.Number != 1 {
		t.Errorf("the deployment has the number %d, want 1", started.Number)
	}
	if deployed := fixture.rootService.deployedDomains(); len(deployed) != 1 || deployed[0] != deployedDomain+" of alice" {
		t.Errorf("the root service deployed %v, want %s of alice", deployed, deployedDomain)
	}
	run, err := fixture.deployments.Numbered(context.Background(), deployedDomain, "1")
	if err != nil || run.StartedBy != "boss (token Deploy from CI)" {
		t.Errorf("the deployment was started by %q (%v), want the token as Activity names it", run.StartedBy, err)
	}
	if entries := fixture.entries(); len(entries) != 0 {
		t.Errorf("a deployment wrote to Activity: %+v", entries)
	}

	shown := decodeAt[deployment](t, fixture.call("GET", deploymentsAddress(deployedDomain)+"/1", bearer(fixture.writeToken)), http.StatusOK)
	want := deployment{Number: 1, Commit: deployedCommit, Message: "<b>Fix</b> header", Started: testNow, Took: 0, Result: "ended well"}
	if shown != want {
		t.Errorf("the deployment is %+v, want %+v", shown, want)
	}
}

// Rule: a deployment through the API is refused with 422 for an account the count marked over
// its disk space limit, and nothing is deployed.
func TestADeploymentOfAnAccountOverItsDiskLimitIsRefused(t *testing.T) {
	fixture := newFixture(t)
	fixture.overDisk["alice"] = true

	answer := fixture.call("POST", deploymentsAddress(deployedDomain), bearer(fixture.writeToken))
	wantError(t, "a deployment over the disk limit", answer, http.StatusUnprocessableEntity)
	if !strings.Contains(answer.Body.String(), usage.OverDiskLimitText) {
		t.Errorf("the answer is %s, want the sentence of the disk limit", answer.Body)
	}
	fixture.deployments.Wait()
	if deployed := fixture.rootService.deployedDomains(); len(deployed) != 0 {
		t.Errorf("the root service deployed %v for an account over its disk limit", deployed)
	}
}

// Rule: a POST route that the table of routes that add data does not name answers 500 before
// its handler runs.
func TestARouteTheTableDoesNotNameFails(t *testing.T) {
	fixture := newFixture(t)
	fixture.unnamed[startDeploymentPath] = true

	wantError(t, "a route the table does not name", fixture.call("POST", deploymentsAddress(deployedDomain), bearer(fixture.writeToken)), http.StatusInternalServerError)
	fixture.deployments.Wait()
	if deployed := fixture.rootService.deployedDomains(); len(deployed) != 0 {
		t.Errorf("the root service deployed %v through a route the table does not name", deployed)
	}
	wantError(t, "a path without a route", fixture.call("POST", "/api/v1/nothing", bearer(fixture.writeToken)), http.StatusNotFound)
}

// Rule: a deploy token reaches the two routes of exactly its domain and gets 403 on every other
// address under /api/.
func TestADeployTokenReachesItsOwnDomainAlone(t *testing.T) {
	fixture := newFixture(t)
	deploy := bearer(fixture.deployToken)
	decodeAt[startedDeployment](t, fixture.call("POST", deploymentsAddress(deployedDomain), deploy), http.StatusAccepted)
	fixture.deployments.Wait()
	decodeAt[deployment](t, fixture.call("GET", deploymentsAddress(deployedDomain)+"/1", deploy), http.StatusOK)

	for _, request := range []struct{ method, path string }{
		{"POST", deploymentsAddress(otherDeployedDomain)},
		{"GET", deploymentsAddress(otherDeployedDomain) + "/1"},
		{"POST", deploymentsAddress("ALICE.EXAMPLE")},
		{"GET", "/api/v1/accounts"},
		{"GET", "/api/v1/accounts/alice"},
		{"POST", "/api/v1/accounts/alice/suspend"},
		{"GET", "/api/v1/nothing"},
		{"DELETE", deploymentsAddress(deployedDomain)},
		{"GET", deploymentsAddress(deployedDomain)},
	} {
		wantError(t, "a deploy token at "+request.method+" "+request.path, fixture.call(request.method, request.path, deploy), http.StatusForbidden)
	}
	if fixture.isSuspended("alice") {
		t.Error("a deploy token suspended alice")
	}
	if deployed := fixture.rootService.deployedDomains(); len(deployed) != 1 {
		t.Errorf("the root service deployed %v, want the one domain of the token", deployed)
	}
}

// Rule: a token that only reads neither starts nor reads deployments.
func TestAReadTokenCannotDeploy(t *testing.T) {
	fixture := newFixture(t)
	decodeAt[startedDeployment](t, fixture.call("POST", deploymentsAddress(deployedDomain), bearer(fixture.writeToken)), http.StatusAccepted)
	fixture.deployments.Wait()

	read := bearer(fixture.readToken)
	wantError(t, "a read token starts a deployment", fixture.call("POST", deploymentsAddress(deployedDomain), read), http.StatusForbidden)
	wantError(t, "a read token reads a deployment", fixture.call("GET", deploymentsAddress(deployedDomain)+"/1", read), http.StatusForbidden)
	if deployed := fixture.rootService.deployedDomains(); len(deployed) != 1 {
		t.Errorf("the root service deployed %v, want only the deployment of the token that does everything", deployed)
	}
}

// Rule: the domain must be finished and have a repository, the number a deployment of that
// domain, and the account not kept out; anything else is 403 and starts nothing.
func TestWhatADeploymentRouteRefuses(t *testing.T) {
	fixture := newFixture(t)
	write := bearer(fixture.writeToken)
	decodeAt[startedDeployment](t, fixture.call("POST", deploymentsAddress(otherDeployedDomain), write), http.StatusAccepted)
	fixture.deployments.Wait()

	for why, request := range map[string]struct{ method, path string }{
		"a domain nobody has":          {"POST", deploymentsAddress("nowhere.example")},
		"a domain not finished":        {"POST", deploymentsAddress(unfinishedDomain)},
		"a domain without repository":  {"POST", deploymentsAddress(domainWithoutRepository)},
		"a deployment of another site": {"GET", deploymentsAddress(deployedDomain) + "/1"},
		"a number with a leading zero": {"GET", deploymentsAddress(otherDeployedDomain) + "/01"},
		"a number that is no number":   {"GET", deploymentsAddress(otherDeployedDomain) + "/x"},
		"a number of no deployment":    {"GET", deploymentsAddress(otherDeployedDomain) + "/2"},
	} {
		wantError(t, why, fixture.call(request.method, request.path, write), http.StatusForbidden)
	}

	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")
	wantError(t, "an account that is kept out", fixture.call("POST", deploymentsAddress(deployedDomain), write), http.StatusForbidden)
	wantError(t, "an account that is kept out, by its deploy token", fixture.call("POST", deploymentsAddress(deployedDomain), bearer(fixture.deployToken)), http.StatusForbidden)

	if deployed := fixture.rootService.deployedDomains(); len(deployed) != 1 {
		t.Errorf("the root service deployed %v, want only the first deployment", deployed)
	}
}

// Rule: a deploy token gets 403 while its domain's account is kept out, on the GET of its own
// deployments as on the POST, with the POST's sentence.
func TestADeployTokenOfAKeptOutAccountReadsNoDeployment(t *testing.T) {
	fixture := newFixture(t)
	deploy := bearer(fixture.deployToken)
	decodeAt[startedDeployment](t, fixture.call("POST", deploymentsAddress(deployedDomain), deploy), http.StatusAccepted)
	fixture.deployments.Wait()

	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alice'")
	answer := fixture.call("GET", deploymentsAddress(deployedDomain)+"/1", deploy)
	wantError(t, "the deploy token of a suspended account at its own deployment", answer, http.StatusForbidden)
	if !strings.Contains(answer.Body.String(), messageNoDeployment) {
		t.Errorf("the answer is %s, want the sentence %q", answer.Body, messageNoDeployment)
	}
}

// Rule: a token that does everything gets 403 too while the domain's account is kept out, on the
// GET as on the POST, with the same sentence.
func TestATokenThatDoesEverythingReadsNoDeploymentOfAKeptOutAccount(t *testing.T) {
	fixture := newFixture(t)
	everything := bearer(fixture.writeToken)
	decodeAt[startedDeployment](t, fixture.call("POST", deploymentsAddress(deployedDomain), everything), http.StatusAccepted)
	fixture.deployments.Wait()

	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'alice'")
	for _, request := range []struct{ method, address string }{
		{"GET", deploymentsAddress(deployedDomain) + "/1"},
		{"POST", deploymentsAddress(deployedDomain)},
	} {
		answer := fixture.call(request.method, request.address, everything)
		wantError(t, "a token that does everything, "+request.method+" of a suspended account's deployment", answer, http.StatusForbidden)
		if !strings.Contains(answer.Body.String(), messageNoDeployment) {
			t.Errorf("%s: the answer is %s, want the sentence %q", request.method, answer.Body, messageNoDeployment)
		}
	}
}

// Rule: while another deployment of the account runs, a start is 503 with Retry-After: 10.
func TestASecondDeploymentOfTheAccountIsBusy(t *testing.T) {
	fixture := newFixture(t)
	fixture.rootService.isHolding = true
	decodeAt[startedDeployment](t, fixture.call("POST", deploymentsAddress(deployedDomain), bearer(fixture.writeToken)), http.StatusAccepted)

	answer := fixture.call("POST", deploymentsAddress(otherDeployedDomain), bearer(fixture.writeToken))
	close(fixture.rootService.release)
	fixture.deployments.Wait()

	wantError(t, "a second deployment of alice", answer, http.StatusServiceUnavailable)
	if retry := answer.Header().Get("Retry-After"); retry != "10" {
		t.Errorf("Retry-After is %q, want 10", retry)
	}
}

// Rule: a deploy token goes with its domain and answers 401 after the name is registered again.
func TestADeployTokenIsGoneWithItsDomain(t *testing.T) {
	fixture := newFixture(t)
	fixture.exec("DELETE FROM domains WHERE name = ?", deployedDomain)
	fixture.addDomain(deployedDomain, false, true)

	wantError(t, "the deploy token of a domain registered again", fixture.call("POST", deploymentsAddress(deployedDomain), bearer(fixture.deployToken)), http.StatusUnauthorized)
	if deployed := fixture.rootService.deployedDomains(); len(deployed) != 0 {
		t.Errorf("the root service deployed %v", deployed)
	}
}
