package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

// The pages of protected folders for alice.example.org.
const (
	protectedList   = "/user/domains/alice.example.org/protected-directories"
	findDirectory   = protectedList + "/find"
	protectFolder   = protectedList + "/protect"
	deleteUsersPath = protectedList + "/users/delete"
	shownBeta       = "/domains/alice.example.org/public_html/beta"
)

// protection is the form of Protect a directory with its tick set.
func protection(path, prompt, user, password string) url.Values {
	return url.Values{"path": {path}, "protect": {"on"}, "prompt": {prompt}, "user": {user}, "password": {password}}
}

// aliceWithBeta gives alice the domain alice.example.org with the folder beta protected for
// betauser and anna.
func (panel *testPanel) aliceWithBeta() *visitor {
	panel.t.Helper()
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	for _, user := range []string{"betauser", "anna"} {
		wantStatus(panel.t, alice.post(protectFolder, protection("beta", "Beta site", user, "a long password")), http.StatusSeeOther)
	}
	return alice
}

// Rule: Save with the tick asks the root service whether the folder is there, writes the site
// with the protected folder, reloads the web server and then gives the user its password. It
// is written to Activity and leads back to the page with a notice. "Delete selected" removes
// the ticked users without writing the site. Save without the tick removes the protection
// with its users, and what is stored is as before.
func TestADirectoryIsProtectedAndOpenedAgain(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org", "shop.example.org")
	empty, asked := panel.stateBesideActivity(), panel.rootService.requests()

	// Without the tick a folder that is not protected has nothing to remove.
	wantRedirect(t, alice.post(protectFolder, url.Values{"path": {"beta"}, "prompt": {"Beta site"}}), protectedList)
	if since := panel.askedSince(asked); since != "" {
		t.Errorf("the root service was asked %q about a folder that was not protected", since)
	}

	wantRedirect(t, alice.post(protectFolder, protection("beta", "Beta site", "betauser", "a long password")), protectFolder+"?path=beta&notice=directory-protected")
	want := "folders in /beta of alice.example.org for alice, " + siteOfAlice + " with protected 1 /beta (Beta site), reload the web server, password of betauser in 1 of alice.example.org"
	if since := panel.askedSince(asked); since != want {
		t.Errorf("the root service was asked\n%q, want\n%q", since, want)
	}
	wantStatus(t, alice.post(protectFolder, protection("beta", "Beta site", "anna", "another password")), http.StatusSeeOther)
	wantAll(t, alice.get(protectFolder+"?path=beta").Body.String(), rowOf("anna"), rowOf("betauser"))
	wantNone(t, alice.get("/user/domains/shop.example.org/protected-directories").Body.String(), "public_html/beta")
	for _, table := range []string{"protected_directories", "directory_users"} {
		if rows := panel.rowsOf(table); strings.Contains(rows, "password") {
			t.Errorf("the table %s holds a password: %s", table, rows)
		}
	}

	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(deleteUsersPath, url.Values{"path": {"beta"}}), protectFolder+"?path=beta")
	wantRedirect(t, alice.post(deleteUsersPath, url.Values{"path": {"beta"}, "ticked": {"anna"}}), protectFolder+"?path=beta&notice=directory-users-deleted")
	if since := panel.askedSince(asked); since != "remove anna from 1 of alice.example.org" {
		t.Errorf("the root service was asked %q, want the user removed and nothing else", since)
	}
	wantNone(t, alice.get(protectFolder+"?path=beta").Body.String(), rowOf("anna"))

	asked = panel.rootService.requests()
	wantRedirect(t, alice.post(protectFolder, url.Values{"path": {"beta"}, "prompt": {"Beta site"}}), protectedList+"?notice=protection-removed")
	if since := panel.askedSince(asked); since != siteOfAlice+", reload the web server" {
		t.Errorf("the root service was asked %q, want the site without the folder written and loaded", since)
	}
	if panel.stateBesideActivity() != empty {
		t.Error("after the protection was removed, what is stored is not as it was before")
	}
	wantLogged(t, panel, "protecting a folder and opening it again",
		did("Protect "+shownBeta, "alice", "alice"), did("Protect "+shownBeta, "alice", "alice"),
		did("Delete users of "+shownBeta, "alice", "alice"), did("Remove the protection of "+shownBeta, "alice", "alice"))
}

// Directory password protection as drawn on 098: the protected folders of the chosen domain,
// each leading to Protect a directory, with its prompt and the number of its users.
func TestProtectedDirectoriesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithBeta()
	wantStatus(t, alice.post(protectFolder, protection("", "Whole site", "", "")), http.StatusSeeOther)

	wantInOrder(t, alice.get(protectedList).Body.String(),
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Directory password protection</h1>`,
		`<a class="pf-v6-c-button pf-m-primary" href="`+findDirectory+`?path=">`, "Find a directory to password protect",
		"1 - 2 of 2",
		`<span class="pf-v6-c-table__text">Current protected directories</span>`, `<span class="pf-v6-c-table__text">Prompt</span>`, `<span class="pf-v6-c-table__text">Users</span>`,
		`<a href="`+protectFolder+`?path=">/domains/alice.example.org/public_html</a>`, cellOf("Prompt", "Whole site"), cellOf("Users", "0"),
		`<a href="`+protectFolder+`?path=beta">`+shownBeta+`</a>`, cellOf("Prompt", "Beta site"), cellOf("Users", "2"),
	)

	wantInOrder(t, alice.get("/user").Body.String(),
		sidebarLink("/user/domains/alice.example.org/subdomains", "Subdomains"),
		sidebarLink("/user/domains/alice.example.org/error-pages", "Error pages"),
		sidebarLink(protectedList, "Directory password protection"),
		sidebarLink("/user/password", "Password and sign-in"),
	)
}

// Find a directory as drawn on 099, without "Rename": the folders inside one folder of the
// site, read by the root service, each leading deeper and to Protect a directory. Browsing
// stays inside public_html: the parts of the path above it are text, and "Up a level" stops
// there.
func TestFindADirectoryPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	may14 := time.Date(2026, time.May, 14, 12, 0, 0, 0, time.UTC).Unix()
	december2 := time.Date(2026, time.December, 2, 12, 0, 0, 0, time.UTC).Unix()
	eightDeep := "a/b/c/d/e/f/g/h"
	panel.rootService.foldersIn = map[string]rootapi.FolderList{
		"alice.example.org/": {Exists: true, Unprotectable: 2, IsCut: true, Folders: []rootapi.Folder{
			{Name: "_private", Mode: 0o700, ModifiedUnix: may14}, {Name: "admin", Mode: 0o755, ModifiedUnix: may14}, {Name: "beta", Mode: 0o755, ModifiedUnix: december2},
		}},
		"alice.example.org/beta/area":    {Exists: true, Folders: []rootapi.Folder{{Name: "inner", Mode: 0o750, ModifiedUnix: may14}}},
		"alice.example.org/" + eightDeep: {Exists: true, Unprotectable: 1, Folders: []rootapi.Folder{{Name: "nine", Mode: 0o755, ModifiedUnix: may14}}},
		"alice.example.org/gone":         {},
	}

	top := alice.get(findDirectory + "?path=").Body.String()
	wantInOrder(t, top,
		`<a href="`+protectedList+`" class="pf-v6-c-breadcrumb__link">Directory password protection</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Find a directory to password protect</h1>`,
		`<a class="pf-v6-c-button pf-m-primary" href="`+protectFolder+`?path=">`, "Protect this directory",
		`<nav class="pf-v6-l-stack__item pf-v6-c-breadcrumb" aria-label="Folder">`,
		`<span class="pf-v6-c-breadcrumb__link pf-m-current">/</span>`, `<span class="pf-v6-c-breadcrumb__link pf-m-current">domains</span>`,
		`<span class="pf-v6-c-breadcrumb__link pf-m-current">alice.example.org</span>`, `<span class="pf-v6-c-breadcrumb__link pf-m-current">public_html</span>`,
		`scope="col">Name</th>`, `scope="col">Perm.</th>`, `scope="col">Date</th>`, `scope="col">Action</th>`,
		`<a href="`+findDirectory+`?path=_private">_private</a>`, cellOf("Perm.", "700"), cellOf("Date", "14 May 2026"), `<a href="`+protectFolder+`?path=_private">Protect</a>`,
		`<a href="`+findDirectory+`?path=admin">admin</a>`, cellOf("Perm.", "755"),
		`<a href="`+findDirectory+`?path=beta">beta</a>`, cellOf("Date", "2 December 2026"), `<a href="`+protectFolder+`?path=beta">Protect</a>`,
		`<a href="/user/files/rename?path=domains%2Falice.example.org%2Fpublic_html%2Fbeta">Rename</a>`,
		"and 2 folders with names the panel cannot protect", "This folder holds more than is listed here.",
	)
	wantNone(t, top, "Up a level")

	wantInOrder(t, alice.get(findDirectory+"?path=beta%2Farea").Body.String(),
		`<a class="pf-v6-c-button pf-m-primary" href="`+protectFolder+`?path=beta%2Farea">`, "Protect this directory",
		`<a href="`+findDirectory+`?path=" class="pf-v6-c-breadcrumb__link">public_html</a>`,
		`<a href="`+findDirectory+`?path=beta" class="pf-v6-c-breadcrumb__link">beta</a>`,
		`<span class="pf-v6-c-breadcrumb__link pf-m-current">area</span>`,
		`<a href="`+findDirectory+`?path=beta">../ Up a level</a>`,
		`<a href="`+findDirectory+`?path=beta%2Farea%2Finner">inner</a>`, cellOf("Perm.", "750"), `<a href="`+protectFolder+`?path=beta%2Farea%2Finner">Protect</a>`,
	)
	wantAll(t, panel.rootService.requests(), "folders in /beta/area of alice.example.org for alice")

	// A folder nine deep has no path the panel could protect it under.
	deepest := alice.get(findDirectory + "?path=" + url.QueryEscape(eightDeep)).Body.String()
	wantAll(t, deepest, cellOf("Name", "nine"), cellOf("Action", "-"), "and 1 folder with names the panel cannot protect")
	wantNone(t, deepest, "%2Fnine")

	asked := panel.rootService.requests()
	for _, path := range []string{"gone", "..", "beta/", "/beta", "a%2F%2Fb", "%3Cscript%3E", "a/b/c/d/e/f/g/h/i"} {
		wantStatus(t, alice.get(findDirectory+"?path="+path), http.StatusNotFound)
		wantStatus(t, alice.get(protectFolder+"?path="+strings.Replace(path, "gone", "../gone", 1)), http.StatusNotFound)
	}
	if since := panel.askedSince(asked); since != "folders in /gone of alice.example.org for alice" {
		t.Errorf("the root service was asked %q, want only the folder whose path follows the rule", since)
	}
}

// Protect a directory as drawn on 100: the tick with the folder, the prompt, the user and its
// password, and under them the users of a folder that is protected. The page says what
// saving without the tick does.
func TestProtectADirectoryPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithBeta()

	page := alice.get(protectFolder + "?path=beta&notice=directory-protected").Body.String()
	wantInOrder(t, page,
		`<a href="`+protectedList+`" class="pf-v6-c-breadcrumb__link">Directory password protection</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Protect a directory</h1>`,
		`method="post" action="`+protectFolder+`">`, `<input type="hidden" name="path" value="beta">`,
		`<input class="pf-v6-c-check__input" type="checkbox" id="field-protect" name="protect" checked aria-describedby="field-protect-help">`,
		"Use password protection on "+shownBeta, "Saving without the tick removes the protection, and its users with it.",
		`<span class="pf-v6-c-form__label-text">Protected directory prompt</span>`, `<input type="text" id="field-prompt" name="prompt" value="Beta site" autocomplete="off"`,
		"What the browser shows above the password box, such as Member&#39;s area.",
		`<span class="pf-v6-c-form__label-text">Set or update user</span>`, `<input type="text" id="field-user" name="user" value="" autocomplete="off"`,
		"Not required. A new name adds a user.",
		`<span class="pf-v6-c-form__label-text">Password</span>`, `<input type="password" id="field-password" name="password" autocomplete="new-password"`,
		"Save", `<a class="pf-v6-c-button pf-m-link" href="`+protectedList+`">`, "Cancel",
		`<h2 class="pf-v6-c-title pf-m-xl">Users of this directory</h2>`,
		`<button class="pf-v6-c-button pf-m-secondary" type="submit" form="ticked-rows" formaction="`+deleteUsersPath+`">`, "Delete selected",
		`<input type="hidden" name="path" value="beta" form="ticked-rows">`,
		`scope="col">User</th>`, rowOf("anna"), cellOf("User", "anna"), rowOf("betauser"), cellOf("User", "betauser"),
		"Protection saved",
	)
	wantNone(t, page, "a long password")

	open := alice.get(protectFolder + "?path=members%2Farea").Body.String()
	wantAll(t, open, "Use password protection on /domains/alice.example.org/public_html/members/area", `name="protect" checked`, `name="prompt" value=""`)
	wantNone(t, open, "Users of this directory", "Delete selected")
}

// Rule: a protection that breaks a rule is refused before anything is written: the page comes
// back with the reason at its field and what was typed, escaped; a password is never shown
// again. The folder must exist as a folder.
func TestProtectionThatIsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithBeta()
	panel.rootService.foldersIn = map[string]rootapi.FolderList{"alice.example.org/gone": {}}
	before, asked := panel.state(), panel.rootService.requests()

	tests := []struct {
		fields url.Values
		field  string
		wanted []string
	}{
		{protection("beta", `"><script>alert(1)</script>`, "", ""), "prompt", []string{`value="&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;"`}},
		{protection("beta", "", "carl", "a long password"), "prompt", []string{`name="user" value="carl"`}},
		{protection("beta", "Beta site", "carl:x", "a long password"), "user", []string{`name="user" value="carl:x"`, `name="prompt" value="Beta site"`}},
		{protection("beta", "Beta site", "", "a long password"), "user", []string{"Give the user this password is for."}},
		{protection("beta", "Beta site", "carl", ""), "password", []string{"A password has 8 to 72 bytes"}},
		{protection("beta", "Beta site", "carl", strings.Repeat("p", 73)), "password", nil},
	}
	for _, test := range tests {
		refused := alice.post(protectFolder, test.fields)
		wantStatus(t, refused, statusRefusedForm)
		wantAll(t, refused.Body.String(), append(test.wanted, fieldErrorMark(test.field), `name="protect" checked`, rowOf("anna"))...)
		wantNone(t, refused.Body.String(), "<script>alert", "a long password", "ppppp")
	}
	// The folder is not in the form, so what is wrong with it stands above the fields.
	for _, path := range []string{"../etc", `"><script>alert(1)</script>`} {
		refused := alice.post(protectFolder, protection(path, "Beta site", "", ""))
		wantStatus(t, refused, statusRefusedForm)
		wantAll(t, refused.Body.String(), `<div class="pf-v6-c-form__alert">`, "Give a folder inside public_html")
		wantNone(t, refused.Body.String(), "<script>alert")
	}
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused protection changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}

	missing := alice.post(protectFolder, protection("gone", "Beta site", "", ""))
	wantStatus(t, missing, statusRefusedForm)
	wantAll(t, missing.Body.String(), `<div class="pf-v6-c-form__alert">`, "This folder does not exist.")
	if panel.state() != before || panel.askedSince(asked) != "folders in /gone of alice.example.org for alice" {
		t.Errorf("a folder that is not there changed what is stored, or more than the question reached the root service: %s", panel.askedSince(asked))
	}
}

// Rule: {domain} must be a domain of the session's account: every route of the protected
// folders refuses another account's domain, and one nobody has, and changes nothing. A ticked
// user must be a user of the folder the request names.
func TestProtectionOfAnotherAccountsDomainIsRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithBeta()
	wantStatus(t, alice.post(protectFolder, protection("members", "Members", "carl", "a long password")), http.StatusSeeOther)
	before, asked := panel.state(), panel.rootService.requests()

	hostco := panel.visitorAs("hostco")
	signedOut := panel.newVisitor()
	for _, domain := range []string{"alice.example.org", "nobody.example.org", "%3Cb%3Emarkup%3C%2Fb%3E"} {
		pages := "/user/domains/" + domain + "/protected-directories"
		for _, page := range []string{pages, pages + "/find?path=", pages + "/protect?path=beta"} {
			wantStatus(t, hostco.get(page), http.StatusForbidden)
		}
		wantStatus(t, hostco.post(pages+"/protect", protection("beta", "Open", "mallory", "a long password")), http.StatusForbidden)
		wantStatus(t, hostco.post(pages+"/protect", url.Values{"path": {"beta"}}), http.StatusForbidden)
		wantStatus(t, hostco.post(pages+"/users/delete", url.Values{"path": {"beta"}, "ticked": {"anna"}}), http.StatusForbidden)
	}
	wantStatus(t, alice.get("/user/domains/nobody.example.org/protected-directories"), http.StatusForbidden)
	wantRedirect(t, signedOut.get(protectedList), "/sign-in")
	wantRedirect(t, signedOut.post(deleteUsersPath, url.Values{"path": {"beta"}, "ticked": {"anna"}}), "/sign-in")

	// carl is a user of members, the folder shop has none, and nowhere is not protected.
	wantStatus(t, alice.post(deleteUsersPath, url.Values{"path": {"beta"}, "ticked": {"anna", "carl"}}), http.StatusForbidden)
	wantStatus(t, alice.post(deleteUsersPath, url.Values{"path": {"nowhere"}, "ticked": {"anna"}}), http.StatusForbidden)
	wantStatus(t, alice.post("/user/domains/shop.example.org/protected-directories/users/delete", url.Values{"path": {"beta"}, "ticked": {"anna"}}), http.StatusForbidden)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}

// Rule: when the web server does not take a change, the rows are put back and the page says
// so in the panel's own words; the test's output goes to Activity and the server's log alone.
// When only the user's password could not be stored, the protection stays and the page says
// that the user was not stored.
func TestProtectionTheServerDoesNotTake(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithBeta()
	before := panel.stateBesideActivity()
	panel.rootService.failReload = &rootapi.RefusedError{Reason: "apache2ctl configtest failed"}

	for _, fields := range []url.Values{protection("beta", "Other words", "carl", "a long password"), protection("members", "Members", "", ""), {"path": {"beta"}}} {
		notChanged := alice.post(protectFolder, fields)
		wantStatus(t, notChanged, http.StatusInternalServerError)
		wantAll(t, notChanged.Body.String(), failureMessageMark, "The server did not do this", "The web server did not accept the change. Nothing was changed.")
		wantNone(t, notChanged.Body.String(), "panel-secret", "AH00526", "configtest", "a long password")
	}
	if panel.stateBesideActivity() != before {
		t.Error("a change the web server did not take changed what is stored")
	}
	if entries := panel.logged(); entries[len(entries)-1] != (logged{What: "Remove the protection of " + shownBeta, For: "alice", StartedBy: "alice", Result: activity.Failed}) {
		t.Errorf("the last Activity entry is %+v, want the failed removal", entries[len(entries)-1])
	}

	panel.rootService.failReload = nil
	panel.rootService.failDirectoryUsers = &rootapi.RefusedError{Reason: "htpasswd failed"}
	notStored := alice.post(protectFolder, protection("beta", "Other words", "carl", "a long password"))
	wantStatus(t, notStored, http.StatusInternalServerError)
	wantAll(t, notStored.Body.String(), failureMessageMark, "The folder is protected, but the user was not stored.", `name="prompt" value="Other words"`, `name="user" value="carl"`)
	wantNone(t, notStored.Body.String(), rowOf("carl"), "a long password")

	notDeleted := alice.post(deleteUsersPath, url.Values{"path": {"beta"}, "ticked": {"anna"}})
	wantStatus(t, notDeleted, http.StatusInternalServerError)
	wantAll(t, notDeleted.Body.String(), failureMessageMark, "The server did not do this", tickedRow("anna"), rowOf("betauser"))
}
