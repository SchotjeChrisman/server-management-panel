package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

// Who may sign in as whom: every "Sign in as" address, asked by every kind of session.
func TestSignInAsBySession(t *testing.T) {
	t.Parallel()
	addresses := []struct {
		path   string
		target string
		// allowedTo lists the sessions that go on as the target; every other session is refused.
		allowedTo []string
	}{
		{"/admin/resellers/hostco/sign-in-as", "hostco", bothAdmins},
		{"/admin/users/alice/sign-in-as", "alice", bothAdmins},
		{"/admin/users/carol/sign-in-as", "carol", bothAdmins},
		// Nobody signs in as an admin, and each address is about one role.
		{"/admin/resellers/second/sign-in-as", "second", nobody},
		{"/admin/users/second/sign-in-as", "second", nobody},
		{"/admin/users/boss/sign-in-as", "boss", nobody},
		{"/admin/resellers/alice/sign-in-as", "alice", nobody},
		{"/admin/users/hostco/sign-in-as", "hostco", nobody},
		{"/admin/users/nosuch/sign-in-as", "nosuch", nobody},

		// A user is signed in as by the account that created it, and at Reseller level by no admin.
		{"/reseller/users/alice/sign-in-as", "alice", onlyHostco},
		{"/reseller/users/bobby/sign-in-as", "bobby", onlyWebhaus},
		{"/reseller/users/carol/sign-in-as", "carol", []string{"boss"}},
		{"/reseller/users/hostco/sign-in-as", "hostco", nobody},
		{"/reseller/users/second/sign-in-as", "second", nobody},
		{"/reseller/users/nosuch/sign-in-as", "nosuch", nobody},
	}
	for _, session := range sessionKinds {
		t.Run("as "+session, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(session)
			before := panel.stateBesideActivity()
			var wantWritten []logged
			for _, address := range addresses {
				answer := visitor.post(address.path, nil)
				switch {
				case session == noSession:
					wantRedirect(t, answer, "/sign-in")
				case contains(address.allowedTo, session):
					wantRedirect(t, answer, "/")
					if visitor.signedInAs() != address.target {
						t.Errorf("%s: the session is of %q, want %q", address.path, visitor.signedInAs(), address.target)
					}
					wantWritten = append(wantWritten, did("Sign in as "+address.target, address.target, session))
					visitor = panel.visitorAs(session)
				default:
					if answer.Code != statusOfLevelGuard {
						t.Errorf("%s: status %d, want 403", address.path, answer.Code)
					}
					if visitor.signedInAs() != session {
						t.Errorf("%s: a refused request left the session with %q", address.path, visitor.signedInAs())
					}
				}
			}
			if panel.stateBesideActivity() != before {
				t.Error("signing in as someone changed the accounts")
			}
			// Rule: each sign-in as somebody is written to Activity, and a refused one is not.
			wantLogged(t, panel, "signing in as", wantWritten...)
		})
	}
}

func TestSignInAsIsNoPageAndHasNoAddressForAdmins(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	wantStatus(t, boss.post("/admin/admins/second/sign-in-as", nil), statusOfMissingPage)
	if answer := boss.get("/admin/resellers/hostco/sign-in-as"); answer.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET of a Sign in as address: status %d, want 405", answer.Code)
	}
	if boss.signedInAs() != "boss" {
		t.Fatal("a request that is no sign-in changed the session")
	}

	account := boss.get("/admin/resellers/hostco").Body.String()
	wantAll(t, account, `<form class="pf-v6-c-action-list__item" method="post" action="/admin/resellers/hostco/sign-in-as">`, "Sign in as hostco</span>")
	wantNone(t, boss.get("/reseller/users/alice").Body.String(), "sign-in-as")
	wantAll(t, boss.get("/reseller/users/carol").Body.String(), `action="/reseller/users/carol/sign-in-as"`)
}

// A session somebody works in does what the account itself can, but for the account's own way
// in, and it does not lead on to a third account.
func TestSessionSomebodyWorksIn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPopulatedPanel(t)
	hostco := panel.visitorAs("hostco")
	boss := panel.visitorAs("boss")
	ownToken := boss.cookie.Value

	entered := boss.post("/admin/resellers/hostco/sign-in-as", nil)
	wantRedirect(t, entered, "/")
	cookies := entered.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("signing in as someone set %d cookies, want the session cookie alone", len(cookies))
	}
	if acting := wantCookie(t, cookies, sessionCookieName); acting.MaxAge != 0 || acting.Value == ownToken {
		t.Errorf("the cookie is %q, want a new token without an end date", acting.String())
	}
	// The person's own session has ended: there is no way back but signing in again.
	wantRedirect(t, panel.visitorWithToken(ownToken).get("/admin"), "/sign-in")

	wantRedirect(t, boss.get("/"), "/reseller")
	home := boss.get("/reseller")
	wantStatus(t, home, http.StatusOK)
	wantAll(t, home.Body.String(), `<span class="pf-v6-c-menu-toggle__text">hostco (by boss)</span>`)
	wantNone(t, home.Body.String(), `href="/admin"`)
	wantStatus(t, boss.get("/admin"), statusOfLevelGuard)
	wantNone(t, hostco.get("/reseller").Body.String(), "(by ")

	// Password, second step and devices are for the account's owner.
	before := panel.state()
	form := url.Values{"current_password": {passwordOf("hostco")}, "password": {"another long password"}, "repeat_password": {"another long password"}, "code": {"123456"}}
	for _, path := range []string{"/user/password", "/user/two-step"} {
		wantStatus(t, boss.get(path), statusOfLevelGuard)
	}
	ownWayIn := []string{
		"/user/password", "/user/two-step", "/user/two-step/start", "/user/two-step/off", "/user/two-step/recovery-codes",
		"/user/devices/sign-out", "/user/devices/sign-out-others",
	}
	for _, path := range ownWayIn {
		if answer := boss.post(path, form); answer.Code != statusOfLevelGuard {
			t.Errorf("POST %s from a session somebody works in: status %d, want 403", path, answer.Code)
		}
	}
	state, err := panel.sessions.TwoStep(ctx, "hostco")
	if err != nil {
		t.Fatal(err)
	}
	if panel.state() != before || state.KeyBeingSetUp != nil || hostco.signedInAs() != "hostco" {
		t.Fatal("a refused request changed the account's password, second step or sessions")
	}

	// It does not lead on to a third account.
	wantNone(t, boss.get("/reseller/users/alice").Body.String(), "sign-in-as")
	wantStatus(t, boss.post("/reseller/users/alice/sign-in-as", nil), statusOfLevelGuard)
	if boss.signedInAs() != "hostco" {
		t.Fatalf("the session is of %q, want hostco still", boss.signedInAs())
	}

	// It does what the account itself can.
	wantRedirect(t, boss.post("/reseller/user-packages/add", packageFields("Extra")), "/reseller/user-packages?notice=package-added")
	if !strings.Contains(panel.packageNames("hostco", accounts.KindUser), "Extra") {
		t.Error("the package added in the session somebody works in is not the account's")
	}

	// The account sees it among its devices and can end it there.
	devices := hostco.get("/user/password").Body.String()
	wantAll(t, devices, `data-label="Device">boss, signed in as you</td>`)
	listed, err := panel.sessions.Devices(ctx, "hostco")
	if err != nil {
		t.Fatal(err)
	}
	for _, device := range listed {
		if device.ActingFor == "boss" {
			wantRedirect(t, hostco.post("/user/devices/sign-out", url.Values{"session": {device.PublicID}}), "/user/password?notice=device-signed-out")
		}
	}
	wantRedirect(t, boss.get("/reseller"), "/sign-in")
	if hostco.signedInAs() != "hostco" {
		t.Error("ending the session somebody worked in ended the account's own")
	}
}

func TestSigningOutOfASessionSomebodyWorksIn(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	hostco := panel.visitorAs("hostco")
	wantRedirect(t, hostco.post("/reseller/users/alice/sign-in-as", nil), "/")
	wantAll(t, hostco.get("/user").Body.String(), "alice (by hostco)")

	wantRedirect(t, hostco.post("/sign-out", nil), "/signed-out")
	if hostco.cookie != nil {
		t.Error("signing out left the cookie in the browser")
	}
	wantRedirect(t, hostco.get("/reseller"), "/sign-in")
}

// "Sign out everywhere else" by a person also ends the sessions that person works in as somebody
// else. Signing out one other session does not: a session somebody works in is one of its own.
func TestSignOutEverywhereElseEndsTheSessionsThePersonWorksIn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPopulatedPanel(t)
	own, spare, asAlice, asHostco := panel.visitorAs("boss"), panel.visitorAs("boss"), panel.visitorAs("boss"), panel.visitorAs("boss")
	secondAsAlice := panel.visitorAs("second")
	wantRedirect(t, asAlice.post("/admin/users/alice/sign-in-as", nil), "/")
	wantRedirect(t, asHostco.post("/admin/resellers/hostco/sign-in-as", nil), "/")
	wantRedirect(t, secondAsAlice.post("/admin/users/alice/sign-in-as", nil), "/")

	spareSession, err := panel.sessions.Session(ctx, spare.cookie.Value, "192.0.2.1:1234")
	if err != nil {
		t.Fatal(err)
	}
	wantRedirect(t, own.post("/user/devices/sign-out", url.Values{"session": {spareSession.PublicID}}), "/user/password?notice=device-signed-out")
	if spare.signedInAs() != "" || asAlice.signedInAs() != "alice" || asHostco.signedInAs() != "hostco" {
		t.Fatal("signing out one other session did not end that session alone")
	}

	wantRedirect(t, own.post("/user/devices/sign-out-others", nil), "/user/password?notice=others-signed-out")
	wantRedirect(t, asAlice.get("/user/messages"), "/sign-in")
	wantRedirect(t, asHostco.post("/appearance", nil), "/sign-in")
	// The sessions of the person itself, and what somebody else works in, are not touched.
	if own.signedInAs() != "boss" || secondAsAlice.signedInAs() != "alice" {
		t.Error("Sign out everywhere else ended the session it was sent from, or one another person works in")
	}
}
