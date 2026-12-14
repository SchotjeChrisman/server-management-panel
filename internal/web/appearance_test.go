package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	darkPageMark  = `<html lang="en" class="pf-v6-theme-dark">`
	lightPageMark = `<html lang="en">`
)

// Rule: the user menu has Password and sign-in, the Appearance entry and Sign out.
func TestUserMenu(t *testing.T) {
	light := renderFrame(t, Page{Username: "chris", ReturnPath: "/admin/resellers"})
	wantInOrder(t, light,
		lightPageMark,
		`<button class="pf-v6-c-menu-toggle pf-m-text pf-m-plain" type="button" popovertarget="user-menu">`,
		`<div class="pf-v6-c-menu panel-user-menu" id="user-menu" popover aria-label="Your account">`,
		`<a class="pf-v6-c-menu__item" href="/user/password">`, "Password and sign-in",
		`<form method="post" action="/appearance">`,
		`<input type="hidden" name="return_to" value="/admin/resellers">`,
		"Appearance: light",
		`<li class="pf-v6-c-divider" role="separator"></li>`,
		`<button class="pf-v6-c-menu__item" type="submit" form="sign-out">`, "Sign out",
	)
	wantNone(t, light, "pf-v6-theme-dark", "Appearance: dark", "Keyboard shortcuts", `role="menu"`, `role="menuitem"`, "aria-haspopup")

	dark := renderFrame(t, Page{Username: "chris", PrefersDark: true})
	wantAll(t, dark, darkPageMark, "Appearance: dark")
	wantNone(t, dark, "Appearance: light")

	// Password and sign-in is for the account's owner, not for somebody who works as the account.
	acting := renderFrame(t, Page{Username: "hostco", ActingFor: "chris"})
	wantAll(t, acting, `action="/appearance"`, `form="sign-out"`)
	wantNone(t, acting, "Password and sign-in", `href="/user/password"`)
}

// Rule: POST /appearance turns the appearance around, it is stored per account, and dark is the
// class pf-v6-theme-dark on the html element.
func TestAppearance(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asAlice := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("alice")
	bossPages := []string{"/admin", "/admin/resellers", "/reseller/users", "/user", "/user/password"}

	for _, path := range bossPages {
		wantAll(t, asBoss.get(path).Body.String(), lightPageMark, "Appearance: light")
	}
	wantAll(t, asBoss.get("/admin/resellers?q=host&page=2").Body.String(), `<input type="hidden" name="return_to" value="/admin/resellers">`)

	wantRedirect(t, asBoss.post("/appearance", url.Values{"return_to": {"/admin/resellers"}}), "/admin/resellers?notice=appearance-changed")
	for _, path := range bossPages {
		html := asBoss.get(path).Body.String()
		wantAll(t, html, darkPageMark, "Appearance: dark")
		wantNone(t, html, "Appearance: light")
	}
	wantAll(t, asBoss.get("/admin/resellers?notice=appearance-changed").Body.String(), successMessageMark, "Appearance changed")
	// The choice belongs to the account: another session of boss has it, another account does not.
	wantAll(t, panel.visitorAs("boss").get("/admin").Body.String(), darkPageMark)
	wantAll(t, asHostco.get("/reseller").Body.String(), lightPageMark, "Appearance: light")
	wantAll(t, asAlice.get("/user").Body.String(), lightPageMark)
	// A page shown in answer to a POST has the appearance too, and leads back to the home page.
	refused := asBoss.post("/admin/reseller-packages/add", with(packageFields("Extra"), "domains", "many"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), darkPageMark, `<input type="hidden" name="return_to" value="/">`)
	// The pages without a session have no account to ask.
	wantNone(t, panel.newVisitor().get("/sign-in").Body.String(), "pf-v6-theme-dark")

	// Every level has the entry, and each account turns its own.
	wantRedirect(t, asAlice.post("/appearance", url.Values{"return_to": {"/user"}}), "/user?notice=appearance-changed")
	wantAll(t, asAlice.get("/user").Body.String(), darkPageMark)
	wantAll(t, asHostco.get("/reseller").Body.String(), lightPageMark)

	wantRedirect(t, asBoss.post("/appearance", url.Values{"return_to": {"/admin"}}), "/admin?notice=appearance-changed")
	wantAll(t, asBoss.get("/admin").Body.String(), lightPageMark, "Appearance: light")
	wantAll(t, asAlice.get("/user").Body.String(), darkPageMark)
}

// The browser is sent back to a page of the panel, and nowhere else.
func TestAppearanceComesBackToAPanelPageOnly(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	elsewhere := []string{
		"", "admin", "https://evil.example/", "//evil.example", "/\\evil.example", "/admin//evil.example", "\\\\evil.example",
		"/admin?notice=accounts-deleted", "/admin#top", "/admin/../sign-out", "/admin\r\nSet-Cookie: x=1", "/admin%2F..", " /admin", "/admin ", "javascript:alert(1)", markup,
	}
	for _, back := range elsewhere {
		answer := asBoss.post("/appearance", url.Values{"return_to": {back}})
		wantRedirect(t, answer, "/?notice=appearance-changed")
		wantNone(t, answer.Body.String(), markup)
	}
	wantRedirect(t, asBoss.post("/appearance", nil), "/?notice=appearance-changed")
	wantRedirect(t, asBoss.post("/appearance", url.Values{"return_to": {"/admin/resellers/hostco"}}), "/admin/resellers/hostco?notice=appearance-changed")
	wantRedirect(t, asBoss.post("/appearance", url.Values{"return_to": {"/reseller/user-packages/edit/New-pack_1"}}), "/reseller/user-packages/edit/New-pack_1?notice=appearance-changed")
}

func TestIsPanelPath(t *testing.T) {
	for path, want := range map[string]bool{
		"/": true, "/admin": true, "/admin/resellers/hostco/modify": true, "/reseller/user-packages/edit/New-pack_1": true,
		"": false, "admin": false, "//": false, "//host": false, "/a//b": false, "/\\host": false, "/a.b": false, "/a?b": false,
		"/a#b": false, "/a b": false, "/a%2Fb": false, "/é": false, "/a\n": false, "http://host/": false, "/a:b": false, "/a@b": false,
	} {
		if got := isPanelPath(path); got != want {
			t.Errorf("isPanelPath(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestAppearanceNeedsASessionAndAPost(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	before := panel.state()

	wantRedirect(t, panel.newVisitor().post("/appearance", url.Values{"return_to": {"/admin"}}), "/sign-in")
	asBoss := panel.visitorAs("boss")
	if answer := asBoss.get("/appearance"); answer.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /appearance: status %d, want 405", answer.Code)
	}
	wantStatus(t, asBoss.post("/appearance?return_to=/admin", nil), http.StatusBadRequest)
	if panel.state() != before {
		t.Fatal("a request without a session, a GET or a field in the address changed an appearance")
	}

	// Somebody who works as an account turns that account's appearance, as the account could.
	wantRedirect(t, asBoss.post("/admin/resellers/hostco/sign-in-as", nil), "/")
	wantRedirect(t, asBoss.post("/appearance", url.Values{"return_to": {"/reseller"}}), "/reseller?notice=appearance-changed")
	html := panel.visitorAs("hostco").get("/reseller").Body.String()
	wantAll(t, html, darkPageMark)
	if strings.Contains(panel.rowsOf("preferences"), "boss") {
		t.Error("the appearance of boss changed from a session that works as hostco")
	}
}
