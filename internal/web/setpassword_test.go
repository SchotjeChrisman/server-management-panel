package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// passwordPageOf is one of the two forms that set another account's password, with who uses
// it in these tests.
type passwordPageOf struct {
	name    string
	session string
	path    string
	target  string
	// outOfReach are names the session may not set the password of, or that do not exist.
	outOfReach []string
}

var passwordPagesTested = []passwordPageOf{
	{"Edit passwords", "boss", "/admin/passwords", "hostco", []string{"boss", "nosuch", "", "Hostco", "hostco "}},
	{"Change user passwords", "hostco", "/reseller/passwords", "alice", []string{"hostco", "bobby", "carol", "webhaus", "boss", "nosuch", "", "alice "}},
}

func TestSetPasswordFormIsShown(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, page := range passwordPagesTested {
		html := panel.visitorAs(page.session).get(page.path).Body.String()
		wantAll(t, html, page.name, `action="`+page.path+`"`, `name="username" value=""`, `name="password"`, `name="repeat_password"`, passwordHelp)
		wantNone(t, html, `name="current_password"`)
	}
}

func TestSetPassword(t *testing.T) {
	t.Parallel()
	const newPassword = "a new long password"
	for _, page := range passwordPagesTested {
		t.Run(page.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			visitor := panel.visitorAs(page.session)
			asTarget := panel.visitorAs(page.target)
			valid := setPasswordFields(page.target, newPassword)

			wrong := []wrongField{
				{"a password of 11 characters", setPasswordFields(page.target, "elevenchars"), "password"},
				{"no password", setPasswordFields(page.target, ""), "password"},
				{"a password of 1025 bytes", setPasswordFields(page.target, strings.Repeat("x", 1025)), "password"},
				{"another repeat", with(valid, "repeat_password", newPassword+"!"), "repeat_password"},
				{"no repeat", with(valid, "repeat_password", ""), "repeat_password"},
			}
			for _, username := range page.outOfReach {
				wrong = append(wrong, wrongField{"the username " + username, setPasswordFields(username, newPassword), "username"})
			}
			wantEachRefused(t, panel, visitor, page.path, wrong)
			refused := visitor.post(page.path, with(valid, "repeat_password", "")).Body.String()
			wantAll(t, refused, `name="username" value="`+page.target+`"`)
			if asTarget.signedInAs() != page.target || !panel.canSignIn(page.target) {
				t.Fatal("a refused form ended a session or changed the password")
			}

			answer := visitor.post(page.path, valid)
			wantStatus(t, answer, http.StatusOK)
			html := answer.Body.String()
			wantAll(t, html, `<div class="pf-v6-c-alert pf-m-success">`, "The password of "+page.target+" is set.", `name="username" value=""`)
			wantNone(t, html, newPassword)

			// Rule 6: the sessions of that account stop; the one that set the password goes on.
			wantRedirect(t, asTarget.get("/user"), "/sign-in")
			if visitor.signedInAs() != page.session {
				t.Error("setting another account's password ended the own session")
			}
			if panel.canSignIn(page.target) {
				t.Error("the old password still works")
			}
			wantRedirect(t, asTarget.post("/sign-in", url.Values{"username": {page.target}, "password": {newPassword}}), "/")
		})
	}
}
