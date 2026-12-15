package web

import (
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"serverpanel/internal/api"
	"serverpanel/internal/rootapi"
)

// rowOf is how a list marks the row of this key, with its tick box.
func rowOf(key string) string {
	return `name="ticked" value="` + key + `"`
}

func TestAccountLists(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	tests := []struct {
		session string
		path    string
		listed  []string
		wanted  []string
		absent  []string
	}{
		{
			"boss", "/admin/admins", []string{"boss", "second"},
			[]string{"boss@example.com", `href="/admin/admins/create"`, "Create admin", `<span class="pf-v6-c-table__text">Admin</span>`, `<span class="pf-v6-c-table__text">E-mail</span>`},
			[]string{`href="/admin/admins/boss"`},
		},
		{
			"second", "/admin/resellers", []string{"hostco", "webhaus"},
			[]string{`<a href="/admin/resellers/hostco">hostco</a>`, resellerPackage, `<span class="pf-v6-c-table__text">Reseller</span>`, `<span class="pf-v6-c-table__text">Package</span>`},
			[]string{"Create reseller"},
		},
		{
			"boss", "/admin/users", []string{"alice", "bobby", "carol"},
			[]string{">hostco</td>", ">webhaus</td>", ">boss</td>", `<span class="pf-v6-c-table__text">User</span>`, `<span class="pf-v6-c-table__text">Reseller</span>`},
			[]string{`href="/admin/users/alice"`, `href="/reseller/users/alice"`},
		},
		{
			"hostco", "/reseller/users", []string{"alice"},
			[]string{`<a href="/reseller/users/alice">alice</a>`, userPackage, `<a class="pf-v6-c-button pf-m-link" href="/reseller/passwords">`},
			nil,
		},
		{"webhaus", "/reseller/users", []string{"bobby"}, []string{webhausPackage}, nil},
		{"boss", "/reseller/users", []string{"carol"}, []string{bossUserPackage}, nil},
		{"second", "/reseller/users", nil, nil, nil},
	}
	everyAccount := []string{"boss", "second", "hostco", "webhaus", "alice", "bobby", "carol"}
	for _, test := range tests {
		html := panel.visitorAs(test.session).get(test.path).Body.String()
		for _, username := range everyAccount {
			if strings.Contains(html, rowOf(username)) != contains(test.listed, username) {
				t.Errorf("%s as %s: the row of %s is there or missing by mistake", test.path, test.session, username)
			}
		}
		wantAll(t, html, test.wanted...)
		wantAll(t, html,
			`formaction="`+test.path+`/suspend"`, "Suspend / unsuspend",
			`<button class="pf-v6-c-button pf-m-danger pf-m-secondary" type="submit" form="ticked-rows" formaction="`+test.path+`/delete">`,
			`<form id="ticked-rows" method="post">`, `<span class="pf-v6-c-table__text">Status</span>`,
		)
		wantNone(t, contentOf(t, html), test.absent...)
		// The question is only asked in answer to Delete.
		wantNone(t, html, "<dialog")
	}
}

// The states a list shows, and that an account that was not finished can be deleted there.
func TestListShowsTheStateOfAnAccount(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	wantRedirect(t, asBoss.post("/admin/users/suspend", url.Values{"ticked": {"alice"}}), "/admin/users?notice=accounts-suspended")
	// What a stop of the panel in the middle of creating bobby would leave behind.
	if _, err := panel.database.Exec("UPDATE accounts SET not_finished = 1 WHERE username = 'bobby'"); err != nil {
		t.Fatal(err)
	}
	// What the count leaves when it suspends carol for her bandwidth.
	if _, err := panel.database.Exec("UPDATE accounts SET suspended = 1 WHERE username = 'carol'"); err != nil {
		t.Fatal(err)
	}
	if _, err := panel.database.Exec("INSERT INTO bandwidth_suspensions (username, month, lifted) VALUES ('carol', '2026-12', 0)"); err != nil {
		t.Fatal(err)
	}

	html := asBoss.get("/admin/users").Body.String()
	statusOfRow := regexp.MustCompile(`(?s)value="(\w+)" aria-label.*?data-label="Status">.*?__text">([^<]+)<`)
	shown := map[string]string{}
	for _, match := range statusOfRow.FindAllStringSubmatch(html, -1) {
		shown[match[1]] = match[2]
	}
	want := map[string]string{"alice": "Suspended", "bobby": "Not finished", "carol": "Suspended (bandwidth)"}
	for username, status := range want {
		if shown[username] != status {
			t.Errorf("%s is shown as %q, want %q", username, shown[username], status)
		}
	}

	asked := panel.rootService.requests()
	wantRedirect(t, asBoss.post("/admin/users/delete", confirmedDelete("bobby")), "/admin/users?notice=accounts-deleted")
	if panel.hasAccount("bobby") {
		t.Error("the account that was not finished is still there")
	}
	if since := panel.askedSince(asked); since != "remove crontab of bobby, remove all ftp of bobby, delete bobby" {
		t.Errorf("the root service was asked %q, want the crontab, the FTP accounts and then the system user of bobby removed", since)
	}
}

func TestSuspendTurnsTheMarkAround(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asAlice := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("alice")
	suspended := func(username string) bool { return panel.account(username).Suspended }

	// hostco suspends its own user; then boss suspends hostco and webhaus in one request.
	wantRedirect(t, asHostco.post("/reseller/users/suspend", url.Values{"ticked": {"alice"}}), "/reseller/users?notice=accounts-suspended")
	wantRedirect(t, asAlice.get("/user"), "/sign-in")
	wantRedirect(t, asBoss.post("/admin/resellers/suspend", url.Values{"ticked": {"hostco", "webhaus"}}), "/admin/resellers?notice=accounts-suspended")
	if !suspended("alice") || !suspended("hostco") || !suspended("webhaus") || suspended("bobby") {
		t.Fatal("suspending did not mark exactly alice, hostco and webhaus")
	}
	wantRedirect(t, asHostco.get("/reseller"), "/sign-in")
	wantRedirect(t, asHostco.post("/reseller/users/suspend", url.Values{"ticked": {"alice"}}), "/sign-in")
	if panel.canSignIn("hostco") || panel.canSignIn("bobby") {
		t.Error("a suspended reseller, or a user of one, can sign in")
	}

	// The same button on the same row takes the mark away again. alice was suspended on its
	// own and stays out.
	wantRedirect(t, asBoss.post("/admin/resellers/suspend", url.Values{"ticked": {"hostco"}}), "/admin/resellers?notice=accounts-suspended")
	if suspended("hostco") || !suspended("webhaus") || !suspended("alice") {
		t.Fatal("unsuspending hostco did not take the mark from hostco alone")
	}
	if !panel.canSignIn("hostco") || panel.canSignIn("alice") {
		t.Error("after unsuspending hostco: hostco must get in, alice must not")
	}

	// A name ticked twice counts once, and no ticked row at all is no error.
	wantRedirect(t, asBoss.post("/admin/users/suspend", url.Values{"ticked": {"carol", "carol"}}), "/admin/users?notice=accounts-suspended")
	if !suspended("carol") {
		t.Error("a row ticked twice was turned around twice")
	}
	before := panel.state()
	wantRedirect(t, asBoss.post("/admin/users/suspend", nil), "/admin/users")
	wantRedirect(t, asBoss.post("/admin/users/delete", nil), "/admin/users")
	if panel.state() != before {
		t.Error("a request without ticked rows changed what is stored")
	}
	// Accounts without domains have no sites to write, but every account has FTP, its own
	// mailbox and a crontab: each one kept out has its FTP accounts and its mailbox locked and its
	// crontab removed and then its processes ended, the users of a suspended reseller with it, and
	// each that is let in again has them unlocked; without cron jobs it gets no crontab. alice
	// stays locked.
	want := "lock ftp of alice locked=true, lock mailbox of alice locked=true, remove crontab of alice, end processes of alice, " +
		"lock ftp of hostco locked=true, lock ftp of alice locked=true, lock mailbox of hostco locked=true, lock mailbox of alice locked=true, " +
		"remove crontab of hostco, remove crontab of alice, end processes of hostco, end processes of alice, " +
		"lock ftp of webhaus locked=true, lock ftp of bobby locked=true, lock mailbox of webhaus locked=true, lock mailbox of bobby locked=true, " +
		"remove crontab of webhaus, remove crontab of bobby, end processes of webhaus, end processes of bobby, " +
		"lock ftp of hostco locked=false, lock ftp of alice locked=true, lock mailbox of hostco locked=false, lock mailbox of alice locked=true, " +
		"remove crontab of alice, end processes of alice, " +
		"lock ftp of carol locked=true, lock mailbox of carol locked=true, remove crontab of carol, end processes of carol"
	if asked := panel.rootService.requests(); asked != want {
		t.Errorf("suspending asked the root service\n%s, want\n%s", asked, want)
	}
}

func TestDeleteAccounts(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asWebhaus, asAlice := panel.visitorAs("boss"), panel.visitorAs("webhaus"), panel.visitorAs("alice")

	// A reseller goes with its users, each system user before the row; its packages go too.
	wantRedirect(t, asBoss.post("/admin/resellers/delete", confirmedDelete("hostco")), "/admin/resellers?notice=accounts-deleted")
	if panel.hasAccount("hostco") || panel.hasAccount("alice") {
		t.Error("deleting hostco left hostco or its user alice")
	}
	if asked := panel.rootService.requests(); asked != "remove crontab of alice, remove all ftp of alice, delete alice, remove crontab of hostco, remove all ftp of hostco, delete hostco" {
		t.Errorf("the root service was asked %q, want alice removed and then hostco, each after its crontab and its FTP accounts", asked)
	}
	wantRedirect(t, asAlice.get("/user"), "/sign-in")
	if strings.Contains(panel.rowsOf("packages"), "hostco") {
		t.Error("the packages of the deleted reseller are still there")
	}

	wantRedirect(t, asWebhaus.post("/reseller/users/delete", confirmedDelete("bobby")), "/reseller/users?notice=accounts-deleted")
	wantRedirect(t, asBoss.post("/admin/admins/delete", confirmedDelete("second")), "/admin/admins?notice=accounts-deleted")
	wantRedirect(t, asBoss.post("/admin/users/delete", confirmedDelete("carol")), "/admin/users?notice=accounts-deleted")
	for _, username := range []string{"bobby", "second", "carol"} {
		if panel.hasAccount(username) {
			t.Errorf("%s was not deleted", username)
		}
	}
	if !panel.hasAccount("boss") || !panel.hasAccount("webhaus") {
		t.Error("an account nobody ticked is gone")
	}
	if asked := panel.rootService.requests(); asked != "remove crontab of alice, remove all ftp of alice, delete alice, "+
		"remove crontab of hostco, remove all ftp of hostco, delete hostco, remove crontab of bobby, remove all ftp of bobby, delete bobby, "+
		"remove crontab of second, remove all ftp of second, delete second, remove crontab of carol, remove all ftp of carol, delete carol" {
		t.Errorf("the root service was asked %q", asked)
	}
}

// Rules 9 and 10: one name the session may not touch refuses the whole request.
func TestMixedSelectionChangesNothing(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	before := panel.state()
	tests := []struct {
		session string
		path    string
		ticked  []string
	}{
		{"boss", "/admin/admins/suspend", []string{"second", "boss"}},
		{"boss", "/admin/admins/delete", []string{"second", "boss"}},
		{"boss", "/admin/admins/delete", []string{"boss", "second"}},
		{"boss", "/admin/resellers/suspend", []string{"hostco", "nosuch"}},
		{"boss", "/admin/resellers/delete", []string{"hostco", "webhaus", "boss"}},
		{"boss", "/admin/users/suspend", []string{"alice", ""}},
		{"boss", "/admin/users/delete", []string{"alice", "bobby", "Alice"}},
		{"second", "/admin/resellers/delete", []string{"hostco", "second"}},
		{"hostco", "/reseller/users/suspend", []string{"alice", "bobby"}},
		{"hostco", "/reseller/users/suspend", []string{"bobby", "alice"}},
		{"hostco", "/reseller/users/delete", []string{"alice", "bobby"}},
		{"hostco", "/reseller/users/delete", []string{"alice", "carol"}},
		{"hostco", "/reseller/users/delete", []string{"alice", "hostco"}},
		{"hostco", "/reseller/users/delete", []string{"alice", "webhaus"}},
		{"hostco", "/reseller/users/delete", []string{"alice", "boss"}},
		{"hostco", "/reseller/users/delete", []string{"alice", "nosuch"}},
		{"hostco", "/reseller/users/delete", []string{"alice", "alice "}},
		{"hostco", "/reseller/users/suspend", []string{"alice", ""}},
		// At Reseller level an admin reaches the users it created itself, and no others.
		{"boss", "/reseller/users/suspend", []string{"carol", "alice"}},
		{"boss", "/reseller/users/delete", []string{"carol", "alice"}},
		{"second", "/reseller/users/delete", []string{"carol"}},
	}
	visitors := map[string]*visitor{}
	for _, session := range []string{"boss", "second", "hostco"} {
		visitors[session] = panel.visitorAs(session)
	}
	for _, test := range tests {
		answer := visitors[test.session].post(test.path, url.Values{"ticked": test.ticked})
		if answer.Code != http.StatusForbidden {
			t.Errorf("%s as %s with %q: status %d, want 403", test.path, test.session, test.ticked, answer.Code)
		}
		if panel.state() != before {
			t.Fatalf("%s as %s with %q changed what is stored", test.path, test.session, test.ticked)
		}
	}
	if asked := panel.rootService.requests(); asked != "" {
		t.Errorf("a refused request reached the root service: %s", asked)
	}
}

// Rule 12 of milestone 6: a delete that would stop at the database server is refused before the
// first step of any account it removes, a reseller's users included.
func TestDeleteIsRefusedBeforeItsFirstStepWhileTheDatabaseServerCannotBeAsked(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asAlice := panel.visitorAs("alice")
	before := panel.state()
	panel.rootService.failCheckDatabaseLeftovers = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}

	answer := panel.visitorAs("boss").post("/admin/resellers/delete", confirmedDelete("hostco"))

	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), failureMessageMark, "alice cannot be deleted while the database server cannot be reached.")
	if panel.state() != before {
		t.Error("the refused delete changed what is stored")
	}
	if asked := panel.rootService.requests(); asked != "" {
		t.Errorf("the refused delete reached the root service: %s", asked)
	}
	wantStatus(t, asAlice.get("/user"), http.StatusOK)
}

// Rule 12 of milestone 6: a delete that would stop at a database the panel did not make is
// refused with the name of that database, before the first step.
func TestDeleteIsRefusedBeforeItsFirstStepWhileTheDatabaseServerHoldsAHandMadeDatabase(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	before := panel.state()
	panel.rootService.failCheckDatabaseLeftovers = &rootapi.RefusedError{Reason: rootapi.CodeNotPanelMade}
	panel.rootService.leftoversOutput = []string{"the database alice_handmade was not made by the panel"}

	answer := panel.visitorAs("boss").post("/admin/resellers/delete", confirmedDelete("hostco"))

	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), failureMessageMark, "alice cannot be deleted: the database alice_handmade was not made by the panel. The server&#39;s owner has to remove or rename it first.")
	if panel.state() != before {
		t.Error("the refused delete changed what is stored")
	}
	if asked := panel.rootService.requests(); asked != "" {
		t.Errorf("the refused delete reached the root service: %s", asked)
	}
}

// A refusal the person can do something about comes back as the list, with the reason in a
// message and the ticked rows still ticked.
func TestRefusedListRequestShowsWhy(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	before := panel.state()

	// boss still has accounts under it. second may delete admins, but not this one yet.
	answer := panel.visitorAs("second").post("/admin/admins/delete", url.Values{"ticked": {"boss"}})
	wantStatus(t, answer, statusRefusedForm)
	html := answer.Body.String()
	wantAll(t, html, failureMessageMark, "boss cannot be deleted", rowOf("boss")+` aria-label="Select boss" checked>`, "Create / modify admins")
	wantNone(t, html, rowOf("second")+` aria-label="Select second" checked>`)
	if panel.state() != before {
		t.Error("the refused delete changed what is stored")
	}
	if asked := panel.rootService.requests(); asked != "" {
		t.Errorf("the refused delete reached the root service: %s", asked)
	}
}

func TestStatusOf(t *testing.T) {
	tests := []struct {
		account api.ManagedAccount
		want    Status
	}{
		{api.ManagedAccount{}, Active},
		{api.ManagedAccount{Suspended: true}, Suspended},
		{api.ManagedAccount{Suspended: true, SuspendedForBandwidth: true}, SuspendedForBandwidth},
		{api.ManagedAccount{SuspendedForBandwidth: true}, Active},
		{api.ManagedAccount{NotFinished: true}, NotFinished},
		{api.ManagedAccount{NotFinished: true, Suspended: true}, NotFinished},
	}
	for _, test := range tests {
		if got := statusOf(test.account); got != test.want {
			t.Errorf("statusOf(%+v) = %q, want %q", test.account, got, test.want)
		}
	}
}

func TestAccountColumns(t *testing.T) {
	onPackage := api.ManagedAccount{Email: "alice@example.com", Creator: "hostco", Package: "Standard"}
	byHand := api.ManagedAccount{Creator: "hostco"}
	tests := []struct {
		column  listColumn[api.ManagedAccount]
		account api.ManagedAccount
		want    string
	}{
		{emailColumn, onPackage, "alice@example.com"},
		{packageColumn, onPackage, "Standard"},
		{packageColumn, byHand, handSetLimits},
		{creatorColumn, onPackage, "hostco"},
	}
	for _, test := range tests {
		if got := test.column.Cell(test.account); !reflect.DeepEqual(got, Cell{Text: test.want}) {
			t.Errorf("the cell of the column %q is %+v, want the text %q", test.column.Title, got, test.want)
		}
	}
}
