package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/api"
	"serverpanel/internal/passwords"
	"serverpanel/internal/settings"
)

// waitForMailTo waits until the stand-in root service took a message to an address, and returns
// the last one.
func (panel *testPanel) waitForMailTo(address string) string {
	panel.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var last string
		for _, mailed := range panel.rootService.mailSent() {
			if strings.HasPrefix(mailed, address+"|") {
				last = mailed
			}
		}
		if last != "" {
			return last
		}
		time.Sleep(5 * time.Millisecond)
	}
	panel.t.Fatalf("nothing was mailed to %s; mailed: %q", address, panel.rootService.mailSent())
	return ""
}

// resetPathIn returns the path of the link in a mailed message.
func resetPathIn(t *testing.T, mailed string) string {
	t.Helper()
	const linkStart = "https://" + panelHostname + "/reset-password/"
	_, afterStart, found := strings.Cut(mailed, linkStart)
	if !found {
		t.Fatalf("the mail holds no link: %q", mailed)
	}
	token, _, _ := strings.Cut(afterStart, "\n")
	return "/reset-password/" + token
}

func typedNewPassword(password string) url.Values {
	return url.Values{"password": {password}, "repeat_password": {password}}
}

// Rule: the whole way of a lost password, from the link on the sign-in page to signing in with the
// new password; the account's sessions end, the link works once, and Activity says who did it.
func TestALostPasswordIsResetThroughTheMailedLink(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	stranger := panel.newVisitor()
	alice := panel.visitorAs("alice")

	signInPage := stranger.get("/sign-in").Body.String()
	wantAll(t, signInPage, `<a href="/forgot-password">Forgot your password?</a>`)
	form := stranger.get("/forgot-password")
	wantStatus(t, form, http.StatusOK)
	wantInOrder(t, form.Body.String(), "Forgot your password?", `name="username"`, "Send the link</span>", `href="/sign-in">Back to sign in</a>`)

	answer := stranger.post("/forgot-password", url.Values{"username": {"alice"}})
	wantStatus(t, answer, http.StatusOK)
	wantAll(t, answer.Body.String(), api.MessageLinkSent, `href="/sign-in">Back to sign in</a>`)
	mailed := panel.waitForMailTo("alice@example.com")
	if !strings.Contains(mailed, "|Choose a new password|") {
		t.Errorf("mailed %q, want the subject of a link", mailed)
	}
	resetPath := resetPathIn(t, mailed)

	page := stranger.get(resetPath)
	wantStatus(t, page, http.StatusOK)
	wantInOrder(t, page.Body.String(), "Choose a new password", `action="`+resetPath+`"`, "New password", "Repeat new password", "Save</span>")

	refused := stranger.post(resetPath, url.Values{"password": {"a new long password"}, "repeat_password": {"another one"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("repeat_password"))

	wantRedirect(t, stranger.post(resetPath, typedNewPassword("a new long password")), "/sign-in?notice=password-reset")
	wantAll(t, stranger.get("/sign-in?notice=password-reset").Body.String(), "Password saved", "Sign in with the new password.")
	if alice.signedInAs() != "" {
		t.Error("alice's session still counts after the reset")
	}
	wantRedirect(t, panel.newVisitor().post("/sign-in", url.Values{"username": {"alice"}, "password": {"a new long password"}}), "/")
	used := stranger.get(resetPath)
	wantStatus(t, used, http.StatusNotFound)
	wantAll(t, used.Body.String(), "This link does not work any more.", `href="/sign-in">Sign in</a>`)
	wantStatus(t, stranger.post(resetPath, typedNewPassword("yet another password")), http.StatusNotFound)

	logged := panel.logged()
	if last := logged[len(logged)-1]; last != did("Reset password by e-mail", "alice", "alice") {
		t.Errorf("the last Activity entry is %+v, want the reset by alice", last)
	}
}

// Rule: the answer is the same page whatever the username, and it comes while the mail server
// still has the mail of an earlier request.
func TestTheAnswerToForgotPasswordIsTheSameForEveryUsername(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	held := make(chan struct{})
	panel.rootService.lock.Lock()
	panel.rootService.whileMailIsSent = func() { <-held }
	panel.rootService.lock.Unlock()
	defer close(held)
	stranger := panel.newVisitor()

	var answers []string
	for _, username := range []string{"alice", "nobody", "Alice'--", "", strings.Repeat("a", 300)} {
		started := time.Now()
		answer := stranger.post("/forgot-password", url.Values{"username": {username}})
		if waited := time.Since(started); waited > 2*time.Second {
			t.Errorf("the answer for %q took %v", username, waited)
		}
		wantStatus(t, answer, http.StatusOK)
		answers = append(answers, answer.Body.String())
	}
	for position, answer := range answers[1:] {
		if answer != answers[0] {
			t.Errorf("answer %d differs from the first:\n%s\nwant\n%s", position+1, answer, answers[0])
		}
	}
}

// Rule: while "Automatic lost password recovery" is off, all four routes are not there and the
// sign-in page has no link.
func TestLostPasswordIsGoneWhileTheSettingIsOff(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	stranger := panel.newVisitor()
	stranger.post("/forgot-password", url.Values{"username": {"alice"}})
	resetPath := resetPathIn(t, panel.waitForMailTo("alice@example.com"))

	panel.setServerSettings(map[settings.Key]string{})

	wantNone(t, stranger.get("/sign-in").Body.String(), "Forgot your password?")
	wantStatus(t, stranger.get("/forgot-password"), http.StatusNotFound)
	wantStatus(t, stranger.post("/forgot-password", url.Values{"username": {"alice"}}), http.StatusNotFound)
	wantStatus(t, stranger.get(resetPath), http.StatusNotFound)
	wantStatus(t, stranger.post(resetPath, typedNewPassword("a new long password")), http.StatusNotFound)
	if passwords.Verify(panel.account("alice").PasswordHash, "a new long password") {
		t.Error("the link set a password while the setting is off")
	}
}

// Rule: two-step sign-in is untouched by a reset: the next sign-in still asks for the code.
func TestAResetPasswordStillAsksForTheSecondStep(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	panel.turnOnTwoStep(clock, "alice")
	stranger := panel.newVisitor()
	stranger.post("/forgot-password", url.Values{"username": {"alice"}})
	resetPath := resetPathIn(t, panel.waitForMailTo("alice@example.com"))

	wantRedirect(t, stranger.post(resetPath, typedNewPassword("a new long password")), "/sign-in?notice=password-reset")

	wantRedirect(t, stranger.post("/sign-in", url.Values{"username": {"alice"}, "password": {"a new long password"}}), "/sign-in/code")
	if !panel.hasTwoStepOn("alice") {
		t.Error("the reset turned two-step sign-in off")
	}
}

// Rule: the four routes without a session refuse a post from another site, as the sign-in form does.
func TestLostPasswordRefusesAPostFromAnotherSite(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	request := formRequest("/forgot-password", url.Values{"username": {"alice"}})
	request.Header.Set("Origin", "https://evil.example")
	wantStatus(t, panel.newVisitor().send(request), http.StatusForbidden)
}
