package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/api"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// tokenShown finds the token in the answer to Create token.
var tokenShown = regexp.MustCompile(`<code class="panel-key">(spt_[0-9a-f]{64})</code>`)

// createToken makes a token through the form and returns it as the answer shows it.
func (visitor *visitor) createToken(name, can string, username string) string {
	visitor.panel.t.Helper()
	answer := visitor.post("/admin/api-tokens/create", tokenFields(name, can, passwordOf(username)))
	wantStatus(visitor.panel.t, answer, http.StatusOK)
	shown := tokenShown.FindStringSubmatch(answer.Body.String())
	if shown == nil {
		visitor.panel.t.Fatalf("the answer to Create token shows no token:\n%s", answer.Body)
	}
	return shown[1]
}

func (panel *testPanel) tokensOf(username string) []apitokens.Token {
	panel.t.Helper()
	tokens, err := panel.tokens.Tokens(context.Background(), panel.account(username))
	if err != nil {
		panel.t.Fatal(err)
	}
	return tokens
}

// withToken asks the panel's API as a script does: with the token and without a cookie.
func (panel *testPanel) withToken(method, path, token string) *httptest.ResponseRecorder {
	return panel.withTokenSending(method, path, token, "")
}

// withTokenSending is withToken with a JSON body; an empty one sends none.
func (panel *testPanel) withTokenSending(method, path, token, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	answer := httptest.NewRecorder()
	panel.handler.ServeHTTP(answer, request)
	return answer
}

func TestCreateTokenShowsTheTokenOnce(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	boss := panel.visitorAs("boss")

	empty := boss.get("/admin/api-tokens")
	wantStatus(t, empty, http.StatusOK)
	wantAll(t, empty.Body.String(), `id="page-title">API tokens</h1>`,
		"A token lets a script do what you can do in the panel, limited to what you pick here.", `href="/admin/api-tokens/create"`, "Create token</span>")

	form := boss.get("/admin/api-tokens/create")
	wantStatus(t, form, http.StatusOK)
	wantInOrder(t, form.Body.String(), `id="page-title">Create token</h1>`, `method="post" action="/admin/api-tokens/create"`,
		`name="name"`, "Up to 64 characters.",
		`<select id="field-can" name="can">`, `<option value="read">Read everything</option><option value="everything">Everything</option><option value="deploy">Deploy one site only</option>`,
		`<select id="field-domain" name="domain"`, "The one site a token that deploys one site only may deploy.",
		`<select id="field-lasts" name="lasts">`,
		`<option value="30">After 30 days</option><option value="90" selected>After 90 days</option><option value="365">After 365 days</option><option value="never">Never</option>`,
		`type="password"`, `name="current_password"`, `autocomplete="current-password"`, "Create token</span>", `href="/admin/api-tokens"`)

	created := boss.post("/admin/api-tokens/create", tokenFields("Deploy <b>from</b> CI", "read", passwordOf("boss")))
	wantStatus(t, created, http.StatusOK)
	shown := tokenShown.FindStringSubmatch(created.Body.String())
	if shown == nil {
		t.Fatalf("the answer shows no token:\n%s", created.Body)
	}
	token := shown[1]
	wantAll(t, created.Body.String(), `id="page-title">Token created</h1>`, "It is shown only now", `href="/admin/api-tokens"`, "Done</span>")
	wantNone(t, created.Body.String(), passwordOf("boss"))

	// Rule: the token is stored as its SHA-256 and no later page shows it.
	if stored := panel.rowsOf("api_tokens"); strings.Contains(stored, token) || strings.Contains(stored, strings.TrimPrefix(token, "spt_")) {
		t.Error("the database holds the token itself")
	}
	list := boss.get("/admin/api-tokens").Body.String()
	wantNone(t, list, token, token[:12], "<b>from</b>")
	id := strconv.FormatInt(panel.tokensOf("boss")[0].ID, 10)
	wantAll(t, list, `data-label="Name">Deploy &lt;b&gt;from&lt;/b&gt; CI</td>`, `data-label="Can">Read everything</td>`,
		`data-label="Created">`+clock.Now().In(time.Local).Format("2 January 2006")+`</td>`, `data-label="Last used">Never</td>`,
		`data-label="Expires">`+clock.Now().Add(90*24*time.Hour).In(time.Local).Format("2 January 2006")+`</td>`,
		`<form method="post" action="/admin/api-tokens/revoke">`, `<input type="hidden" name="token" value="`+id+`">`, "Revoke")
	wantNone(t, boss.get("/admin/api-tokens/create").Body.String(), token)

	// The token works at once, and using it shows on the list.
	clock.advance(2 * time.Minute)
	wantStatus(t, panel.withToken(http.MethodGet, "/api/v1/admin/users", token), http.StatusOK)
	wantAll(t, boss.get("/admin/api-tokens").Body.String(), `data-label="Last used">`+momentText(clock.Now())+`</td>`)

	// Past its end the list says so in place of the date.
	clock.advance(91 * 24 * time.Hour)
	boss = panel.visitorAs("boss")
	wantAll(t, boss.get("/admin/api-tokens").Body.String(), `data-label="Expires">`+statusLabel("pf-m-red", "Expired")+`</td>`)
	wantStatus(t, panel.withToken(http.MethodGet, "/api/v1/admin/users", token), http.StatusUnauthorized)
}

func TestCreateTokenAsksForTheCurrentPassword(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	before := panel.state()

	wantEachRefused(t, panel, boss, "/admin/api-tokens/create", []wrongField{
		{"a wrong password", tokenFields("Deploy", "read", "not the password"), "current_password"},
		{"no password", tokenFields("Deploy", "read", ""), "current_password"},
		{"no name", tokenFields("", "read", passwordOf("boss")), "name"},
		{"a name of 65 characters", tokenFields(strings.Repeat("n", 65), "read", passwordOf("boss")), "name"},
		{"a scope that is none", tokenFields("Deploy", "admin", passwordOf("boss")), "can"},
		{"an end that is none", with(tokenFields("Deploy", "read", passwordOf("boss")), "lasts", "7"), "lasts"},
		{"a deploy token without a domain", tokenFields("Deploy", "deploy", passwordOf("boss")), "domain"},
		{"a deploy token of no domain", with(tokenFields("Deploy", "deploy", passwordOf("boss")), "domain", "nowhere.example"), "domain"},
	})
	refused := boss.post("/admin/api-tokens/create", with(tokenFields(markup, "everything", "not the password"), "lasts", "365")).Body.String()
	wantAll(t, refused, markupEscaped, "This is not your current password.", `<option value="everything" selected>`, `<option value="365" selected>`)
	wantNone(t, refused, markup, "not the password", "spt_")

	if panel.state() != before {
		t.Error("a refused form changed what is stored")
	}
}

// Rule: the password check shares the brake of the account: after as many wrong passwords as
// the setting allows, the right one is refused too, with 429.
func TestCreateTokenSharesTheBrakeOfTheAccount(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.setServerSettings(map[settings.Key]string{settings.FailedSignInsBeforeBlock: "3"})
	boss := panel.visitorAs("boss")
	for range 3 {
		wantStatus(t, boss.post("/admin/api-tokens/create", tokenFields("Deploy", "read", "not the password")), statusRefusedForm)
	}
	blocked := boss.post("/admin/api-tokens/create", tokenFields("Deploy", "read", passwordOf("boss")))
	wantStatus(t, blocked, http.StatusTooManyRequests)
	wantAll(t, blocked.Body.String(), api.MessageAccountBlocked, `value="Deploy"`)
	wantNone(t, blocked.Body.String(), "spt_", passwordOf("boss"))
	if len(panel.tokensOf("boss")) != 0 {
		t.Error("a blocked form made a token")
	}
	wantLogged(t, panel, "refused token forms")
}

func TestAnAdminHasAtMostTwentyTokens(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss, second := panel.visitorAs("boss"), panel.visitorAs("second")
	for number := 1; number <= apitokens.MaxPerOwner; number++ {
		boss.createToken(fmt.Sprintf("Script %02d", number), "read", "boss")
	}
	full := boss.post("/admin/api-tokens/create", tokenFields("One too many", "read", passwordOf("boss")))
	wantStatus(t, full, statusRefusedForm)
	wantAll(t, full.Body.String(), "20 tokens", `value="One too many"`)
	if count := len(panel.tokensOf("boss")); count != apitokens.MaxPerOwner {
		t.Fatalf("boss has %d tokens", count)
	}
	// The count is each admin's own, and a revoked token no longer counts.
	second.createToken("Backup", "read", "second")
	wantRedirect(t, boss.post("/admin/api-tokens/revoke", url.Values{"token": {strconv.FormatInt(panel.tokensOf("boss")[0].ID, 10)}}), "/admin/api-tokens?notice=token-revoked")
	boss.createToken("Fits again", "read", "boss")
}

// Rule: an admin sees and revokes its own tokens only; the id of another admin's token gets
// the refusal an id of no token gets.
func TestTokensAreTheirOwnersOnly(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss, second := panel.visitorAs("boss"), panel.visitorAs("second")
	token := boss.createToken("Deploy from CI", "everything", "boss")
	id := strconv.FormatInt(panel.tokensOf("boss")[0].ID, 10)

	wantNone(t, second.get("/admin/api-tokens").Body.String(), "Deploy from CI", `name="token"`)
	before := panel.state()
	for _, named := range []string{id, "", "0", "-" + id, "+" + id, " " + id, id + "0", "1e0", "9223372036854775808", markup} {
		wantStatus(t, second.post("/admin/api-tokens/revoke", url.Values{"token": {named}}), http.StatusForbidden)
	}
	wantStatus(t, boss.post("/admin/api-tokens/revoke", url.Values{"token": {"99"}}), http.StatusForbidden)
	if panel.state() != before {
		t.Fatal("a refused revoke changed what is stored")
	}
	wantStatus(t, panel.withToken(http.MethodGet, "/api/v1/admin/users", token), http.StatusOK)

	wantRedirect(t, boss.post("/admin/api-tokens/revoke", url.Values{"token": {id}}), "/admin/api-tokens?notice=token-revoked")
	revoked := boss.get("/admin/api-tokens?notice=token-revoked").Body.String()
	wantAll(t, revoked, "Token revoked")
	wantNone(t, revoked, "Deploy from CI")
	wantStatus(t, panel.withToken(http.MethodGet, "/api/v1/admin/users", token), http.StatusUnauthorized)
	wantStatus(t, boss.post("/admin/api-tokens/revoke", url.Values{"token": {id}}), http.StatusForbidden)
}

// The API as the panel serves it: under the host rule, by the token alone.
// suspendBody is the body that suspends an account through the API.
const suspendBody = `{"suspended":true}`

func TestAPIBehindThePanel(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	token := boss.createToken("Deploy from CI", "everything", "boss")
	readOnly := boss.createToken("Monitoring", "read", "boss")

	listed := panel.withToken(http.MethodGet, "/api/v1/admin/users", token)
	wantStatus(t, listed, http.StatusOK)
	wantAll(t, listed.Body.String(), `"username":"alice"`, `"username":"carol"`)
	if contentType := listed.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Errorf("the API answers as %q", contentType)
	}

	// Rule: cookies are not looked at under /api/: a session without a token is nobody.
	withCookie := boss.get("/api/v1/admin/users")
	wantStatus(t, withCookie, http.StatusUnauthorized)
	if withCookie.Header().Get("WWW-Authenticate") != "Bearer" || !strings.Contains(withCookie.Body.String(), `{"error":"`) {
		t.Errorf("a cookie alone: %q with the header %q", withCookie.Body, withCookie.Header().Get("WWW-Authenticate"))
	}
	wantStatus(t, boss.post("/api/v1/admin/users/alice/sessions", nil), http.StatusUnauthorized)
	if panel.account("alice").Suspended {
		t.Fatal("a session cookie suspended an account through the API")
	}

	// The host rule stands before the API as before every page.
	underOtherName := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	underOtherName.Host = "evil.example"
	underOtherName.Header.Set("Authorization", "Bearer "+token)
	answer := httptest.NewRecorder()
	panel.handler.ServeHTTP(answer, arrivingAt(underOtherName, publicAddress))
	wantMisdirected(t, answer, "the API under a name that is not the panel's")

	wantStatus(t, panel.withTokenSending(http.MethodPatch, "/api/v1/admin/users/alice", readOnly, suspendBody), http.StatusForbidden)
	count := len(panel.logged())
	wantStatus(t, panel.withTokenSending(http.MethodPatch, "/api/v1/admin/users/alice", token, suspendBody), http.StatusOK)
	if !panel.account("alice").Suspended {
		t.Fatal("the token did not suspend alice")
	}
	wantLoggedNext(t, panel, count, "a suspend through the API", did("Suspend user alice", "alice", "boss (token Deploy from CI)"))
	wantAll(t, boss.get("/admin/activity").Body.String(), `data-label="Started by">boss (token Deploy from CI)</td>`)

	// Rule: a token is a credential of its own, which a new password does not end.
	const newPassword = "another long password"
	changed := boss.post("/user/password", url.Values{"current_password": {passwordOf("boss")}, "password": {newPassword}, "repeat_password": {newPassword}})
	if changed.Code >= http.StatusBadRequest {
		t.Fatalf("changing the password: status %d", changed.Code)
	}
	wantStatus(t, panel.withToken(http.MethodGet, "/api/v1/admin/admins/boss", token), http.StatusOK)
}

// Rule: Create token offers the third kind with a finished domain; the list names the domain as
// 036 draws it, and the token starts a deployment of that domain through the API, named as the
// one who started it, and reaches nothing else.
func TestADeployTokenThroughThePanel(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.addGitHub()
	wantRedirect(t, alice.post(deploymentsOfAlice+"/edit", repositoryFields(gitHubAddress)), deploymentsOfAlice+"?notice=repository-saved")
	boss := panel.visitorAs("boss")

	wantAll(t, boss.get("/admin/api-tokens/create").Body.String(), `<option value="alice.example.org">alice.example.org</option>`)
	created := boss.post("/admin/api-tokens/create", with(tokenFields("Deploy from CI", "deploy", passwordOf("boss")), "domain", "alice.example.org"))
	wantStatus(t, created, http.StatusOK)
	shown := tokenShown.FindStringSubmatch(created.Body.String())
	if shown == nil {
		t.Fatalf("the answer shows no token:\n%s", created.Body)
	}
	token := shown[1]
	wantAll(t, boss.get("/admin/api-tokens").Body.String(), `data-label="Can">Deploy alice.example.org only</td>`)

	panel.answerDeployments(rootapi.DeployResult{EndedWell: true, Commit: testCommit, Message: "From CI"})
	started := panel.withToken(http.MethodPost, "/api/v1/domains/alice.example.org/deployments", token)
	wantStatus(t, started, http.StatusAccepted)
	if body := strings.TrimSpace(started.Body.String()); body != `{"deployment":1}` {
		t.Errorf("the start answers %s", body)
	}
	panel.deployments.Wait()
	wantInOrder(t, alice.get(deploymentsOfAlice+"/1").Body.String(), "Deployment 1", "Live", "Started by boss (token Deploy from CI) at")
	wantAll(t, panel.withToken(http.MethodGet, "/api/v1/domains/alice.example.org/deployments/1", token).Body.String(),
		`"commit":"`+testCommit+`"`, `"message":"From CI"`, `"result":"ended well"`)

	wantStatus(t, panel.withToken(http.MethodGet, "/api/v1/admin/users", token), http.StatusForbidden)
	wantStatus(t, panel.withTokenSending(http.MethodPatch, "/api/v1/admin/users/alice", token, suspendBody), http.StatusForbidden)
}
