package web

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
)

func TestSignInPagesHoldTheirTicksAndLinks(t *testing.T) {
	signIn := renderPage(t, "sign-in", SignIn{})
	wantAll(t, signIn,
		`<input class="pf-v6-c-check__input" type="checkbox" id="field-keep_signed_in" name="keep_signed_in">`,
		`<label class="pf-v6-c-check__label" for="field-keep_signed_in">Keep me signed in on this device</label>`,
	)
	wantAll(t, renderPage(t, "sign-in", SignIn{KeepSignedIn: true}), `name="keep_signed_in" checked>`)

	code := renderPage(t, "sign-in-code", SecondStep{})
	wantAll(t, code,
		"<title>Enter your code - Server Panel</title>",
		"Open your authenticator app and type the 6-digit code for Server Panel.",
		`method="post" action="/sign-in/code"`,
		`id="field-code" name="code" value="" autocomplete="one-time-code" required>`,
		`for="field-trust_device">Trust this device for 30 days</label>`,
		"Verify</span>",
		`<a href="/sign-in/recovery-code">Use a recovery code instead</a>`,
	)
	wantNone(t, code, "pf-v6-c-alert", "checked")

	recoveryCode := renderPage(t, "sign-in-recovery-code", SecondStep{Error: "It was wrong."})
	wantAll(t, recoveryCode,
		"<title>Enter a recovery code - Server Panel</title>",
		`method="post" action="/sign-in/recovery-code"`,
		`name="recovery_code"`,
		"pf-v6-c-alert pf-m-danger", "It was wrong.",
		`<a href="/sign-in/code">Use a code from your authenticator app instead</a>`,
	)
	wantNone(t, recoveryCode, "trust_device")

	for _, page := range []string{"sign-in-code", "sign-in-recovery-code"} {
		typed := renderPage(t, page, SecondStep{Error: markup})
		wantAll(t, typed, markupEscaped)
		wantNone(t, typed, markup)
	}
}

func TestCheckboxFieldAndOtherSubmits(t *testing.T) {
	ticked := renderPart(t, "field", Field{Kind: Checkbox, Name: "keep", Label: "Keep it", Checked: true, Help: "For later."})
	wantAll(t, ticked,
		`<input class="pf-v6-c-check__input" type="checkbox" id="field-keep" name="keep" checked aria-describedby="field-keep-help">`,
		`<label class="pf-v6-c-check__label" for="field-keep">Keep it</label>`,
		"For later.",
	)
	withError := renderPart(t, "field", Field{Kind: Checkbox, Name: "keep", Label: "Keep it", Error: "Not for this one."})
	wantAll(t, withError, "Not for this one.", "pf-m-error")
	wantNone(t, withError, "checked")

	form := renderPart(t, "form", Form{Action: "/first", Submit: "First", OtherSubmits: []Link{{Name: "Second", Path: "/second"}}})
	wantAll(t, form,
		`<button class="pf-v6-c-button pf-m-primary" type="submit">`,
		`<button class="pf-v6-c-button pf-m-secondary" type="submit" formaction="/second">`,
		"Second</span>",
	)
}

func TestOnAndOffLabels(t *testing.T) {
	wantAll(t, renderPart(t, "status-label", On), `class="pf-v6-c-label pf-m-filled pf-m-green"`, ">On</span>")
	off := renderPart(t, "status-label", Off)
	wantAll(t, off, ">Off</span>")
	wantNone(t, off, "pf-m-green", "pf-m-red", "pf-m-yellow")
}

func TestFrameShowsWhoWorksInTheSessionAndPostButtons(t *testing.T) {
	html := renderFrame(t, Page{
		Title: "hostco", Username: "hostco", ActingFor: "chris",
		Posts: []Link{{Name: "Sign in as hostco", Path: "/admin/resellers/hostco/sign-in-as"}},
	})
	wantAll(t, html,
		`<span class="pf-v6-c-menu-toggle__text">hostco (by chris)</span>`,
		`<form class="pf-v6-c-action-list__item" method="post" action="/admin/resellers/hostco/sign-in-as">`,
		"Sign in as hostco</span>",
	)
	wantNone(t, renderFrame(t, Page{Username: "hostco"}), "(by ")
}

func TestTwoStepPageStates(t *testing.T) {
	inFrame := func(content TwoStepPage) string {
		return renderPage(t, "user-two-step", Page{Title: twoStepTitle, Content: content})
	}
	off := inFrame(TwoStepPage{StartPath: startTwoStepPath})
	wantAll(t, off, "Two-step sign-in is off", `<form method="post" action="/user/two-step/start">`, "Set up</span>")
	wantNone(t, off, "otpauth", "Recovery codes", "pf-v6-c-alert")
	wantAll(t, inFrame(TwoStepPage{Form: Form{Error: "No setup."}}), "pf-v6-c-alert pf-m-danger", "No setup.")

	settingUp := inFrame(TwoStepPage{
		Key:  "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ",
		Link: template.URL("otpauth://totp/Server%20Panel:alice?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=Server%20Panel"),
		Form: Form{Action: twoStepPath, Submit: "Turn on"},
	})
	wantAll(t, settingUp,
		`<a href="otpauth://totp/Server%20Panel:alice?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&amp;issuer=Server%20Panel">`,
		`<code class="panel-key">GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ</code>`,
		`action="/user/two-step"`, "Turn on</span>",
	)
	wantNone(t, settingUp, "ZgotmplZ", "Set up</span>")

	on := inFrame(TwoStepPage{IsOn: true, Form: Form{Action: newRecoveryCodesPath, Submit: "Make new recovery codes"}})
	wantAll(t, on, "Two-step sign-in is on", `action="/user/two-step/recovery-codes"`)
	wantNone(t, on, "otpauth", "Set up</span>")

	codes := inFrame(TwoStepPage{IsOn: true, RecoveryCodes: []string{"abcde-fghij", markup}, DonePath: passwordPath})
	wantAll(t, codes, "<li><code>abcde-fghij</code></li>", markupEscaped, `href="/user/password"`, "Done</span>")
	wantNone(t, codes, markup)
	wantNone(t, contentOf(t, codes), "<form class")
}

func TestSecondStepWithoutAPendingSignInLeadsBackToSignIn(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	visitor := panel.newVisitor()
	visitor.otherCookies = map[string]*http.Cookie{signInCookieName: {Name: signInCookieName, Value: "made up"}}

	wantRedirect(t, visitor.get("/sign-in/code"), "/sign-in")
	wantRedirect(t, visitor.get("/sign-in/recovery-code"), "/sign-in")
	wantRedirect(t, visitor.post("/sign-in/code", url.Values{"code": {"123456"}}), "/sign-in")
	if _, isKept := visitor.otherCookies[signInCookieName]; isKept {
		t.Error("the cookie of no pending sign-in was left in the browser")
	}
	wantRedirect(t, visitor.post("/sign-in/recovery-code", url.Values{"recovery_code": {"abcde-fghij"}}), "/sign-in")
	if visitor.cookie != nil {
		t.Error("a second step without a pending sign-in set a session cookie")
	}
}

// The forms that ask for the current password share the brake of the account: after too many
// wrong ones each answers 429, also with the right password.
func TestWrongCurrentPasswordsBlockTheAccountsForms(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.setServerSettings(map[settings.Key]string{settings.FailedSignInsBeforeBlock: "3"})
	alice := panel.visitorAs("alice")
	const newPassword = "another long password"
	change := func(current string) url.Values {
		return url.Values{"current_password": {current}, "password": {newPassword}, "repeat_password": {newPassword}}
	}

	// A form refused for another reason is not counted.
	for range 4 {
		wantStatus(t, alice.post("/user/password", with(change(passwordOf("alice")), "repeat_password", "")), statusRefusedForm)
	}
	for range 3 {
		wantStatus(t, alice.post("/user/password", change("not the password")), statusRefusedForm)
	}
	blocked := alice.post("/user/password", change(passwordOf("alice")))
	wantStatus(t, blocked, http.StatusTooManyRequests)
	wantAll(t, blocked.Body.String(), "Too many wrong codes or passwords for this account. Try again in an hour.")
	if alice.signedInAs() != "alice" || !panel.canSignIn("alice") {
		t.Fatal("a form held up by the brake changed the password")
	}
	if err := panel.sessions.StartTwoStep(context.Background(), "alice"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/user/two-step", "/user/two-step/off", "/user/two-step/recovery-codes"} {
		answer := alice.post(path, url.Values{"current_password": {passwordOf("alice")}, "code": {"123456"}})
		wantStatus(t, answer, http.StatusTooManyRequests)
		wantAll(t, answer.Body.String(), "Too many wrong codes or passwords for this account.")
	}
	// The brake is the account's: nobody else is held up, and the pages still show.
	wantStatus(t, alice.get("/user/password"), http.StatusOK)
	hostco := panel.visitorAs("hostco")
	wantStatus(t, hostco.post("/user/password", change("not the password")), statusRefusedForm)
}

func TestSignedInDevicesOnThePage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPopulatedPanel(t)
	laptop, phone, tablet := panel.newVisitor(), panel.newVisitor(), panel.newVisitor()
	laptop.userAgent, phone.userAgent = firefoxOnLinux, safariOnIPhone
	phoneSignIn := formRequest("/sign-in", credentialsOf("alice"))
	phoneSignIn.RemoteAddr = "198.51.100.44:5000"
	wantRedirect(t, phone.send(phoneSignIn), "/")
	// The list is in the order of the last request, so the laptop's follow the phone's.
	time.Sleep(2 * time.Millisecond)
	laptop.signIn("alice")
	tablet.signIn("alice")
	boss := panel.visitorAs("boss")

	page := laptop.get("/user/password")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantAll(t, html,
		"Change password", `action="/user/password"`,
		"Two-step sign-in", `href="/user/two-step"`, ">Off</span>",
		"Signed-in devices", `action="/user/devices/sign-out-others"`, "Sign out everywhere else",
		`data-label="Device">Firefox on Linux (this device)</td>`,
		`data-label="Last active">Now</td>`,
		`data-label="Device">Safari on iPhone</td>`,
		`data-label="Where">198.51.100.44</td>`,
		`data-label="Where">192.0.2.1</td>`,
		`data-label="Device">Browser</td>`,
	)
	wantNone(t, html, "Authenticator app", "Mozilla", laptop.cookie.Value, phone.cookie.Value)
	if strings.Count(html, "(this device)") != 1 || strings.Count(html, `action="/user/devices/sign-out"`) != 3 {
		t.Errorf("the page does not list three devices, one of them this one:\n%s", html)
	}

	sessionOn := func(username, label string) string {
		t.Helper()
		devices, err := panel.sessions.Devices(ctx, username)
		if err != nil {
			t.Fatal(err)
		}
		for _, device := range devices {
			if device.Label == label {
				return device.PublicID
			}
		}
		t.Fatalf("%s has no session on %q", username, label)
		return ""
	}
	wantAll(t, html, `name="session" value="`+sessionOn("alice", "Safari on iPhone")+`"`)

	// The id of another account's session, or of none, changes nothing.
	wantRedirect(t, laptop.post("/user/devices/sign-out", url.Values{"session": {sessionOn("boss", "Browser")}}), "/user/password?notice=device-signed-out")
	wantRedirect(t, laptop.post("/user/devices/sign-out", url.Values{"session": {"0123456789abcdef"}}), "/user/password?notice=device-signed-out")
	if boss.signedInAs() != "boss" || phone.signedInAs() != "alice" || tablet.signedInAs() != "alice" {
		t.Fatal("the id of a session that is not the account's ended a session")
	}

	wantRedirect(t, laptop.post("/user/devices/sign-out", url.Values{"session": {sessionOn("alice", "Safari on iPhone")}}), "/user/password?notice=device-signed-out")
	wantRedirect(t, phone.get("/user"), "/sign-in")
	if laptop.signedInAs() != "alice" || tablet.signedInAs() != "alice" {
		t.Fatal("signing one device out ended another session")
	}

	wantRedirect(t, laptop.post("/user/devices/sign-out-others", nil), "/user/password?notice=others-signed-out")
	wantRedirect(t, tablet.get("/user"), "/sign-in")
	if laptop.signedInAs() != "alice" || boss.signedInAs() != "boss" {
		t.Fatal("Sign out everywhere else ended the session it was sent from, or one of another account")
	}
	if listed := strings.Count(laptop.get("/user/password").Body.String(), `action="/user/devices/sign-out"`); listed != 1 {
		t.Errorf("%d devices are listed after Sign out everywhere else, want 1", listed)
	}
}

// Turning two-step sign-in on through its page ends the account's other sessions; turning it
// off and making new codes go through the same page.
func TestTwoStepPage(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	alice, elsewhere := panel.visitorAs("alice"), panel.visitorAs("alice")

	wantRedirect(t, alice.post("/user/two-step/start", nil), "/user/two-step")
	state, err := panel.sessions.TwoStep(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	key := state.KeyBeingSetUp
	form := func(code string) url.Values {
		return url.Values{"current_password": {passwordOf("alice")}, "code": {code}}
	}
	turnedOn := alice.post("/user/two-step", form(clock.nextCode(key)))
	wantStatus(t, turnedOn, http.StatusOK)
	wantAll(t, turnedOn.Body.String(), "Recovery codes", "shown only now")
	if alice.signedInAs() != "alice" {
		t.Fatal("turning two-step sign-in on ended the session it was sent from")
	}
	wantRedirect(t, elsewhere.get("/user"), "/sign-in")

	onPage := alice.get("/user/two-step").Body.String()
	wantAll(t, onPage, "Two-step sign-in is on", `action="/user/two-step/recovery-codes"`, `formaction="/user/two-step/off"`)
	// Set up, sent again, changes nothing while it is on.
	wantRedirect(t, alice.post("/user/two-step/start", nil), "/user/two-step")
	if !panel.hasTwoStepOn("alice") {
		t.Fatal("Set up turned two-step sign-in off")
	}

	refused := alice.post("/user/two-step/recovery-codes", form("000000"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "This is not the code your authenticator app shows now.", fieldErrorMark("code"))
	fresh := alice.post("/user/two-step/recovery-codes", form(clock.nextCode(key)))
	wantStatus(t, fresh, http.StatusOK)
	newCodes := recoveryCodeShown.FindAllStringSubmatch(fresh.Body.String(), -1)
	if len(newCodes) != signin.RecoveryCodeCount {
		t.Fatalf("the answer shows %d new recovery codes", len(newCodes))
	}

	wrongPassword := alice.post("/user/two-step/off", url.Values{"current_password": {"not the password"}, "code": {clock.nextCode(key)}})
	wantStatus(t, wrongPassword, statusRefusedForm)
	wantAll(t, wrongPassword.Body.String(), "This is not your current password.")
	if !panel.hasTwoStepOn("alice") {
		t.Fatal("a refused form turned two-step sign-in off")
	}
	wantRedirect(t, alice.post("/user/two-step/off", form(newCodes[0][1])), "/user/password?notice=two-step-off")
	if panel.hasTwoStepOn("alice") {
		t.Fatal("two-step sign-in is still on")
	}
	wantAll(t, alice.get("/user/password").Body.String(), ">Off</span>")
	panel.visitorAs("alice")
}

// The tick on the forms that set another account's password turns off that account's two-step
// sign-in as well, for a reseller or a user and never for an admin.
func TestSetPasswordCanTurnOffTwoStep(t *testing.T) {
	t.Parallel()
	const newPassword = "a new long password"
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	for _, username := range []string{"second", "hostco", "alice"} {
		panel.turnOnTwoStep(clock, username)
	}
	boss := panel.visitorAs("boss")
	webhaus := panel.visitorAs("webhaus")
	ticked := func(username string) url.Values {
		return with(setPasswordFields(username, newPassword), "turn_off_two_step", "on")
	}
	wantAll(t, boss.get("/admin/passwords").Body.String(), `name="turn_off_two_step"`, "Turn off two-step sign-in as well")
	wantAll(t, webhaus.get("/reseller/passwords").Body.String(), `name="turn_off_two_step"`)
	before := panel.state()

	// With an admin's username the whole request is refused: no password is set either.
	forAdmin := boss.post("/admin/passwords", ticked("second"))
	wantStatus(t, forAdmin, statusRefusedForm)
	wantAll(t, forAdmin.Body.String(), fieldErrorMark("turn_off_two_step"), "The two-step sign-in of an admin is turned off by that admin",
		`name="username" value="second"`, `name="turn_off_two_step" checked`)
	if panel.state() != before || !panel.hasTwoStepOn("second") {
		t.Fatal("the tick with an admin's username set the password or turned two-step sign-in off")
	}

	// A name out of reach is answered the same with the tick as without it.
	for _, outOfReach := range []string{"boss", "second", "alice", "nosuch"} {
		withTick := webhaus.post("/reseller/passwords", ticked(outOfReach))
		withoutTick := webhaus.post("/reseller/passwords", setPasswordFields(outOfReach, newPassword))
		wantStatus(t, withTick, statusRefusedForm)
		sameButForTheTick := strings.ReplaceAll(withTick.Body.String(), ` name="turn_off_two_step" checked`, ` name="turn_off_two_step"`)
		if sameButForTheTick != withoutTick.Body.String() {
			t.Errorf("the name %q is answered differently with the tick:\n%s", outOfReach, withTick.Body)
		}
	}
	if panel.state() != before || !panel.hasTwoStepOn("alice") || !panel.hasTwoStepOn("second") {
		t.Fatal("a refused form changed something")
	}

	// Without the tick the new password leaves two-step sign-in on.
	wantStatus(t, boss.post("/admin/passwords", setPasswordFields("hostco", newPassword)), http.StatusOK)
	if !panel.hasTwoStepOn("hostco") {
		t.Fatal("setting a password without the tick turned two-step sign-in off")
	}
	done := boss.post("/admin/passwords", ticked("hostco"))
	wantStatus(t, done, http.StatusOK)
	wantAll(t, done.Body.String(), "The password of hostco is set. Its two-step sign-in is off.")
	if panel.hasTwoStepOn("hostco") || !panel.hasTwoStepOn("alice") {
		t.Fatal("the tick did not turn off the two-step sign-in of the account named, and of that one only")
	}
	wantRedirect(t, panel.newVisitor().post("/sign-in", url.Values{"username": {"hostco"}, "password": {newPassword}}), "/")

	// At Reseller level it works for the reseller's own user. A session counts when it began
	// after the password was set, so the clock moves on as it does by itself.
	clock.advance(time.Second)
	hostco := panel.newVisitor()
	wantRedirect(t, hostco.post("/sign-in", url.Values{"username": {"hostco"}, "password": {newPassword}}), "/")
	wantStatus(t, hostco.post("/reseller/passwords", ticked("alice")), http.StatusOK)
	if panel.hasTwoStepOn("alice") {
		t.Fatal("the tick at Reseller level left the user's two-step sign-in on")
	}
	if account := panel.account("second"); account.Role != accounts.RoleAdmin || !panel.hasTwoStepOn("second") {
		t.Fatal("the admin's two-step sign-in did not stay on")
	}
}
