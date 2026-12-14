package web

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/settings"
)

const (
	loopbackAddress = "127.0.0.1"
	publicAddress   = "203.0.113.5"
)

// arrivingAt returns the request as it comes in on a connection to this address of the server.
func arrivingAt(request *http.Request, address string) *http.Request {
	local := &net.TCPAddr{IP: net.ParseIP(address), Port: 2222}
	return request.WithContext(context.WithValue(request.Context(), http.LocalAddrContextKey, net.Addr(local)))
}

// getAs asks for a path under a name, on a connection that arrived at an address of the server;
// no address means the test says nothing about the connection.
func (visitor *visitor) getAs(host, arrivedAt, path string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Host = host
	if arrivedAt != "" {
		request = arrivingAt(request, arrivedAt)
	}
	return visitor.send(request)
}

// wantMisdirected checks the answer of the host rule: 421, one plain line and no cookie.
func wantMisdirected(t *testing.T, answer *httptest.ResponseRecorder, what string) {
	t.Helper()
	if answer.Code != http.StatusMisdirectedRequest {
		t.Errorf("%s: status %d, want 421", what, answer.Code)
		return
	}
	body := answer.Body.String()
	if !strings.HasPrefix(answer.Header().Get("Content-Type"), "text/plain") || strings.Count(body, "\n") != 1 || !strings.HasSuffix(body, "\n") {
		t.Errorf("%s: the answer is %q as %q, want one plain line", what, body, answer.Header().Get("Content-Type"))
	}
	if cookies := answer.Header().Values("Set-Cookie"); len(cookies) != 0 {
		t.Errorf("%s: the answer sets the cookies %v", what, cookies)
	}
}

func TestHostRule(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()

	tests := []struct {
		host      string
		arrivedAt string
		answered  bool
	}{
		{"example.com", publicAddress, true},
		{"example.com:2222", publicAddress, true},
		{"example.com:443", publicAddress, true},
		{"EXAMPLE.Com:2222", publicAddress, true},
		{"example.com", loopbackAddress, true},
		{"example.com", "", true},

		{"evil.example", publicAddress, false},
		{"evil.example", loopbackAddress, false},
		{"example.com.evil.example", publicAddress, false},
		{"sub.example.com", publicAddress, false},
		{"example.com.", publicAddress, false},
		{"xexample.com", publicAddress, false},
		{"203.0.113.5:2222", publicAddress, false},
		{"", publicAddress, false},
		{":2222", publicAddress, false},

		{"localhost", loopbackAddress, true},
		{"localhost:2222", loopbackAddress, true},
		{"LocalHost:2222", loopbackAddress, true},
		{"127.0.0.1:2222", loopbackAddress, true},
		{"127.0.0.1", "127.0.0.53", true},
		{"[::1]:2222", "::1", true},
		{"[::1]", "::1", true},
		{"localhost:2222", "::ffff:127.0.0.1", true},

		{"localhost:2222", publicAddress, false},
		{"127.0.0.1:2222", publicAddress, false},
		{"[::1]:2222", publicAddress, false},
		{"[::1]:2222", "2001:db8::5", false},
		{"localhost:2222", "", false},
		{"localhost.evil.example", loopbackAddress, false},
		{"127.0.0.2", loopbackAddress, false},
		{"::1", "::1", false},
	}
	for _, test := range tests {
		what := "Host " + test.host + " on a connection to " + test.arrivedAt
		for _, path := range []string{"/sign-in", "/static/panel.css"} {
			answer := panel.newVisitor().getAs(test.host, test.arrivedAt, path)
			if test.answered {
				if answer.Code != http.StatusOK {
					t.Errorf("%s: %s got status %d, want 200", what, path, answer.Code)
				}
				continue
			}
			wantMisdirected(t, answer, what+", "+path)
		}
	}
}

func TestNameAsked(t *testing.T) {
	tests := map[string]string{
		"panel.example.com":      "panel.example.com",
		"panel.example.com:2222": "panel.example.com",
		"PANEL.Example.COM:2222": "panel.example.com",
		"[::1]:2222":             "[::1]",
		"[::1]":                  "[::1]",
		"127.0.0.1:2222":         "127.0.0.1",
		// The Kelvin sign is a letter that Unicode lower-cases to "k"; it stays what it is.
		"\u212A.example.com": "\u212A.example.com",
		"":                   "",
	}
	for host, want := range tests {
		if got := settings.NameAsked(host); got != want {
			t.Errorf("settings.NameAsked(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestForeignHostActsOnNoCookieOrForm(t *testing.T) {
	t.Parallel()
	panel := newTestPanel(t)
	panel.addBoss()
	visitor := panel.newVisitor()
	visitor.signIn("boss")

	signOut := formRequest("/sign-out", nil)
	signOut.Host = "evil.example:2222"
	wantMisdirected(t, visitor.send(signOut), "a sign-out under another name")
	if visitor.signedInAs() != "boss" {
		t.Error("a POST under another name signed boss out")
	}
	wantMisdirected(t, visitor.getAs("evil.example:2222", publicAddress, "/admin"), "a page under another name")

	stranger := panel.newVisitor()
	signIn := formRequest("/sign-in", url.Values{"username": {"boss"}, "password": {passwordOf("boss")}})
	signIn.Host = "evil.example:2222"
	wantMisdirected(t, stranger.send(signIn), "a sign-in under another name")
	if stranger.cookie != nil {
		t.Error("a sign-in under another name got a session")
	}
}

func TestWithoutAHostnameOnlyTheLoopbackNamesAnswer(t *testing.T) {
	t.Parallel()
	panel := newTestPanelNamed(t, t.TempDir(), "")
	visitor := panel.newVisitor()

	wantMisdirected(t, visitor.getAs("example.com", publicAddress, "/first-run"), "a name before any hostname is set")
	wantMisdirected(t, visitor.getAs("203.0.113.5:2222", publicAddress, "/first-run"), "the server's address before any hostname is set")
	wantMisdirected(t, visitor.getAs("", publicAddress, "/first-run"), "no name before any hostname is set")
	wantStatus(t, visitor.getAs("127.0.0.1:2222", loopbackAddress, "/first-run"), http.StatusOK)
	wantStatus(t, visitor.getAs("localhost:2222", loopbackAddress, "/first-run"), http.StatusOK)
}

// signInUnder signs an account in with a request that asks for the panel by this name.
func (visitor *visitor) signInUnder(host, username string) {
	visitor.panel.t.Helper()
	request := formRequest("/sign-in", url.Values{"username": {username}, "password": {passwordOf(username)}})
	request.Host = host
	wantRedirect(visitor.panel.t, visitor.send(request), "/")
}

func TestHostnameSavedOnThePageKeepsTheOldNameUntilAnAdminSignsInUnderTheNewOne(t *testing.T) {
	t.Parallel()
	const oldName, newName = "example.com", "new.example.com"
	panel := newTestPanel(t)
	hostco := panel.addHostco(panel.addBoss())
	boss := panel.newVisitor()
	boss.signIn("boss")
	wantMisdirected(t, boss.getAs(newName, publicAddress, "/sign-in"), "the new name before it is saved")

	saved := boss.post("/admin/settings/server", serverCardFields(newName))
	wantRedirect(t, saved, "/admin/settings?notice=settings-saved")
	// The save's redirect leads to the page under the old name, which says what is going on.
	afterSave := boss.getAs(oldName, publicAddress, saved.Header().Get("Location"))
	wantStatus(t, afterSave, http.StatusOK)
	wantAll(t, afterSave.Body.String(), "Settings saved", "The new hostname is not confirmed yet",
		"The panel answers under "+oldName+" and under "+newName+".", `href="https://`+newName+`:2222/sign-in"`)
	if kept := panel.certificates.keptFor; len(kept) != 1 || !slices.Equal(kept[0], []string{newName, oldName}) {
		t.Errorf("the certificate was kept for %v, want once for the new and the old name", kept)
	}

	bothAnswer := func(when string) {
		t.Helper()
		if answer := boss.getAs(oldName, publicAddress, "/admin"); answer.Code != http.StatusOK {
			t.Fatalf("%s: the old name answers %d to the admin's session, want 200", when, answer.Code)
		}
		if answer := panel.newVisitor().getAs(newName, publicAddress, "/sign-in"); answer.Code != http.StatusOK {
			t.Fatalf("%s: the new name answers %d, want 200", when, answer.Code)
		}
	}
	bothAnswer("after the save")

	panel.newVisitor().signInUnder(newName, hostco.Username)
	bothAnswer("after a reseller signed in under the new name")

	panel.newVisitor().signInUnder(oldName, "boss")
	bothAnswer("after an admin signed in under the old name")

	wrongPassword := formRequest("/sign-in", url.Values{"username": {"boss"}, "password": {"not the password of boss"}})
	wrongPassword.Host = newName
	wantStatus(t, panel.newVisitor().send(wrongPassword), statusRefusedForm)
	bothAnswer("after a failed sign-in of an admin under the new name")

	underNewName := panel.newVisitor()
	underNewName.signInUnder(newName+":2222", "boss")
	wantMisdirected(t, boss.getAs(oldName, publicAddress, "/admin"), "the old name after an admin signed in under the new one")
	wantMisdirected(t, panel.newVisitor().getAs(oldName, publicAddress, "/static/panel.css"), "a static file under the old name")
	if answer := underNewName.getAs(newName, publicAddress, "/admin"); answer.Code != http.StatusOK {
		t.Errorf("the new name answers %d to the admin who signed in under it, want 200", answer.Code)
	}

	confirmed := underNewName.getAs(newName, publicAddress, "/admin/settings")
	wantNone(t, confirmed.Body.String(), "not confirmed", oldName+" and under")

	empty := formRequest("/admin/settings/server", serverCardFields(""))
	empty.Host = newName
	refused := underNewName.send(empty)
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("hostname"), "Give a hostname.")
	if answer := underNewName.getAs(newName, publicAddress, "/admin"); answer.Code != http.StatusOK {
		t.Errorf("after the refused empty hostname the new name answers %d, want 200", answer.Code)
	}
}

// The loopback names are told from the connection the request really came in on, so this test
// goes over a real one: the test server listens on 127.0.0.1.
func TestLoopbackNamesOverARealConnection(t *testing.T) {
	t.Parallel()
	panel := newTestPanelNamed(t, t.TempDir(), "")
	server := httptest.NewTLSServer(panel.handler)
	defer server.Close()

	for host, wantStatus := range map[string]int{
		"":                 http.StatusOK, // the address the client dialled: 127.0.0.1 and the port
		"localhost":        http.StatusOK,
		"localhost:1":      http.StatusOK,
		"evil.example":     http.StatusMisdirectedRequest,
		"example.com:2222": http.StatusMisdirectedRequest,
	} {
		request, err := http.NewRequest(http.MethodGet, server.URL+"/first-run", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Host = host
		answer, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		answer.Body.Close()
		if answer.StatusCode != wantStatus {
			t.Errorf("Host %q: status %d, want %d", host, answer.StatusCode, wantStatus)
		}
	}
}
