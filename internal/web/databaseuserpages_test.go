package web

import (
	"bytes"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

const (
	shopRoute             = databasesRoute + "/alice_shop"
	createShopUserRoute   = shopRoute + "/users/create"
	deleteShopUsersRoute  = shopRoute + "/users/delete"
	shopPasswordRoute     = shopRoute + "/users/alice_shop/password"
	newDatabasePassword   = "Another-horse-battery"
	databaseUserFormTitle = `<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create new database user</h1>`
)

func databaseUserFields(user string) url.Values {
	return url.Values{"user": {user}, "password": {databasePassword}}
}

// addDatabaseUserRow gives a database of alice one more user row.
func (panel *testPanel) addDatabaseUserRow(user, database string, isNotFinished bool) {
	panel.t.Helper()
	if _, err := panel.database.Exec("INSERT INTO database_users (name, database, not_finished) VALUES (?, ?, ?)", user, database, isNotFinished); err != nil {
		panel.t.Fatal(err)
	}
}

// The page of one database as drawn on 109: the card with Export and Import and with Engine,
// Size, Hostname, Database name and Last backup, then the users with "modify" for each. A user
// that is not finished has that label where "modify" stands.
func TestDatabasePage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	panel.addDatabaseUserRow("alice_report", "alice_shop", false)
	panel.addDatabaseUserRow("alice_half", "alice_shop", true)
	panel.setDatabaseSize("alice_shop", 14, 192937984)

	page := alice.get(shopRoute).Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<a href="/user/databases" class="pf-v6-c-breadcrumb__link">MySQL databases</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">alice_shop</h1>`,
		`<h2 class="pf-v6-c-card__title-text">alice_shop</h2>`,
		`action="/user/databases/alice_shop/export"`, "Export",
		`href="/user/databases/alice_shop/import"`, "Import",
		"Engine", "MariaDB 11.8",
		"Size", "184 MB in 14 tables",
		"Hostname", "localhost",
		"Database name", "alice_shop",
		"Last backup", "Never",
		"Users", `href="/user/databases/alice_shop/users/create"`, "Create new database user",
		`commandfor="confirm-delete"`, "Delete selected",
		"User", "Password",
		rowOf("alice_half"), cellOf("Password", statusLabel("pf-m-red", "Not finished")),
		rowOf("alice_report"), cellOf("Password", `<a href="/user/databases/alice_shop/users/alice_report/password">modify</a>`),
		rowOf("alice_shop"), cellOf("Password", `<a href="/user/databases/alice_shop/users/alice_shop/password">modify</a>`),
		"Delete the ticked database users?", "Programs that sign in with them stop working.",
		`formaction="/user/databases/alice_shop/users/delete"`,
	)
	wantNone(t, page, sizesNotAnswered, "users/alice_half/password", "is running")
}

// Rule: when the database server gives no sizes, 109 says so at Size and Engine is MariaDB alone;
// a database that is not finished shows that label; one that MariaDB lacks shows Missing.
func TestDatabasePageWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	if _, err := panel.database.Exec("INSERT INTO databases (name, username, not_finished) VALUES ('alice_half', 'alice', 1)"); err != nil {
		t.Fatal(err)
	}
	wantInOrder(t, alice.get(shopRoute).Body.String(), "Engine", "MariaDB 11.8", "Size", statusLabel("pf-m-red", "Missing"))
	wantInOrder(t, alice.get(databasesRoute+"/alice_half").Body.String(), "Engine", "MariaDB", "Size", statusLabel("pf-m-red", "Not finished"))

	panel.rootService.failReadDatabases = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	other := panel.aliceWithDatabases("blog")
	answer := other.get(databasesRoute + "/alice_blog")
	wantStatus(t, answer, http.StatusOK)
	page := answer.Body.String()
	wantInOrder(t, page, "Engine", "<div class=\"pf-v6-c-description-list__text\">MariaDB</div>", "Size", sizesNotAnswered, rowOf("alice_blog"))
}

func TestEngineText(t *testing.T) {
	for version, want := range map[string]string{"11.8.6": "MariaDB 11.8", "11.8": "MariaDB 11.8", "12": "MariaDB 12", "": "MariaDB"} {
		if got := engineText(version); got != want {
			t.Errorf("the engine of %q is %q, want %q", version, got, want)
		}
	}
}

// Create new database user as drawn on 110: under the database in the breadcrumb, the name with
// the session's prefix in front of its box, the password, no helper texts.
func TestCreateDatabaseUserPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	page := panel.aliceWithDatabases("shop").get(createShopUserRoute).Body.String()
	wantInOrder(t, page,
		`<a href="/user/databases" class="pf-v6-c-breadcrumb__link">MySQL databases</a>`,
		`<a href="/user/databases/alice_shop" class="pf-v6-c-breadcrumb__link">alice_shop</a>`,
		databaseUserFormTitle,
		`action="/user/databases/alice_shop/users/create"`,
		"Database username", `<span class="panel-before-control">alice_</span>`, `name="user" value="" autocomplete="off" required`,
		"Username password", `<input type="password" id="field-password" name="password" autocomplete="new-password" required`,
		"Create", `href="/user/databases/alice_shop"`, "Cancel",
	)
	wantNone(t, page, "May be the same", "Not the password of the panel.")
}

// Rule: Create asks the root service for the session's account, whatever the form says of a
// username, with the session's prefix in front of the name; the browser goes on to 109, and the
// job is an Activity entry of its own.
func TestCreateDatabaseUser(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	asked, count := panel.rootService.requests(), len(panel.logged())
	fields := databaseUserFields("hostco_report")
	fields.Set("username", "hostco")
	wantRedirect(t, alice.post(createShopUserRoute, fields), shopRoute+"?notice=database-user-created")
	if got := panel.askedSince(asked); got != "create database user alice_hostco_report on alice_shop of alice" {
		t.Errorf("creating asked the root service %q", got)
	}
	wantLoggedNext(t, panel, count, "creating a database user", did("Create database user alice_hostco_report", "alice", "alice"))
	if rows := panel.rowsOf("database_users"); rows != "alice_hostco_report alice_shop 0\nalice_shop alice_shop 0\n" {
		t.Errorf("the rows are %q", rows)
	}
}

// Rule: a refused form comes back with the reason, the name as typed and escaped, no password,
// and nothing stored or asked. A user for a database that is not finished is refused.
func TestCreateDatabaseUserRefusals(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop", "blog")
	if _, err := panel.database.Exec("INSERT INTO databases (name, username, not_finished) VALUES ('alice_half', 'alice', 1)"); err != nil {
		t.Fatal(err)
	}
	before, asked := panel.state(), panel.rootService.requests()
	for _, refused := range []struct {
		path         string
		fields       url.Values
		field, error string
	}{
		{createShopUserRoute, databaseUserFields("blog"), "user", "This account has a database user of that name already."},
		{createShopUserRoute, databaseUserFields("<script>x</script>"), "user", "Give 1 to 32 lower-case letters, digits and _."},
		{createShopUserRoute, with(databaseUserFields("report"), "password", "short"), "password", "A password has 12 to 128 characters."},
		{databasesRoute + "/alice_half/users/create", databaseUserFields("report"), "", "This database is not finished, so it takes no users."},
	} {
		answer := alice.post(refused.path, refused.fields)
		wantStatus(t, answer, statusRefusedForm)
		page := answer.Body.String()
		wantAll(t, page, refused.error, databaseUserFormTitle)
		if refused.field != "" {
			wantAll(t, page, fieldErrorMark(refused.field))
		}
		wantNone(t, page, "<script>x", databasePassword)
	}
	wantAll(t, alice.post(createShopUserRoute, databaseUserFields("<b>")).Body.String(), `name="user" value="&lt;b&gt;"`)
	if panel.state() != before || panel.changesAskedSince(asked) != "" {
		t.Errorf("a refused user changed what is stored or asked the root service %q", panel.changesAskedSince(asked))
	}
	wantStatus(t, alice.post(createShopUserRoute, url.Values{"user": {"a", "b"}, "password": {databasePassword}}), http.StatusBadRequest)
}

// Rule: exists shows the form again with its sentence and stores nothing; a create that failed is
// undone by name, and when the undo fails too the user is listed as not finished.
func TestCreateDatabaseUserThatTheServerDidNotDo(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name           string
		create, remove error
		status         int
		sentence       string
		asked, rows    string
	}{
		{"exists", &rootapi.RefusedError{Reason: rootapi.CodeExists}, nil, statusRefusedForm,
			"The database server already has a database or a user of that name.", "create database user alice_report on alice_shop of alice",
			"alice_shop alice_shop 0\n"},
		{"failed and undone", &rootapi.RefusedError{Reason: rootapi.CodeFailed}, nil, http.StatusInternalServerError,
			"The database server did not finish the change; see Activity.",
			"create database user alice_report on alice_shop of alice, remove database users alice_report of alice", "alice_shop alice_shop 0\n"},
		{"failed and not undone", &rootapi.RefusedError{Reason: rootapi.CodeFailed}, &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}, http.StatusInternalServerError,
			"The database server did not finish the change; see Activity. The user is listed as not finished: delete it.",
			"create database user alice_report on alice_shop of alice, remove database users alice_report of alice", "alice_report alice_shop 1\nalice_shop alice_shop 0\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			alice := panel.aliceWithDatabases("shop")
			panel.rootService.failCreateDatabaseUser, panel.rootService.failRemoveDatabaseUsers = test.create, test.remove
			asked := panel.rootService.requests()
			answer := alice.post(createShopUserRoute, databaseUserFields("report"))
			wantStatus(t, answer, test.status)
			page := answer.Body.String()
			wantAll(t, page, test.sentence, `name="user" value="report"`)
			wantNone(t, page, databasePassword)
			if got := panel.changesAskedSince(asked); got != test.asked {
				t.Errorf("the root service was asked %q, want %q", got, test.asked)
			}
			if rows := panel.rowsOf("database_users"); rows != test.rows {
				t.Errorf("the rows are %q, want %q", rows, test.rows)
			}
		})
	}
}

// Change password of a database user: 110's form without the name, with Save and Cancel.
func TestDatabasePasswordPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	page := panel.aliceWithDatabases("shop").get(shopPasswordRoute).Body.String()
	wantInOrder(t, page,
		`<a href="/user/databases/alice_shop" class="pf-v6-c-breadcrumb__link">alice_shop</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Change password of alice_shop</h1>`,
		`action="/user/databases/alice_shop/users/alice_shop/password"`,
		"Username password", `name="password" autocomplete="new-password" required`,
		"Save", `href="/user/databases/alice_shop"`, "Cancel",
	)
	wantNone(t, page, "Database username")
}

// Rule: a new password goes to the root service for the session's account and no row changes; the
// browser goes on to 109. A password that breaks its rule is refused, and missing says that the
// database server has no such user. The password is never on a page.
func TestSetDatabasePassword(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	before, asked, count := panel.stateBesideActivity(), panel.rootService.requests(), len(panel.logged())
	wantRedirect(t, alice.post(shopPasswordRoute, url.Values{"password": {newDatabasePassword}}), shopRoute+"?notice=database-password-changed")
	if got := panel.askedSince(asked); got != "set the password of database user alice_shop of alice" {
		t.Errorf("the root service was asked %q", got)
	}
	wantLoggedNext(t, panel, count, "changing a password", did("Change password of database user alice_shop", "alice", "alice"))
	if panel.stateBesideActivity() != before {
		t.Error("a new password changed a row")
	}

	short := alice.post(shopPasswordRoute, url.Values{"password": {"short"}})
	wantStatus(t, short, statusRefusedForm)
	wantAll(t, short.Body.String(), fieldErrorMark("password"), "A password has 12 to 128 characters.")

	panel.rootService.failSetDatabasePassword = &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	missing := alice.post(shopPasswordRoute, url.Values{"password": {newDatabasePassword}})
	wantStatus(t, missing, statusRefusedForm)
	wantAll(t, missing.Body.String(), "The database server has no such user. Delete it and create it again.")

	panel.rootService.failSetDatabasePassword = &rootapi.RefusedError{Reason: "melted"}
	failed := alice.post(shopPasswordRoute, url.Values{"password": {newDatabasePassword}})
	wantStatus(t, failed, http.StatusInternalServerError)
	wantAll(t, failed.Body.String(), failureMessageMark, "The password could not be changed", "The database server did not finish the change; see Activity.")
	for _, page := range []string{short.Body.String(), missing.Body.String(), failed.Body.String()} {
		wantNone(t, page, newDatabasePassword)
	}
	if activityText := panel.rowsOf("activity") + panel.rowsOf("activity_steps") + panel.rowsOf("activity_output"); strings.Contains(activityText, newDatabasePassword) {
		t.Errorf("Activity holds the password: %s", activityText)
	}
}

// Rule: "Delete selected" on 109 removes the ticked users in one job, an Activity entry for the
// database, and the rows go; the database may be left without users.
func TestDeleteDatabaseUsers(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	panel.addDatabaseUserRow("alice_report", "alice_shop", true)
	asked, count := panel.rootService.requests(), len(panel.logged())
	wantRedirect(t, alice.post(deleteShopUsersRoute, nil), shopRoute)
	wantRedirect(t, alice.post(deleteShopUsersRoute, ticked("alice_shop", "alice_report")), shopRoute+"?notice=database-users-deleted")
	if got := panel.changesAskedSince(asked); got != "remove database users alice_report+alice_shop of alice" {
		t.Errorf("the root service was asked %q", got)
	}
	wantLoggedNext(t, panel, count, "deleting database users", did("Delete database users of alice_shop", "alice", "alice"))
	if rows := panel.rowsOf("database_users") + panel.rowsOf("databases"); rows != "alice_shop alice 0\n" {
		t.Errorf("the rows are %q", rows)
	}
}

// Rule: a ticked user of another database or another account refuses the whole request with 403;
// more than 100 ticked rows are refused; a delete that failed shows 109 again with the reason and
// leaves the rows.
func TestDeleteDatabaseUsersRefusals(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop", "blog")
	if _, err := panel.database.Exec("INSERT INTO databases (name, username, not_finished) VALUES ('bobby_shop', 'bobby', 0)"); err != nil {
		t.Fatal(err)
	}
	panel.addDatabaseUserRow("bobby_shop", "bobby_shop", false)
	before, asked := panel.state(), panel.rootService.requests()
	for _, fields := range []url.Values{ticked("alice_shop", "alice_blog"), ticked("alice_shop", "bobby_shop"), ticked("alice_nosuch")} {
		wantStatus(t, alice.post(deleteShopUsersRoute, fields), http.StatusForbidden)
	}
	var many []string
	for number := range 101 {
		many = append(many, fmt.Sprintf("alice_u%d", number))
	}
	tooMany := alice.post(deleteShopUsersRoute, ticked(many...))
	wantStatus(t, tooMany, statusRefusedForm)
	wantAll(t, tooMany.Body.String(), "Tick at most 100 rows at a time.")
	if panel.state() != before || panel.changesAskedSince(asked) != "" {
		t.Errorf("a refused delete changed what is stored or asked the root service %q", panel.changesAskedSince(asked))
	}

	panel.rootService.failRemoveDatabaseUsers = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	failed := alice.post(deleteShopUsersRoute, ticked("alice_shop"))
	wantStatus(t, failed, http.StatusInternalServerError)
	wantAll(t, failed.Body.String(), failureMessageMark, "The database server did not finish the change; see Activity.", rowOf("alice_shop")+` aria-label="Select alice_shop" checked>`)
	if rows := panel.rowsOf("database_users"); !strings.Contains(rows, "alice_shop alice_shop 0") {
		t.Errorf("the rows are %q", rows)
	}
}

// Rule: the pages are the session's account's: without a session they send to sign-in; another
// account's database or user, a user of another database and a user that is not finished answer
// 403, and nothing is stored or asked of the root service.
func TestDatabaseUserPagesBySession(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDatabases("shop", "blog")
	panel.addDatabaseUserRow("alice_half", "alice_shop", true)
	before, asked := panel.state(), panel.rootService.requests()
	nobody := panel.visitorAs(noSession)
	for _, path := range []string{shopRoute, createShopUserRoute, shopPasswordRoute} {
		wantRedirect(t, nobody.get(path), "/sign-in")
	}
	for _, path := range []string{createShopUserRoute, shopPasswordRoute, deleteShopUsersRoute} {
		wantRedirect(t, nobody.post(path, databaseUserFields("x")), "/sign-in")
	}

	hostco := panel.visitorAs("hostco")
	for _, path := range []string{shopRoute, createShopUserRoute, shopPasswordRoute, databasesRoute + "/hostco_nosuch"} {
		wantStatus(t, hostco.get(path), http.StatusForbidden)
	}
	for _, path := range []string{createShopUserRoute, shopPasswordRoute, deleteShopUsersRoute} {
		wantStatus(t, hostco.post(path, with(databaseUserFields("x"), "ticked", "alice_shop")), http.StatusForbidden)
	}
	alice := panel.visitorAs("alice")
	for _, path := range []string{shopRoute + "/users/alice_blog/password", shopRoute + "/users/alice_half/password", shopRoute + "/users/alice_nosuch/password"} {
		wantStatus(t, alice.get(path), http.StatusForbidden)
		wantStatus(t, alice.post(path, url.Values{"password": {newDatabasePassword}}), http.StatusForbidden)
	}
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("refused requests changed what is stored or asked the root service %q", panel.askedSince(asked))
	}
}

// Rule: the server's log never holds a database password, also when a change fails. Not
// parallel: it reads the log of the whole program.
func TestDatabaseUserPasswordIsNotLogged(t *testing.T) {
	var written bytes.Buffer
	log.SetOutput(&written)
	defer log.SetOutput(os.Stderr)
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	panel.rootService.failCreateDatabaseUser = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	panel.rootService.failSetDatabasePassword = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	wantStatus(t, alice.post(createShopUserRoute, databaseUserFields("report")), http.StatusInternalServerError)
	wantStatus(t, alice.post(shopPasswordRoute, url.Values{"password": {newDatabasePassword}}), http.StatusInternalServerError)
	if !strings.Contains(written.String(), "a change of a user of the database alice_shop of alice failed") ||
		strings.Contains(written.String(), databasePassword) || strings.Contains(written.String(), newDatabasePassword) {
		t.Errorf("the log is %q, want the failures without the passwords", written.String())
	}
}
