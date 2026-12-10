package web

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"serverpanel/internal/accounts"
)

// The populated panel, which the tests of the Admin and Reseller pages start from:
//
//	boss      admin, the first one    reseller packages Reseller_500 and Reseller_100, user package Direct
//	second    admin, made by boss     reseller package Basic
//	hostco    reseller, made by boss  on Reseller_500; user packages Standard and Starter
//	alice     user, made by hostco    on Standard
//	webhaus   reseller, made by boss  on Reseller_500; user package Small
//	bobby     user, made by webhaus   on Small
//	carol     user, made by boss at Reseller level, on Direct
//
// Reseller_100, Starter and Basic are packages no account has.
const (
	spareResellerPackage = "Reseller_100"
	spareUserPackage     = "Starter"
	secondsPackage       = "Basic"
	webhausPackage       = "Small"
	bossUserPackage      = "Direct"
)

// populated holds the database file of the populated panel. It is made once, because every
// account costs a real password hash; each test gets a copy of the file.
var populated struct {
	once     sync.Once
	database []byte
}

func newPopulatedPanel(t *testing.T) *testPanel {
	t.Helper()
	populated.once.Do(func() { populated.database = populatedDatabase(t) })
	if populated.database == nil {
		t.Fatal("the populated panel could not be made; the first test that asked for it says why")
	}
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, databaseFile), populated.database, 0o600); err != nil {
		t.Fatal(err)
	}
	return newTestPanelIn(t, folder)
}

func populatedDatabase(t *testing.T) []byte {
	t.Helper()
	ctx := context.Background()
	folder := t.TempDir()
	panel := newTestPanelIn(t, folder)
	boss := panel.addBoss()
	hostco := panel.addHostco(boss)
	panel.addAlice(hostco)
	panel.addPackage(boss, accounts.KindReseller, spareResellerPackage)
	panel.addPackage(boss, accounts.KindUser, bossUserPackage)
	panel.addPackage(hostco, accounts.KindUser, spareUserPackage)

	second, err := panel.service.CreateAdmin(ctx, boss, newAccount("second", ""))
	if err != nil {
		t.Fatal(err)
	}
	panel.addPackage(second, accounts.KindReseller, secondsPackage)
	webhaus, err := panel.service.CreateReseller(ctx, boss, newAccount("webhaus", resellerPackage))
	if err != nil {
		t.Fatal(err)
	}
	panel.addPackage(webhaus, accounts.KindUser, webhausPackage)
	if _, err := panel.service.CreateUser(ctx, webhaus, newAccount("bobby", webhausPackage)); err != nil {
		t.Fatal(err)
	}
	if _, err := panel.service.CreateUser(ctx, boss, newAccount("carol", bossUserPackage)); err != nil {
		t.Fatal(err)
	}

	// Every change above is committed, so the file is whole although the database is still open.
	database, err := os.ReadFile(filepath.Join(folder, databaseFile))
	if err != nil {
		t.Fatal(err)
	}
	return database
}

func (panel *testPanel) addPackage(owner accounts.Account, kind accounts.PackageKind, name string) {
	panel.t.Helper()
	limits := accounts.LimitsForm{NameServers: string(accounts.NameServersNone)}
	if _, err := panel.service.AddPackage(context.Background(), owner, kind, accounts.PackageForm{Name: name, Limits: limits}); err != nil {
		panel.t.Fatal(err)
	}
}

// state is everything the panel has stored about accounts and packages, as a text to compare.
// A request that "changes nothing" leaves it the same, password hashes and session moments included.
func (panel *testPanel) state() string {
	panel.t.Helper()
	return panel.rowsOf("accounts") + panel.rowsOf("packages")
}

func (panel *testPanel) rowsOf(table string) string {
	panel.t.Helper()
	rows, err := panel.database.Query("SELECT * FROM " + table + " ORDER BY 1, 2, 3")
	if err != nil {
		panel.t.Fatal(err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		panel.t.Fatal(err)
	}
	var text strings.Builder
	for rows.Next() {
		values := make([]any, len(columns))
		places := make([]any, len(columns))
		for position := range values {
			places[position] = &values[position]
		}
		if err := rows.Scan(places...); err != nil {
			panel.t.Fatal(err)
		}
		fmt.Fprintln(&text, values...)
	}
	if err := rows.Err(); err != nil {
		panel.t.Fatal(err)
	}
	return text.String()
}

// account reads one account from the database and fails the test when it is not there.
func (panel *testPanel) account(username string) accounts.Account {
	panel.t.Helper()
	account, found, err := panel.store.Account(context.Background(), username)
	if err != nil {
		panel.t.Fatal(err)
	}
	if !found {
		panel.t.Fatalf("there is no account %s", username)
	}
	return account
}

func (panel *testPanel) hasAccount(username string) bool {
	panel.t.Helper()
	_, found, err := panel.store.Account(context.Background(), username)
	if err != nil {
		panel.t.Fatal(err)
	}
	return found
}

// packageNames lists the names of an owner's packages of one kind, in the order of the list page.
func (panel *testPanel) packageNames(owner string, kind accounts.PackageKind) string {
	panel.t.Helper()
	packages, err := panel.service.Packages(context.Background(), panel.account(owner), kind)
	if err != nil {
		panel.t.Fatal(err)
	}
	var names []string
	for _, pkg := range packages {
		names = append(names, pkg.Name)
	}
	return strings.Join(names, " ")
}

// noSession is the visitor who has not signed in, in a table of sessions.
const noSession = ""

// visitorAs returns a visitor signed in as the account, or one without a session for noSession.
func (panel *testPanel) visitorAs(username string) *visitor {
	panel.t.Helper()
	visitor := panel.newVisitor()
	if username != noSession {
		visitor.signIn(username)
	}
	return visitor
}

// The fields of the forms, filled in so that the panel takes them.

func accountFields(username, packageName string) url.Values {
	return url.Values{
		"username": {username},
		"email":    {username + "@example.com"},
		"password": {passwordOf(username)},
		"package":  {packageName},
	}
}

func setPasswordFields(username, password string) url.Values {
	return url.Values{"username": {username}, "password": {password}, "repeat_password": {password}}
}

// limitValues is the limit fields of a reseller's form; a user's form posts the same without
// the last four, and the panel does not read those for a user.
func limitValues() url.Values {
	return url.Values{
		"bandwidth":       {"50000"},
		"disk_space":      {"5000"},
		"domains":         {"3"},
		"subdomains":      {"10"},
		"email_accounts":  {"25"},
		"forwarders":      {"50"},
		"mailing_lists":   {"2"},
		"autoresponders":  {"0"},
		"mysql_databases": {""},
		"domain_pointers": {"5"},
		"ftp_accounts":    {"2147483647"},
		"cgi":             {"on"},
		"ssl":             {"on"},
		"ips":             {"3"},
		"ssh_for_users":   {"on"},
		"name_servers":    {"2-ips"},
	}
}

func packageFields(name string) url.Values {
	fields := limitValues()
	fields.Set("package_name", name)
	return fields
}

// with returns a copy of the fields with one of them set to another value.
func with(fields url.Values, name, value string) url.Values {
	changed := url.Values{}
	for field, values := range fields {
		changed[field] = values
	}
	changed.Set(name, value)
	return changed
}

// fieldErrorMark is how the page marks the error under the field of this name.
func fieldErrorMark(field string) string {
	return `<div class="pf-v6-c-helper-text__item pf-m-error" id="field-` + field + `-help">`
}

const failureMessageMark = `<div class="pf-v6-c-alert pf-m-danger">`

// wrongField is a form with one field wrong, and the field the error must stand under.
type wrongField struct {
	why    string
	fields url.Values
	field  string
}

// wantEachRefused posts each form to the path and wants it back with the error under its one
// wrong field, without the password it carried, and with nothing stored.
func wantEachRefused(t *testing.T, panel *testPanel, visitor *visitor, path string, wrong []wrongField) {
	t.Helper()
	before := panel.state()
	for _, test := range wrong {
		answer := visitor.post(path, test.fields)
		html := answer.Body.String()
		if answer.Code != statusRefusedForm || !strings.Contains(html, fieldErrorMark(test.field)) {
			t.Errorf("%s: status %d, want %d with the error under the field %s", test.why, answer.Code, statusRefusedForm, test.field)
		}
		// A field in error is marked twice: on its box and on the line under it.
		if marks := strings.Count(html, "pf-m-error"); marks != 2 {
			t.Errorf("%s: %d error marks in the form, want those of one field", test.why, marks)
		}
		if password := test.fields.Get("password"); password != "" && strings.Contains(html, password) {
			t.Errorf("%s: the form shows the password again", test.why)
		}
		if panel.state() != before {
			t.Fatalf("%s: the refused form changed what is stored", test.why)
		}
	}
}
