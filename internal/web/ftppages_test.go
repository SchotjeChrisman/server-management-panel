package web

import (
	"net/http"
	"net/url"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

const (
	ftpList          = "/user/domains/alice.example.org/ftp"
	createFTPRoute   = ftpList + "/create"
	deleteFTPRoute   = ftpList + "/delete"
	ftpPassword      = "correct-horse-battery"
	otherFTPPassword = "another-password-1"
)

func ftpFields(local, access string) url.Values {
	return url.Values{"local": {local}, "password": {ftpPassword}, "access": {access}}
}

// setFTPLimit gives alice a limit of FTP accounts.
func (panel *testPanel) setFTPLimit(limit string) {
	panel.t.Helper()
	statement := `UPDATE accounts SET limits = json_set(limits, '$.FTPAccounts', json('{"Unlimited":false,"Value":` + limit + `}')) WHERE username = 'alice'`
	if _, err := panel.database.Exec(statement); err != nil {
		panel.t.Fatal(err)
	}
}

// aliceWithFTPAccounts is alice with the domain alice.example.org, whose FTP accounts are web
// with the access Domain and upload with FTP.
func (panel *testPanel) aliceWithFTPAccounts() *visitor {
	panel.t.Helper()
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(panel.t, alice.post(createFTPRoute, ftpFields("web", "domain")), ftpList+"?notice=ftp-account-created")
	wantRedirect(panel.t, alice.post(createFTPRoute, ftpFields("upload", "ftp")), ftpList+"?notice=ftp-account-created")
	return alice
}

// FTP accounts as drawn on 103: the account named after the user first and without a tick box,
// then the domain's own, each with its access, its folder and "change".
func TestFTPAccountsPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithFTPAccounts()
	page := alice.get(ftpList + "?notice=ftp-account-created").Body.String()
	wantAll(t, page, "FTP account created")
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user?domain=alice.example.org" class="pf-v6-c-breadcrumb__link">alice.example.org</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">FTP accounts</h1>`,
		`href="/user/domains/alice.example.org/ftp/create"`, "Create FTP account",
		`formaction="/user/domains/alice.example.org/ftp/delete"`, "Delete selected",
		`href="/user/domains/alice.example.org/ftp/anonymous"`, "Anonymous FTP settings",
		"1 - 3 of 3",
		cellOf("Account", "alice"), cellOf("Access", statusLabel("", "User")), cellOf("Server path", "/home/alice"),
		cellOf("Password", `<a href="/user/ftp/main?domain=alice.example.org">change</a>`),
		rowOf("upload"), cellOf("Account", "upload@alice.example.org"), cellOf("Access", statusLabel("pf-m-teal", "FTP")),
		cellOf("Server path", "/home/alice/domains/alice.example.org/public_ftp"),
		cellOf("Password", `<a href="/user/domains/alice.example.org/ftp/accounts/upload">change</a>`),
		rowOf("web"), cellOf("Account", "web@alice.example.org"), cellOf("Access", statusLabel("pf-m-blue", "Domain")),
		cellOf("Server path", "/home/alice/domains/alice.example.org"),
		"The account named after the user always exists. Deleting an account leaves its folder unless the folder is empty.",
	)
	wantNone(t, page, rowOf(""), "pf-m-danger pf-m-secondary")
}

// Create FTP account as drawn on 104: the name with the domain behind it, the password, and the
// access with Domain chosen first.
func TestCreateFTPAccountPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantInOrder(t, alice.get(createFTPRoute).Body.String(),
		`<a href="/user/domains/alice.example.org/ftp" class="pf-v6-c-breadcrumb__link">FTP accounts</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create FTP account</h1>`,
		`action="/user/domains/alice.example.org/ftp/create"`,
		"FTP username", `name="local" value="" autocomplete="off" required`, "<span>@alice.example.org</span>",
		"Password", `<input type="password" id="field-password" name="password" autocomplete="new-password" required>`,
		"Access",
		`value="domain" checked`, "Domain", "The public_html, private_html, mail and backup folders of this domain.",
		`value="ftp"`, "FTP", "Only the public_ftp folder.",
		`value="user"`, "User", "Only a folder of its own in public_html, named as the FTP username. A subdomain with that name is the same folder.",
		"Create", `href="/user/domains/alice.example.org/ftp"`, "Cancel",
	)
}

// Rule: Create writes the row and has the root service write the line for the session's account,
// whatever the form says of a username; a refusal shows the form again as typed, escaped, without
// the password, and changes nothing.
func TestCreateFTPAccount(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	asked := panel.rootService.requests()
	fields := ftpFields("web", "user")
	fields.Set("username", "hostco")
	wantRedirect(t, alice.post(createFTPRoute, fields), ftpList+"?notice=ftp-account-created")
	if got := panel.askedSince(asked); got != "ftp account user web@alice.example.org of alice locked=false" {
		t.Errorf("creating asked the root service %q", got)
	}
	wantLogged(t, panel, "creating an FTP account", did("Create FTP account web@alice.example.org", "alice", "alice"))

	before, asked := panel.state(), panel.rootService.requests()
	for _, refused := range []struct {
		fields       url.Values
		field, error string
	}{
		{ftpFields("web", "ftp"), "local", "This domain has an FTP account of that name already."},
		{ftpFields(`<script>x</script>`, "ftp"), "local", "Give 1 to 32 lower-case letters, digits, . _ and -, beginning with a letter or digit."},
		{with(ftpFields("up", "ftp"), "password", "short"), "password", "An FTP password has 12 to 128 characters."},
		{ftpFields("up", "main"), "access", "Choose Domain, FTP or User."},
	} {
		answer := alice.post(createFTPRoute, refused.fields)
		wantStatus(t, answer, statusRefusedForm)
		page := answer.Body.String()
		wantAll(t, page, fieldErrorMark(refused.field), refused.error, `<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create FTP account</h1>`)
		wantNone(t, page, "<script>x", ftpPassword)
	}
	wantAll(t, alice.post(createFTPRoute, ftpFields(`<b>`, "ftp")).Body.String(), `name="local" value="&lt;b&gt;"`, `value="ftp" checked`)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused FTP account changed what is stored or asked the root service %q", panel.askedSince(asked))
	}
}

// Rule: the limit of FTP accounts counts the one named after the user, and the home page and
// Statistics / logs show the real count.
func TestFTPAccountsLimitAndCounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithFTPAccounts()
	panel.setFTPLimit("3")
	refused := alice.post(createFTPRoute, ftpFields("more", "ftp"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), "This account has as many FTP accounts as its limit allows.")

	wantAll(t, alice.get("/user").Body.String(), `<span class="pf-v6-c-description-list__text">FTP accounts</span>`, ">3 of 3<")
	wantInOrder(t, alice.get(statisticsPath).Body.String(),
		cellOf("Setting", "Domain pointers"),
		cellOf("Setting", "FTP accounts"), cellOf("alice.example.org", "3"), cellOf("Whole account", "3"), cellOf("Maximum usage", "3"),
		cellOf("Setting", "Shell access (SSH)"),
	)
}

// Rule: when the root service does not write the line, the row is removed again and the form
// says so in the panel's words.
func TestFTPAccountTheServerDoesNotTake(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	panel.rootService.failFTP = &rootapi.RefusedError{Reason: "ftpasswd failed"}
	before := panel.stateBesideActivity()
	answer := alice.post(createFTPRoute, ftpFields("web", "domain"))
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), failureMessageMark, "The server did not do this", "The server refused: ftpasswd failed.", `name="local" value="web"`)
	if panel.stateBesideActivity() != before {
		t.Error("an FTP account the server did not take is stored")
	}
	if entries := panel.logged(); entries[len(entries)-1] != (logged{What: "Create FTP account web@alice.example.org", For: "alice", StartedBy: "alice", Result: activity.Failed}) {
		t.Errorf("the last Activity entry is %+v, want the failed create", entries[len(entries)-1])
	}
}

// Modify FTP account as drawn on 105, and what it does: the password every time, and the access.
func TestModifyFTPAccount(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithFTPAccounts()
	const modify = ftpList + "/accounts/upload"
	wantInOrder(t, alice.get(modify).Body.String(),
		`<a href="/user/domains/alice.example.org/ftp" class="pf-v6-c-breadcrumb__link">FTP accounts</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Modify FTP account</h1>`,
		"FTP username", `value="upload@alice.example.org"`, "disabled",
		"Password", "The old one or a new one.",
		`value="domain"`, `value="ftp" checked`, `value="user"`, "Only a folder of its own, public_html/upload.",
		"Modify", "Cancel",
	)
	refused := alice.post(modify, url.Values{"password": {""}, "access": {"user"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("password"), `value="user" checked`)

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(modify, url.Values{"password": {otherFTPPassword}, "access": {"user"}}), ftpList+"?notice=ftp-account-modified")
	if got := panel.askedSince(asked); got != "ftp account user upload@alice.example.org of alice locked=false" {
		t.Errorf("modifying asked the root service %q", got)
	}
	wantAll(t, alice.get(ftpList).Body.String(), cellOf("Server path", "/home/alice/domains/alice.example.org/public_html/upload"))
}

// Rule: every FTP route needs a session, a domain of the session's account that is finished,
// and a local part that is an FTP account of that domain; anything else is refused and changes
// nothing.
func TestFTPRoutesOfAnotherAccountOrNoAccountAreRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithFTPAccounts()
	before, asked := panel.state(), panel.rootService.requests()
	if _, err := panel.database.Exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	hostco, signedOut := panel.visitorAs("hostco"), panel.newVisitor()
	for _, visitor := range []*visitor{hostco, alice} {
		for _, domain := range []string{"alice.example.org", "nobody.example.org"} {
			pages := "/user/domains/" + domain + "/ftp"
			for _, page := range []string{pages, pages + "/create", pages + "/accounts/web"} {
				wantStatus(t, visitor.get(page), http.StatusForbidden)
			}
			wantStatus(t, visitor.post(pages+"/create", ftpFields("new", "ftp")), http.StatusForbidden)
			wantStatus(t, visitor.post(pages+"/accounts/web", ftpFields("", "ftp")), http.StatusForbidden)
			wantStatus(t, visitor.post(pages+"/delete", url.Values{"ticked": {"web"}}), http.StatusForbidden)
		}
	}
	if _, err := panel.database.Exec("UPDATE domains SET not_finished = 0 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	for _, local := range []string{"nobody", "alice", "%3Cb%3E"} {
		wantStatus(t, alice.get(ftpList+"/accounts/"+local), http.StatusForbidden)
		wantStatus(t, alice.post(ftpList+"/accounts/"+local, ftpFields("", "ftp")), http.StatusForbidden)
	}
	wantStatus(t, alice.post(deleteFTPRoute, url.Values{"ticked": {"web", "nobody"}}), http.StatusForbidden)
	wantStatus(t, alice.get(mainFTPAccountPath+"?domain=nobody.example.org"), http.StatusForbidden)
	for _, page := range []string{ftpList, createFTPRoute, ftpList + "/accounts/web", mainFTPAccountPath} {
		wantRedirect(t, signedOut.get(page), "/sign-in")
	}
	wantRedirect(t, signedOut.post(mainFTPAccountPath, url.Values{"password": {ftpPassword}}), "/sign-in")
	wantRedirect(t, signedOut.post(createFTPRoute, ftpFields("new", "ftp")), "/sign-in")
	wantRedirect(t, signedOut.post(ftpList+"/accounts/web", ftpFields("", "ftp")), "/sign-in")
	wantRedirect(t, signedOut.post(deleteFTPRoute, url.Values{"ticked": {"web"}}), "/sign-in")
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused request changed what is stored or reached the root service: %s", panel.askedSince(asked))
	}
}

// Rule: "Delete selected" removes the ticked FTP accounts, lines and rows; of one with the access
// User the folder goes when it is empty. No word is asked.
func TestDeleteFTPAccounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithFTPAccounts()
	wantRedirect(t, alice.post(createFTPRoute, ftpFields("shop", "user")), ftpList+"?notice=ftp-account-created")
	wantRedirect(t, alice.post(deleteFTPRoute, nil), ftpList)
	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(deleteFTPRoute, url.Values{"ticked": {"shop", "web"}}), ftpList+"?notice=ftp-accounts-deleted")
	if got, want := panel.askedSince(asked), "remove ftp accounts shop web of alice.example.org, remove empty folder domains/alice.example.org/public_html/shop of alice"; got != want {
		t.Errorf("deleting asked the root service\n%q, want\n%q", got, want)
	}
	page := alice.get(ftpList).Body.String()
	wantAll(t, page, rowOf("upload"))
	wantNone(t, page, rowOf("web"), rowOf("shop"))
	wantLoggedNext(t, panel, len(panel.logged())-1, "deleting FTP accounts", did("Delete FTP accounts of alice.example.org", "alice", "alice"))
}

// Rule: the FTP account named after the user has its own page, which an account without a domain
// opens from its home and where it sets the password; its way back is the chosen domain's FTP
// accounts, or the home.
func TestFTPAccountNamedAfterTheUser(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.visitorAs("alice")
	wantAll(t, alice.get("/user").Body.String(), `<a href="/user/ftp/main">FTP accounts</a>`)
	wantInOrder(t, alice.get(mainFTPAccountPath).Body.String(),
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Modify FTP account</h1>`,
		`action="/user/ftp/main"`, `value="alice"`, "The old one or a new one.", `href="/user"`, "Cancel",
	)
	wantNone(t, alice.get(mainFTPAccountPath).Body.String(), `name="access"`)
	refused := alice.post(mainFTPAccountPath, url.Values{"password": {"has a space in it"}})
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), fieldErrorMark("password"))

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(mainFTPAccountPath, url.Values{"password": {ftpPassword}, "username": {"hostco"}}), "/user?notice=ftp-account-modified")
	if got := panel.askedSince(asked); got != "ftp account main @ of alice locked=false" {
		t.Errorf("setting the password asked the root service %q", got)
	}
	wantLogged(t, panel, "setting the password", did("Modify FTP account alice", "alice", "alice"))

	withDomain := panel.aliceWithDomains("alice.example.org")
	wantAll(t, withDomain.get("/user").Body.String(), `<a href="/user/domains/alice.example.org/ftp">FTP accounts</a>`)
	const fromDomain = mainFTPAccountPath + "?domain=alice.example.org"
	wantInOrder(t, withDomain.get(fromDomain).Body.String(),
		`<a href="/user/domains/alice.example.org/ftp" class="pf-v6-c-breadcrumb__link">FTP accounts</a>`,
		`action="/user/ftp/main"`, `name="domain" value="alice.example.org"`, `href="/user/domains/alice.example.org/ftp"`, "Cancel",
	)
	fromList := url.Values{"password": {ftpPassword}, "domain": {"alice.example.org"}}
	wantRedirect(t, withDomain.post(mainFTPAccountPath, fromList), ftpList+"?notice=ftp-account-modified")
	wantStatus(t, withDomain.post(mainFTPAccountPath, with(fromList, "domain", "shop.example.org")), http.StatusForbidden)
}

func TestHomeFTPAccountsLinkFollowsTheChosenDomainBeingFinished(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	const homePage = "/user?domain=alice.example.org"
	domainLink := `href="/user/domains/alice.example.org/ftp"`
	mainLink := `href="` + mainFTPAccountPath + `"`

	wantAll(t, alice.get(homePage).Body.String(), domainLink)

	if _, err := panel.database.Exec("UPDATE domains SET not_finished = 1 WHERE name = 'alice.example.org'"); err != nil {
		t.Fatal(err)
	}
	body := alice.get(homePage).Body.String()
	wantAll(t, body, mainLink)
	wantNone(t, body, domainLink)
}
