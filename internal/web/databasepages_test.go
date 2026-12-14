package web

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"serverpanel/internal/activity"
	"serverpanel/internal/rootapi"
)

const (
	databasesRoute       = "/user/databases"
	createDatabaseRoute  = databasesRoute + "/create"
	deleteDatabasesRoute = databasesRoute + "/delete"
	databasePassword     = "Corr3ct-horse-battery"
)

func databaseFields(name, user string) url.Values {
	return url.Values{"name": {name}, "user": {user}, "password": {databasePassword}}
}

// aliceWithDatabases is alice with the databases created through 108, each with a user of its
// own name.
func (panel *testPanel) aliceWithDatabases(names ...string) *visitor {
	panel.t.Helper()
	alice := panel.visitorAs("alice")
	for _, name := range names {
		wantRedirect(panel.t, alice.post(createDatabaseRoute, databaseFields(name, name)), databasesRoute+"/alice_"+name+"?notice=database-created")
	}
	return alice
}

// changesAskedSince is what the root service was asked to change after it had been asked before:
// reading sizes changes nothing.
func (panel *testPanel) changesAskedSince(before string) string {
	var changes []string
	for request := range strings.SplitSeq(panel.askedSince(before), ", ") {
		if request != "" && !strings.HasPrefix(request, "read databases") {
			changes = append(changes, request)
		}
	}
	return strings.Join(changes, ", ")
}

func (panel *testPanel) setDatabaseSize(name string, tables, bytes int64) {
	panel.rootService.lock.Lock()
	defer panel.rootService.lock.Unlock()
	panel.rootService.databaseSizes[name] = rootapi.DatabaseSize{Name: name, Tables: tables, Bytes: bytes}
}

// MySQL databases as drawn on 107: the line about the prefix, the two buttons, and per database
// its link, its number of users, its size and its last backup, without "Open phpMyAdmin". A
// database that is not finished has that label and no link; one MariaDB lacks is Missing.
func TestDatabasesPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop", "stats", "gone")
	if _, err := panel.database.Exec("INSERT INTO databases (name, username, not_finished) VALUES ('alice_half', 'alice', 1)"); err != nil {
		t.Fatal(err)
	}
	panel.setDatabaseSize("alice_shop", 14, 192937984)
	panel.setDatabaseSize("alice_stats", 1, 12288)

	page := alice.get(databasesRoute).Body.String()
	wantInOrder(t, page,
		`<a href="/user" class="pf-v6-c-breadcrumb__link">User level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">MySQL databases</h1>`,
		"Database and user names start with the account name: alice_",
		`href="/user/databases/create"`, "Create new database",
		`formaction="/user/databases/delete"`, "Delete selected",
		"1 - 4 of 4",
		"Database", "Number of users", "Size", "Last backup",
		rowOf("alice_gone"), cellOf("Database", `<a href="/user/databases/alice_gone">alice_gone</a>`), cellOf("Number of users", "1"),
		cellOf("Size", statusLabel("pf-m-red", "Missing")), cellOf("Last backup", "Never"),
		rowOf("alice_half"), cellOf("Database", "alice_half"), cellOf("Number of users", "0"), cellOf("Size", statusLabel("pf-m-red", "Not finished")),
		rowOf("alice_shop"), cellOf("Database", `<a href="/user/databases/alice_shop">alice_shop</a>`), cellOf("Size", "184 MB in 14 tables"),
		rowOf("alice_stats"), cellOf("Size", "12 KB in 1 table"),
	)
	wantNone(t, page, "phpMyAdmin", sizesNotAnswered, `href="/user/databases/alice_half"`)
}

// Rule: when the database server gives no sizes the rows are listed without them, with the line.
func TestDatabasesPageWithoutSizes(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	panel.rootService.failReadDatabases = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	answer := alice.get(databasesRoute)
	wantStatus(t, answer, http.StatusOK)
	wantInOrder(t, answer.Body.String(), rowOf("alice_shop"), cellOf("Size", ""), sizesNotAnswered)
}

// Rule: the columns sort, as milestone 2's lists do.
func TestDatabasesPageSortsBySize(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("big", "small")
	panel.setDatabaseSize("alice_big", 3, 1<<30)
	panel.setDatabaseSize("alice_small", 1, 1024)
	wantInOrder(t, alice.get(databasesRoute+"?sort=size").Body.String(), rowOf("alice_small"), rowOf("alice_big"))
	wantInOrder(t, alice.get(databasesRoute+"?sort=size&desc=1").Body.String(), rowOf("alice_big"), rowOf("alice_small"))
}

// Create new database as drawn on 108: each name with the session's prefix as fixed text in front
// of its box, and the two helper texts.
func TestCreateDatabasePage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	wantInOrder(t, panel.visitorAs("alice").get(createDatabaseRoute).Body.String(),
		`<a href="/user/databases" class="pf-v6-c-breadcrumb__link">MySQL databases</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create new database</h1>`,
		`action="/user/databases/create"`,
		"Database name", `<span class="panel-before-control">alice_</span>`, `name="name" value="" autocomplete="off" required`,
		"Database username", `<span class="panel-before-control">alice_</span>`, `name="user" value="" autocomplete="off" required`,
		"May be the same as the database name.",
		"Username password", `<input type="password" id="field-password" name="password" autocomplete="new-password" required`,
		"Not the password of the panel.",
		"Create", `href="/user/databases"`, "Cancel",
	)
}

// Rule: Create asks the root service for the session's account, whatever the form says of a
// username, with the session's prefix in front of each name; a name carrying another account's
// prefix becomes part of the name. The browser goes on to 109 of the new database.
func TestCreateDatabase(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.visitorAs("alice")
	asked := panel.rootService.requests()
	fields := databaseFields("hostco_shop", "shop")
	fields.Set("username", "hostco")
	wantRedirect(t, alice.post(createDatabaseRoute, fields), "/user/databases/alice_hostco_shop?notice=database-created")
	if got := panel.askedSince(asked); got != "create database alice_hostco_shop with alice_shop of alice" {
		t.Errorf("creating asked the root service %q", got)
	}
	wantLogged(t, panel, "creating a database", did("Create database alice_hostco_shop", "alice", "alice"))
	if rows := panel.rowsOf("databases") + panel.rowsOf("database_users"); rows != "alice_hostco_shop alice 0\nalice_shop alice_hostco_shop 0\n" {
		t.Errorf("the rows are %q", rows)
	}
}

// Rule: a refused form comes back with the reason at its field, the names as typed and escaped,
// no password, and nothing stored or asked.
func TestCreateDatabaseRefusals(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	before, asked := panel.state(), panel.rootService.requests()
	const nameRule = "Give 1 to 32 lower-case letters, digits and _."
	for _, refused := range []struct {
		fields       url.Values
		field, error string
	}{
		{databaseFields("shop", "other"), "name", "This account has a database of that name already."},
		{databaseFields("blog", "shop"), "user", "This account has a database user of that name already."},
		{databaseFields(`<script>x</script>`, "blog"), "name", nameRule},
		{databaseFields("Blog", "blog"), "name", nameRule},
		{databaseFields("blog", strings.Repeat("b", 33)), "user", nameRule},
		{with(databaseFields("blog", "blog"), "password", "short"), "password", "A password has 12 to 128 characters."},
	} {
		answer := alice.post(createDatabaseRoute, refused.fields)
		wantStatus(t, answer, statusRefusedForm)
		page := answer.Body.String()
		wantAll(t, page, fieldErrorMark(refused.field), refused.error, `<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Create new database</h1>`)
		wantNone(t, page, "<script>x", databasePassword)
	}
	wantAll(t, alice.post(createDatabaseRoute, databaseFields(`<b>`, "blog")).Body.String(), `name="name" value="&lt;b&gt;"`, `name="user" value="blog"`)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused database changed what is stored or asked the root service %q", panel.askedSince(asked))
	}
	wantStatus(t, alice.post(createDatabaseRoute, url.Values{"name": {"a", "b"}, "user": {"blog"}, "password": {databasePassword}}), http.StatusBadRequest)
}

// setDatabasesLimit gives alice a MySQL databases limit: a number, or "" for unlimited.
func (panel *testPanel) setDatabasesLimit(limit string) {
	panel.t.Helper()
	value := `json('{"Unlimited":true,"Value":0}')`
	if limit != "" {
		value = `json('{"Unlimited":false,"Value":` + limit + `}')`
	}
	if _, err := panel.database.Exec(`UPDATE accounts SET limits = json_set(limits, '$.MySQLDatabases', ` + value + `) WHERE username = 'alice'`); err != nil {
		panel.t.Fatal(err)
	}
}

// Rule: the MySQL databases limit refuses the database beyond it, unfinished ones counted, with
// nothing stored or asked; the home page leads to 107 and shows the real count, "2 of 2" or "2"
// without a limit; Statistics / logs has the row with "-" for the domain.
func TestDatabasesLimitAndCounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDomains("alice.example.org")
	wantRedirect(t, alice.post(createDatabaseRoute, databaseFields("shop", "shop")), databasesRoute+"/alice_shop?notice=database-created")
	if _, err := panel.database.Exec("INSERT INTO databases (name, username, not_finished) VALUES ('alice_half', 'alice', 1)"); err != nil {
		t.Fatal(err)
	}
	panel.setDatabasesLimit("2")
	before, asked := panel.state(), panel.rootService.requests()
	refused := alice.post(createDatabaseRoute, databaseFields("more", "more"))
	wantStatus(t, refused, statusRefusedForm)
	wantAll(t, refused.Body.String(), formErrorMark, "This account has as many databases as its package allows.", `name="name" value="more"`)
	wantNone(t, refused.Body.String(), databasePassword)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a database beyond the limit changed what is stored or asked the root service %q", panel.askedSince(asked))
	}

	const databasesFigure = `<span class="pf-v6-c-description-list__text">Databases</span>`
	wantInOrder(t, alice.get("/user").Body.String(),
		`<a href="/user/domains/alice.example.org/subdomains">Subdomains</a>`, `<a href="/user/databases">MySQL databases</a>`,
		databasesFigure, `<div class="pf-v6-c-description-list__text">2 of 2</div>`)
	wantInOrder(t, alice.get(statisticsPath).Body.String(),
		cellOf("Setting", "Subdomains"),
		cellOf("Setting", "MySQL databases"), cellOf("alice.example.org", "-"), cellOf("Whole account", "2"), cellOf("Maximum usage", "2"),
		cellOf("Setting", "Domain pointers"),
	)

	panel.setDatabasesLimit("")
	wantInOrder(t, alice.get("/user").Body.String(), databasesFigure, `<div class="pf-v6-c-description-list__text">2</div>`)
	wantInOrder(t, alice.get(statisticsPath).Body.String(), cellOf("Setting", "MySQL databases"), cellOf("Whole account", "2"), cellOf("Maximum usage", "Unlimited"))
}

// Rule: an answer of the root service that nothing was changed shows the form again with the
// sentence for its code and stores nothing; a create that failed is undone, and when the undo
// fails too the database is listed as not finished. A code the stand-in invents reads as failed.
func TestCreateDatabaseThatTheServerDidNotDo(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name             string
		create, remove   error
		status           int
		sentence         string
		asked, leftOver  string
		isListedAsFailed bool
	}{
		{"exists", &rootapi.RefusedError{Reason: rootapi.CodeExists}, nil, statusRefusedForm,
			"The database server already has a database or a user of that name.", "create database alice_shop with alice_shop of alice", "", false},
		{"unreachable", &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}, nil, http.StatusInternalServerError,
			"The database server could not be reached.", "create database alice_shop with alice_shop of alice", "", true},
		{"failed and undone", &rootapi.RefusedError{Reason: rootapi.CodeFailed}, nil, http.StatusInternalServerError,
			"The database server did not finish the change; see Activity.",
			"create database alice_shop with alice_shop of alice, remove database alice_shop with alice_shop of alice", "", true},
		{"an invented code", &rootapi.RefusedError{Reason: "melted"}, nil, http.StatusInternalServerError,
			"The database server did not finish the change; see Activity.",
			"create database alice_shop with alice_shop of alice, remove database alice_shop with alice_shop of alice", "", true},
		{"failed and not undone", &rootapi.RefusedError{Reason: rootapi.CodeFailed}, &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}, http.StatusInternalServerError,
			"The database server did not finish the change; see Activity. The database is listed as not finished: delete it.",
			"create database alice_shop with alice_shop of alice, remove database alice_shop with alice_shop of alice", "alice_shop alice 1\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			panel := newPopulatedPanel(t)
			panel.rootService.failCreateDatabase, panel.rootService.failRemoveDatabase = test.create, test.remove
			alice := panel.visitorAs("alice")
			asked := panel.rootService.requests()
			answer := alice.post(createDatabaseRoute, databaseFields("shop", "shop"))
			wantStatus(t, answer, test.status)
			page := answer.Body.String()
			wantAll(t, page, test.sentence, `name="name" value="shop"`)
			wantNone(t, page, databasePassword)
			if got := panel.askedSince(asked); got != test.asked {
				t.Errorf("the root service was asked %q, want %q", got, test.asked)
			}
			if rows := panel.rowsOf("databases"); rows != test.leftOver {
				t.Errorf("the rows left are %q, want %q", rows, test.leftOver)
			}
			if test.isListedAsFailed && !strings.Contains(fmt.Sprint(panel.logged()), string(activity.Failed)) {
				t.Errorf("Activity shows no failed job: %+v", panel.logged())
			}
			if activityText := panel.rowsOf("activity") + panel.rowsOf("activity_steps") + panel.rowsOf("activity_output"); strings.Contains(activityText, databasePassword) {
				t.Errorf("Activity holds the password: %s", activityText)
			}
		})
	}
}

// Rule (drawing 148): "Delete selected" asks for a typed word before anything goes: the name of
// the one ticked database, or "delete" for several; only the right word deletes, each database as
// an Activity entry of its own with the users of its rows.
func TestDeleteDatabasesAsksForTheWord(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop", "blog", "wiki")
	if _, err := panel.database.Exec("INSERT INTO database_users (name, database, not_finished) VALUES ('alice_report', 'alice_shop', 0)"); err != nil {
		t.Fatal(err)
	}
	before, asked := panel.state(), panel.rootService.requests()
	wantRedirect(t, alice.post(deleteDatabasesRoute, nil), databasesRoute)

	question := alice.post(deleteDatabasesRoute, ticked("alice_shop"))
	wantStatus(t, question, http.StatusOK)
	wantInOrder(t, question.Body.String(),
		rowOf("alice_shop")+` aria-label="Select alice_shop" checked>`,
		typedConfirmDialog,
		"Delete database alice_shop?",
		`<form class="pf-v6-c-form" id="confirm-typed-form" method="post" action="/user/databases/delete">`,
		`<input type="hidden" name="ticked" value="alice_shop">`,
		"Deletes the database, its 2 users and everything stored in it. This cannot be undone.",
		"Type alice_shop to confirm",
		`<button class="pf-v6-c-button pf-m-danger" type="submit" form="confirm-typed-form">`, "Delete database",
	)
	for _, word := range []string{"", "delete", "Alice_shop", "alice_blog"} {
		wrong := alice.post(deleteDatabasesRoute, url.Values{"ticked": {"alice_shop"}, "confirmation": {word}})
		wantStatus(t, wrong, statusRefusedForm)
		wantAll(t, wrong.Body.String(), typedConfirmDialog, fieldErrorMark("confirmation"), "That is not alice_shop.")
	}
	several := alice.post(deleteDatabasesRoute, ticked("alice_shop", "alice_blog"))
	wantStatus(t, several, http.StatusOK)
	wantInOrder(t, several.Body.String(), typedConfirmDialog, "Delete 2 databases?",
		"Deletes the 2 databases, their 3 users and everything stored in them. This cannot be undone.",
		"Type delete to confirm", "Delete databases")
	wrongForSeveral := alice.post(deleteDatabasesRoute, url.Values{"ticked": {"alice_shop", "alice_blog"}, "confirmation": {"alice_shop"}})
	wantStatus(t, wrongForSeveral, statusRefusedForm)
	if panel.state() != before || panel.changesAskedSince(asked) != "" {
		t.Fatalf("asking for the word changed what is stored or the database server: %s", panel.changesAskedSince(asked))
	}

	count := len(panel.logged())
	wantRedirect(t, alice.post(deleteDatabasesRoute, confirmedDelete("alice_shop", "alice_blog")), databasesRoute+"?notice=databases-deleted")
	want := "remove database alice_blog with alice_blog of alice, remove database alice_shop with alice_report+alice_shop of alice"
	if got := panel.changesAskedSince(asked); got != want {
		t.Errorf("the root service was asked %q, want %q", got, want)
	}
	wantLoggedNext(t, panel, count, "deleting databases", did("Delete database alice_blog", "alice", "alice"), did("Delete database alice_shop", "alice", "alice"))
	if rows := panel.rowsOf("databases") + panel.rowsOf("database_users"); rows != "alice_wiki alice 0\nalice_wiki alice_wiki 0\n" {
		t.Errorf("the rows left are %q", rows)
	}
}

// Rule: a ticked row of another account, or one nobody has, refuses the whole request with 403
// before anything changes or is asked; more than 100 ticked rows are refused.
func TestDeleteDatabasesRefusesRowsOfOthers(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	if _, err := panel.database.Exec("INSERT INTO databases (name, username, not_finished) VALUES ('bobby_shop', 'bobby', 0)"); err != nil {
		t.Fatal(err)
	}
	before, asked := panel.state(), panel.rootService.requests()
	for _, fields := range []url.Values{
		ticked("alice_shop", "bobby_shop"),
		confirmedDelete("alice_shop", "bobby_shop"),
		confirmedDelete("bobby_shop"),
		confirmedDelete("alice_nosuch"),
		confirmedDelete("alice_shop", "create"),
	} {
		wantStatus(t, alice.post(deleteDatabasesRoute, fields), http.StatusForbidden)
	}
	var many []string
	for number := range 101 {
		many = append(many, fmt.Sprintf("alice_d%d", number))
	}
	tooMany := alice.post(deleteDatabasesRoute, confirmedDelete(many...))
	wantStatus(t, tooMany, statusRefusedForm)
	wantAll(t, tooMany.Body.String(), "Tick at most 100 rows at a time.")
	if panel.state() != before || panel.changesAskedSince(asked) != "" {
		t.Errorf("a refused delete changed what is stored or asked the root service %q", panel.changesAskedSince(asked))
	}
}

// Rule: a delete that failed shows the list again with the reason and leaves the rows.
func TestDeleteDatabasesThatFailed(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithDatabases("shop")
	panel.rootService.failRemoveDatabase = &rootapi.RefusedError{Reason: rootapi.CodeNotPanelMade}
	answer := alice.post(deleteDatabasesRoute, confirmedDelete("alice_shop"))
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), failureMessageMark, "The database server holds something under this account&#39;s name that the panel did not make.", rowOf("alice_shop"))
	if rows := panel.rowsOf("databases"); rows != "alice_shop alice 0\n" {
		t.Errorf("the rows are %q", rows)
	}
}

// Rule: the pages are the session's account's: without a session they send to sign-in, and a
// reseller at User level sees its own databases and none of its user's.
func TestDatabasePagesBySession(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.aliceWithDatabases("shop")
	before, asked := panel.state(), panel.rootService.requests()
	nobody := panel.visitorAs(noSession)
	for _, path := range []string{databasesRoute, createDatabaseRoute} {
		wantRedirect(t, nobody.get(path), "/sign-in")
	}
	for _, path := range []string{createDatabaseRoute, deleteDatabasesRoute} {
		wantRedirect(t, nobody.post(path, confirmedDelete("alice_shop")), "/sign-in")
	}
	hostco := panel.visitorAs("hostco")
	page := hostco.get(databasesRoute).Body.String()
	wantAll(t, page, "Database and user names start with the account name: hostco_", "0 of 0")
	wantNone(t, page, "alice_shop")
	wantStatus(t, hostco.post(deleteDatabasesRoute, confirmedDelete("alice_shop")), http.StatusForbidden)
	if panel.state() != before || panel.changesAskedSince(asked) != "" {
		t.Errorf("requests of other sessions changed what is stored or asked the root service %q", panel.changesAskedSince(asked))
	}
}

// Rule: the server's log never holds a database password, also when a create fails. Not parallel:
// it reads the log of the whole program.
func TestDatabasePasswordIsNotLogged(t *testing.T) {
	var written bytes.Buffer
	log.SetOutput(&written)
	defer log.SetOutput(os.Stderr)
	panel := newPopulatedPanel(t)
	panel.rootService.failCreateDatabase = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	panel.rootService.failRemoveDatabase = errors.New("the socket closed")
	wantStatus(t, panel.visitorAs("alice").post(createDatabaseRoute, databaseFields("shop", "shop")), http.StatusInternalServerError)
	if !strings.Contains(written.String(), "a database of alice was not created") || strings.Contains(written.String(), databasePassword) {
		t.Errorf("the log is %q, want the failure without the password", written.String())
	}
}
