package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestEveryAnswerCarriesTheHeaders(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	boss := panel.newVisitor()
	boss.signIn("boss")
	stranger := panel.newVisitor()

	underAnotherName := httptest.NewRequest(http.MethodGet, "/sign-in", nil)
	underAnotherName.Host = "evil.example"
	staticUnderAnotherName := httptest.NewRequest(http.MethodGet, "/static/panel.css", nil)
	staticUnderAnotherName.Host = "evil.example"
	fromAnotherSite := formRequest("/sign-in", nil)
	fromAnotherSite.Header.Set("Origin", "https://evil.example")
	tooLarge := formRequest("/sign-in", url.Values{"username": {strings.Repeat("a", maxBodyBytes)}})

	tests := []struct {
		name     string
		answer   *httptest.ResponseRecorder
		status   int
		isStatic bool
	}{
		{"a page", stranger.get("/sign-in"), http.StatusOK, false},
		{"a page of a level", boss.get("/admin"), http.StatusOK, false},
		{"a redirect", stranger.get("/admin"), http.StatusSeeOther, false},
		{"a refused form", stranger.post("/sign-in", url.Values{"username": {"boss"}, "password": {"wrong"}}), statusRefusedForm, false},
		{"no such page", stranger.get("/no-such-page"), http.StatusNotFound, false},
		{"a GET to a POST route", stranger.get("/sign-out"), http.StatusMethodNotAllowed, false},
		{"another name", stranger.send(underAnotherName), http.StatusMisdirectedRequest, false},
		{"another site", stranger.send(fromAnotherSite), http.StatusForbidden, false},
		{"too large a body", stranger.send(tooLarge), http.StatusRequestEntityTooLarge, false},
		{"a static file", stranger.get("/static/panel.css"), http.StatusOK, true},
		{"no such static file", stranger.get("/static/no-such-file.css"), http.StatusNotFound, true},
		{"a static file under another name", stranger.send(staticUnderAnotherName), http.StatusMisdirectedRequest, true},
	}
	for _, test := range tests {
		wantStatus(t, test.answer, test.status)
		header := test.answer.Header()
		wanted := map[string]string{
			"Content-Security-Policy":      "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
			"Permissions-Policy":           "accelerometer=(), camera=(), geolocation=(), gyroscope=(), magnetometer=(), microphone=(), payment=(), usb=()",
			"X-Content-Type-Options":       "nosniff",
			"Referrer-Policy":              "same-origin",
			"Cross-Origin-Opener-Policy":   "same-origin",
			"Cross-Origin-Resource-Policy": "same-origin",
			// It would bind every port of the hostname, and what Apache answers there is not the panel's to say.
			"Strict-Transport-Security": "",
			"Cache-Control":             "no-store",
		}
		if test.isStatic {
			wanted["Cache-Control"] = ""
		}
		for name, want := range wanted {
			if got := strings.Join(header.Values(name), ", "); got != want {
				t.Errorf("%s: %s is %q, want %q", test.name, name, got, want)
			}
		}
	}
}

func TestSignOutClearsTheSessionCookie(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")

	cookies := visitor.post("/sign-out", nil).Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("signing out set %d cookies, want one", len(cookies))
	}
	cleared := cookies[0]
	// A browser takes a "__Host-" cookie, also one that only clears, with Secure and Path=/ and without Domain.
	if cleared.Name != "__Host-panel_session" || cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Errorf("the cookie is %q, want __Host-panel_session cleared", cleared.String())
	}
	if !cleared.Secure || !cleared.HttpOnly || cleared.SameSite != http.SameSiteLaxMode || cleared.Path != "/" || cleared.Domain != "" {
		t.Errorf("the cookie is %q, want Secure, HttpOnly, SameSite=Lax, Path=/ and no Domain", cleared.String())
	}
}

func TestPagesHoldNoInlineScriptOrStyle(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addHostco(panel.addBoss())
	boss := panel.newVisitor()
	boss.signIn("boss")

	// The two-step page with the key of a setup on it.
	wantRedirect(t, boss.post("/user/two-step/start", nil), "/user/two-step")

	// The Content-Security-Policy lets none of these work, so a page must not need them.
	for _, path := range []string{"/sign-in", "/admin", "/admin/resellers", "/admin/resellers/hostco", "/admin/ips", "/reseller/users", "/reseller/ips", "/user", "/user/password", "/user/two-step"} {
		answer := boss.get(path)
		wantStatus(t, answer, http.StatusOK)
		html := answer.Body.String()
		wantNone(t, html, " style=", "<style", " onclick=", "javascript:", "http://", "https://", "data:")
		for _, script := range strings.Split(html, "<script")[1:] {
			if !strings.HasPrefix(script, ` src="/static/`) || !strings.Contains(script, "></script>") {
				t.Errorf("%s holds a script that is not a file of the panel: <script%.60s", path, script)
			}
		}
	}
}
