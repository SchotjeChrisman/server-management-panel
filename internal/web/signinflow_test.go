package web

import (
	"encoding/base32"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"
	"time"

	"serverpanel/internal/api"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
)

// tlsBrowser is a browser on a real HTTPS connection to the panel: it keeps cookies as a
// browser does and follows no redirect, so the test sees every answer.
type tlsBrowser struct {
	t       *testing.T
	client  *http.Client
	address string
}

// tlsAnswer is what a tlsBrowser got back.
type tlsAnswer struct {
	status   int
	location string
	body     string
	cookies  []*http.Cookie
}

func newTLSBrowser(t *testing.T, server *httptest.Server) *tlsBrowser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := *server.Client()
	client.Jar = jar
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &tlsBrowser{t: t, client: &client, address: server.URL}
}

func (browser *tlsBrowser) get(path string) tlsAnswer {
	browser.t.Helper()
	response, err := browser.client.Get(browser.address + path)
	return browser.read(response, err)
}

func (browser *tlsBrowser) post(path string, fields url.Values) tlsAnswer {
	browser.t.Helper()
	response, err := browser.client.PostForm(browser.address+path, fields)
	return browser.read(response, err)
}

func (browser *tlsBrowser) read(response *http.Response, err error) tlsAnswer {
	browser.t.Helper()
	if err != nil {
		browser.t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		browser.t.Fatal(err)
	}
	return tlsAnswer{status: response.StatusCode, location: response.Header.Get("Location"), body: string(body), cookies: response.Cookies()}
}

func (answer tlsAnswer) wantRedirect(t *testing.T, path string) {
	t.Helper()
	if answer.status != http.StatusSeeOther || answer.location != path {
		t.Fatalf("status %d to %q, want a redirect to %q; the answer was:\n%s", answer.status, answer.location, path, answer.body)
	}
}

func (answer tlsAnswer) wantStatus(t *testing.T, status int) {
	t.Helper()
	if answer.status != status {
		t.Fatalf("status %d, want %d; the answer was:\n%s", answer.status, status, answer.body)
	}
}

var (
	keyInLink         = regexp.MustCompile(`secret=([A-Z2-7]{32})&`)
	recoveryCodeShown = regexp.MustCompile(`<code>([a-z2-7]{5}-[a-z2-7]{5})</code>`)
)

// Signing in over HTTPS as a browser does, with the clock in the test's hand: without and with
// two-step sign-in, from a trusted device, with a recovery code and with one used twice.
func TestSignInOverTLS(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	server := httptest.NewTLSServer(panel.handler)
	defer server.Close()

	// Without two-step sign-in the password begins the session.
	laptop := newTLSBrowser(t, server)
	signedIn := laptop.post("/sign-in", credentialsOf("alice"))
	signedIn.wantRedirect(t, "/")
	session := wantCookie(t, signedIn.cookies, sessionCookieName)
	if session.MaxAge != 0 || !session.Expires.IsZero() {
		t.Errorf("the session cookie is %q, want one without an end date", session.String())
	}
	device := wantCookie(t, signedIn.cookies, deviceCookieName)
	if device.MaxAge != int(signin.DeviceRemembered/time.Second) || len(device.Value) != 64 {
		t.Errorf("the device cookie is %q, want a token that lasts 365 days", device.String())
	}
	laptop.get("/user").wantStatus(t, http.StatusOK)

	// Setting two-step sign-in up on its page.
	offPage := laptop.get("/user/two-step")
	offPage.wantStatus(t, http.StatusOK)
	wantAll(t, offPage.body, "Two-step sign-in is off", `action="/user/two-step/start"`)
	wantNone(t, offPage.body, "otpauth:")
	laptop.post("/user/two-step/start", nil).wantRedirect(t, "/user/two-step")
	setupPage := laptop.get("/user/two-step")
	setupPage.wantStatus(t, http.StatusOK)
	shown := html.UnescapeString(setupPage.body)
	found := keyInLink.FindStringSubmatch(shown)
	if found == nil {
		t.Fatalf("the two-step page holds no key in a link:\n%s", setupPage.body)
	}
	typedKey := found[1]
	wantAll(t, shown, `href="otpauth://totp/Server%20Panel:alice?secret=`+typedKey+`&issuer=Server%20Panel"`, "<code class=\"panel-key\">"+typedKey+"</code>")
	wantNone(t, setupPage.body, "ZgotmplZ")
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(typedKey)
	if err != nil {
		t.Fatal(err)
	}

	wrongPassword := laptop.post("/user/two-step", url.Values{"current_password": {"not the password"}, "code": {clock.nextCode(key)}})
	wrongPassword.wantStatus(t, statusRefusedForm)
	wantAll(t, wrongPassword.body, "This is not your current password.", typedKey)
	wrongCode := laptop.post("/user/two-step", url.Values{"current_password": {passwordOf("alice")}, "code": {"12345"}})
	wrongCode.wantStatus(t, statusRefusedForm)
	wantAll(t, wrongCode.body, "This is not the code your authenticator app shows now.")
	if panel.hasTwoStepOn("alice") {
		t.Fatal("a refused form turned two-step sign-in on")
	}
	turnedOn := laptop.post("/user/two-step", url.Values{"current_password": {passwordOf("alice")}, "code": {clock.nextCode(key)}})
	turnedOn.wantStatus(t, http.StatusOK)
	var recoveryCodes []string
	for _, shownCode := range recoveryCodeShown.FindAllStringSubmatch(turnedOn.body, -1) {
		recoveryCodes = append(recoveryCodes, shownCode[1])
	}
	if len(recoveryCodes) != signin.RecoveryCodeCount {
		t.Fatalf("the answer shows %d recovery codes, want %d:\n%s", len(recoveryCodes), signin.RecoveryCodeCount, turnedOn.body)
	}
	wantNone(t, laptop.get("/user/two-step").body, recoveryCodes[0], typedKey)
	wantAll(t, laptop.get("/user/password").body, ">On</span>", "Authenticator app", "10 of 10 left")

	// From another browser the right password makes no session: it leads to the code step.
	phone := newTLSBrowser(t, server)
	phone.get("/sign-in/code").wantRedirect(t, "/sign-in")
	passwordGiven := phone.post("/sign-in", credentialsOf("alice"))
	passwordGiven.wantRedirect(t, "/sign-in/code")
	pending := wantCookie(t, passwordGiven.cookies, signInCookieName)
	if pending.MaxAge != int(signin.PendingSignInLasts/time.Second) {
		t.Errorf("the cookie of the pending sign-in is %q, want one that lasts five minutes", pending.String())
	}
	for _, cookie := range passwordGiven.cookies {
		if cookie.Name == sessionCookieName {
			t.Fatal("the right password alone set a session cookie")
		}
	}
	phone.get("/user").wantRedirect(t, "/sign-in")
	codePage := phone.get("/sign-in/code")
	codePage.wantStatus(t, http.StatusOK)
	wantAll(t, codePage.body, "Enter your code", `name="code"`, `name="trust_device"`, `href="/sign-in/recovery-code"`)
	notTheCode := phone.post("/sign-in/code", url.Values{"code": {"000 000"}})
	notTheCode.wantStatus(t, statusRefusedForm)
	wantAll(t, notTheCode.body, "This is not the code your authenticator app shows now.")
	phone.get("/user").wantRedirect(t, "/sign-in")

	code := clock.nextCode(key)
	spaced := code[:3] + " " + code[3:]
	verified := phone.post("/sign-in/code", url.Values{"code": {spaced}, "trust_device": {"on"}})
	verified.wantRedirect(t, "/")
	wantCookie(t, verified.cookies, sessionCookieName)
	if cleared := wantCookie(t, verified.cookies, signInCookieName); cleared.MaxAge >= 0 {
		t.Errorf("the cookie of the finished sign-in is %q, want it cleared", cleared.String())
	}
	phone.get("/user").wantStatus(t, http.StatusOK)
	phone.get("/sign-in/code").wantRedirect(t, "/sign-in")

	// The device was trusted: the password alone signs in from it, and from no other.
	phone.post("/sign-out", nil).wantRedirect(t, "/signed-out")
	phone.post("/sign-in", credentialsOf("alice")).wantRedirect(t, "/")
	phone.get("/user").wantStatus(t, http.StatusOK)

	// A recovery code stands in for the app once. The choice to stay signed in, made at the
	// password, holds through the second step.
	tablet := newTLSBrowser(t, server)
	keep := credentialsOf("alice")
	keep.Set("keep_signed_in", "on")
	tablet.post("/sign-in", keep).wantRedirect(t, "/sign-in/code")
	recoveryPage := tablet.get("/sign-in/recovery-code")
	recoveryPage.wantStatus(t, http.StatusOK)
	wantAll(t, recoveryPage.body, "Enter a recovery code", `name="recovery_code"`, `href="/sign-in/code"`)
	recovered := tablet.post("/sign-in/recovery-code", url.Values{"recovery_code": {recoveryCodes[0]}})
	recovered.wantRedirect(t, "/")
	kept := wantCookie(t, recovered.cookies, sessionCookieName)
	if kept.MaxAge != int(signin.KeptSessionLasts/time.Second) {
		t.Errorf("the cookie of a kept session is %q, want one that lasts 30 days", kept.String())
	}
	wantAll(t, tablet.get("/user/password").body, "9 of 10 left")

	borrowed := newTLSBrowser(t, server)
	borrowed.post("/sign-in", credentialsOf("alice")).wantRedirect(t, "/sign-in/code")
	usedTwice := borrowed.post("/sign-in/recovery-code", url.Values{"recovery_code": {recoveryCodes[0]}})
	usedTwice.wantStatus(t, statusRefusedForm)
	wantAll(t, usedTwice.body, "This is not a recovery code of your account that is still unused.")
	borrowed.get("/user").wantRedirect(t, "/sign-in")

	// Kept and not kept sessions at their ends.
	clock.advance(2 * time.Hour)
	phone.get("/user").wantRedirect(t, "/sign-in")
	tablet.get("/user").wantStatus(t, http.StatusOK)
	clock.advance(signin.KeptSessionLasts)
	tablet.get("/user").wantRedirect(t, "/sign-in")
}

// Wrong codes at the second step are held up by both brakes, each with its own answer.
func TestWrongCodesAreAnsweredWithTooManyRequests(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	panel.setServerSettings(map[settings.Key]string{settings.FailedSignInsBeforeBlock: "3"})
	key, recoveryCodes := panel.turnOnTwoStep(clock, "alice")
	// secondStep gives the password of alice and then this second step, all from one address.
	secondStep := func(address, path string, fields url.Values) *httptest.ResponseRecorder {
		t.Helper()
		visitor := panel.newVisitor()
		password := formRequest("/sign-in", credentialsOf("alice"))
		password.RemoteAddr = address
		wantRedirect(t, visitor.send(password), "/sign-in/code")
		request := formRequest(path, fields)
		request.RemoteAddr = address
		return visitor.send(request)
	}

	// Three wrong codes for one account, each from another address, hold up the account.
	for attempt, wrong := range []string{"000000", "abcdef", ""} {
		address := fmt.Sprintf("198.51.100.%d:1000", attempt)
		wantStatus(t, secondStep(address, "/sign-in/code", url.Values{"code": {wrong}}), statusRefusedForm)
	}
	const elsewhere = "198.51.100.200:1000"
	byCode := secondStep(elsewhere, "/sign-in/code", url.Values{"code": {clock.nextCode(key)}})
	wantStatus(t, byCode, http.StatusTooManyRequests)
	wantAll(t, byCode.Body.String(), api.MessageAccountBlocked, "Enter your code")
	byRecoveryCode := secondStep(elsewhere, "/sign-in/recovery-code", url.Values{"recovery_code": {recoveryCodes[0]}})
	wantStatus(t, byRecoveryCode, http.StatusTooManyRequests)
	wantAll(t, byRecoveryCode.Body.String(), api.MessageAccountBlocked, "Enter a recovery code")
	for _, cookie := range append(byCode.Result().Cookies(), byRecoveryCode.Result().Cookies()...) {
		if cookie.Name == sessionCookieName {
			t.Fatal("the right code got a session while the brake of the account holds")
		}
	}

	// An hour later the account is free again; three wrong codes from one address hold up that address.
	clock.advance(time.Hour)
	const oneAddress = "203.0.113.77:1000"
	for range 3 {
		wantStatus(t, secondStep(oneAddress, "/sign-in/recovery-code", url.Values{"recovery_code": {"aaaaa-aaaaa"}}), statusRefusedForm)
	}
	visitor := panel.newVisitor()
	password := formRequest("/sign-in", credentialsOf("alice"))
	password.RemoteAddr = oneAddress
	blocked := visitor.send(password)
	wantStatus(t, blocked, http.StatusTooManyRequests)
	wantAll(t, blocked.Body.String(), api.MessageAddressBlocked)
}

// The brake of an account holds for everything that asks for one of its secrets, whatever kind
// of wrong input tripped it: wrong codes of the second step also hold up the forms that take the
// current password, in a session the account already has. The loopback tick is about the brake
// of the address only.
func TestWrongCodesBlockTheFormsOfALiveSession(t *testing.T) {
	t.Parallel()
	for _, loopbackTick := range []string{"", "on"} {
		t.Run("never block loopback: "+loopbackTick, func(t *testing.T) {
			t.Parallel()
			clock := newTestClock()
			panel := newPopulatedPanelAt(t, clock)
			panel.setServerSettings(map[settings.Key]string{settings.FailedSignInsBeforeBlock: "3", settings.NeverBlockLoopback: loopbackTick})
			key, _ := panel.turnOnTwoStep(clock, "boss")
			const loopback = "127.0.0.1:5000"
			fromLoopback := func(visitor *visitor, path string, fields url.Values) *httptest.ResponseRecorder {
				request := formRequest(path, fields)
				request.RemoteAddr = loopback
				return visitor.send(request)
			}
			passwordStep := func() *visitor {
				t.Helper()
				visitor := panel.newVisitor()
				wantRedirect(t, fromLoopback(visitor, "/sign-in", credentialsOf("boss")), "/sign-in/code")
				return visitor
			}
			boss := passwordStep()
			wantRedirect(t, fromLoopback(boss, "/sign-in/code", url.Values{"code": {clock.nextCode(key)}}), "/")

			// Two wrong codes in one pending sign-in and one in another.
			first, second := passwordStep(), passwordStep()
			for _, visitor := range []*visitor{first, first, second} {
				wantStatus(t, fromLoopback(visitor, "/sign-in/code", url.Values{"code": {"000000"}}), statusRefusedForm)
			}
			wantStatus(t, fromLoopback(second, "/sign-in/code", url.Values{"code": {clock.nextCode(key)}}), http.StatusTooManyRequests)

			const newPassword = "another long password"
			rightPassword := url.Values{"current_password": {passwordOf("boss")}}
			forms := map[string]url.Values{
				"/user/password":                with(with(rightPassword, "password", newPassword), "repeat_password", newPassword),
				"/user/two-step/off":            with(rightPassword, "code", clock.nextCode(key)),
				"/user/two-step/recovery-codes": with(rightPassword, "code", clock.nextCode(key)),
				"/admin/api-tokens/create":      tokenFields("Deploy from CI", "read", passwordOf("boss")),
			}
			before := panel.state()
			for path, fields := range forms {
				answer := fromLoopback(boss, path, fields)
				if answer.Code != http.StatusTooManyRequests {
					t.Errorf("%s with the right password while the account's brake holds: status %d, want 429", path, answer.Code)
				}
			}
			if panel.state() != before || boss.signedInAs() != "boss" || !panel.canSignIn("boss") {
				t.Error("a form held up by the brake changed something")
			}
		})
	}
}
