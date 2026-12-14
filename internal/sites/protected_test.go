package sites

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// protections is what is stored of the protected folders of a domain, as a text to compare:
// "1 /members (Members only): anna betauser; 2 / (Whole site):".
func (fixture *fixture) protections(domain string) string {
	fixture.t.Helper()
	folders, err := fixture.service.ProtectedFolders(ctx, domain)
	if err != nil {
		fixture.t.Fatal(err)
	}
	lines := make([]string, len(folders))
	for position, folder := range folders {
		lines[position] = strings.TrimSpace(fmt.Sprintf("%d /%s (%s): %s", folder.Number, folder.Path, folder.Prompt, strings.Join(folder.Users, " ")))
	}
	return strings.Join(lines, "; ")
}

func (fixture *fixture) wantProtections(domain, want string) {
	fixture.t.Helper()
	if got := fixture.protections(domain); got != want {
		fixture.t.Errorf("of %s is protected %q, want %q", domain, got, want)
	}
}

// protect protects a folder of alice's domain one.example.org.
func (fixture *fixture) protect(protection Protection, watcher steps.Watcher) error {
	return fixture.service.Protect(ctx, fixture.account("alice"), domainOne, protection, watcher)
}

var membersOnly = Protection{Path: "members", Prompt: "Members only", User: "betauser", Password: "a long password"}

// Rule: Protect a directory with the tick set: the folder must exist as a folder, asked of the
// root service; it gets the prompt, the site is written again and loaded, and the user is then
// given its password. The watcher is told of the three steps.
func TestProtectAFolder(t *testing.T) {
	fixture := rowsFixture(t)
	watcher := &follower{}

	if err := fixture.protect(membersOnly, watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"list-folders /members of one.example.org of alice",
		siteOfOne+" protected=1:members(Members_only)", "reload-web",
		"set-user betauser with a long password in 1 of one.example.org of alice",
	)
	fixture.wantProtections("one.example.org", "1 /members (Members only): betauser")
	fixture.wantProtections("two.example.org", "")
	watcher.want(t,
		"begin one.example.org: Write web server configuration of one.example.org, Reload web server, "+
			"Set the password of betauser for /domains/one.example.org/public_html/members",
		"step 0 ended, failed false: ", "step 1 ended, failed false: ", "step 2 ended, failed false: ",
		"end one.example.org, failed false",
	)
}

// Rule: the passwords are only in the root service's file: the panel's database has the path,
// the prompt and the user names.
func TestThePanelStoresNoDirectoryPassword(t *testing.T) {
	fixture := rowsFixture(t)
	if err := fixture.protect(membersOnly, nil); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"protected_directories", "directory_users"} {
		rows, err := fixture.database.Query("SELECT * FROM " + table)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := rows.Columns()
		for rows.Next() {
			values := make([]any, len(columns))
			places := make([]any, len(columns))
			for position := range values {
				places[position] = &values[position]
			}
			if err := rows.Scan(places...); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(fmt.Sprint(values...), "long password") {
				t.Errorf("the table %s holds the password: %v", table, values)
			}
		}
		rows.Close()
	}
}

// Rule: without a user the folder is protected and lets nobody in; public_html itself is the
// path without segments.
func TestProtectWithoutAUser(t *testing.T) {
	fixture := rowsFixture(t)
	if err := fixture.protect(Protection{Path: "", Prompt: "Whole site"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("list-folders / of one.example.org of alice", siteOfOne+" protected=1:(Whole_site)", "reload-web")
	fixture.wantProtections("one.example.org", "1 / (Whole site):")
}

// Rule: a folder that is protected already gets the new prompt and keeps its number; a user it
// has gets the new password and is listed once, a new name adds a user.
func TestProtectAFolderAgain(t *testing.T) {
	fixture := rowsFixture(t)
	if err := fixture.protect(membersOnly, nil); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()

	again := Protection{Path: "members", Prompt: "Members, please", User: "betauser", Password: "another password"}
	if err := fixture.protect(again, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(
		"list-folders /members of one.example.org of alice",
		siteOfOne+" protected=1:members(Members,_please)", "reload-web",
		"set-user betauser with another password in 1 of one.example.org of alice",
	)
	fixture.wantProtections("one.example.org", "1 /members (Members, please): betauser")

	if err := fixture.protect(Protection{Path: "members", Prompt: "Members, please", User: "anna", Password: "anna's password"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantProtections("one.example.org", "1 /members (Members, please): anna betauser")
}

// Rule: every value follows its rule, a user needs a password and a password a user, and the
// folder must exist as a folder. A refused protection writes nothing; only the question about
// the folder reaches the root service.
func TestProtectRefused(t *testing.T) {
	fixture := rowsFixture(t)
	fixture.rootService.missingFolders = []string{"gone"}
	tests := []struct {
		protection Protection
		field      string
	}{
		{Protection{Path: "../etc", Prompt: "Members"}, FieldPath},
		{Protection{Path: "members/", Prompt: "Members"}, FieldPath},
		{Protection{Path: "a/b/c/d/e/f/g/h/i", Prompt: "Members"}, FieldPath},
		{Protection{Path: `members"`, Prompt: "Members"}, FieldPath},
		{Protection{Path: "members", Prompt: ""}, FieldPrompt},
		{Protection{Path: "members", Prompt: `Members" Require all granted`}, FieldPrompt},
		{Protection{Path: "members", Prompt: "Members", User: "anna:x", Password: "a long password"}, FieldDirectoryUser},
		{Protection{Path: "members", Prompt: "Members", User: "-D", Password: "a long password"}, FieldDirectoryUser},
		{Protection{Path: "members", Prompt: "Members", Password: "a long password"}, FieldDirectoryUser},
		{Protection{Path: "members", Prompt: "Members", User: "anna"}, FieldDirectoryPassword},
		{Protection{Path: "members", Prompt: "Members", User: "anna", Password: "short"}, FieldDirectoryPassword},
		{Protection{Path: "members", Prompt: "Members", User: "anna", Password: strings.Repeat("p", 73)}, FieldDirectoryPassword},
		{Protection{Path: "members", Prompt: "Members", User: "anna", Password: "a long\npassword"}, FieldDirectoryPassword},
	}
	for _, test := range tests {
		wantRefusedAtField(t, fixture.protect(test.protection, nil), test.field)
	}
	fixture.wantAsked()

	missing := fixture.protect(Protection{Path: "gone", Prompt: "Members", User: "anna", Password: "a long password"}, nil)
	wantRefusedAt(t, missing, FieldPath, "This folder does not exist.")
	fixture.wantAsked("list-folders /gone of one.example.org of alice")
	fixture.wantProtections("one.example.org", "")
}

// Rule: a domain has at most 30 protected folders and a protected folder at most 50 users. A
// user the folder has already still gets a new password at the cap.
func TestProtectCaps(t *testing.T) {
	fixture := rowsFixture(t)
	for number := range siterules.MaxProtectedFolders {
		fixture.exec("INSERT INTO protected_directories (domain, path, prompt) VALUES ('one.example.org', ?, 'Members')", fmt.Sprintf("folder%d", number))
	}
	for number := range siterules.MaxDirectoryUsers {
		fixture.exec("INSERT INTO directory_users (number, name) VALUES (1, ?)", fmt.Sprintf("user%d", number))
	}

	oneMore := fixture.protect(Protection{Path: "members", Prompt: "Members"}, nil)
	wantRefusedAt(t, oneMore, FieldPath, "A domain has at most 30 protected folders.")
	oneMoreUser := fixture.protect(Protection{Path: "folder0", Prompt: "Members", User: "anna", Password: "a long password"}, nil)
	wantRefusedAt(t, oneMoreUser, FieldDirectoryUser, "A protected folder has at most 50 users.")
	fixture.wantAsked()

	if err := fixture.protect(Protection{Path: "folder0", Prompt: "Members", User: "user7", Password: "a long password"}, nil); err != nil {
		t.Errorf("a new password for a user at the cap: %v", err)
	}
	// The cap is the domain's own.
	if err := fixture.service.Protect(ctx, fixture.account("alice"), "two.example.org", Protection{Path: "members", Prompt: "Members"}, nil); err != nil {
		t.Errorf("a protected folder of alice's other domain: %v", err)
	}
}

// Rule: when the server does not take the change, the rows are put back as they were: a new
// protection is gone, a changed prompt is the old one, and the user is not set.
func TestAProtectionTheServerDoesNotTakeIsUndone(t *testing.T) {
	failures := []struct {
		failing string
		failure error
		says    string
	}{
		{writeSite, refusal, "The server refused: the root service says no. Nothing was changed."},
		{reloadWebServer, refusal, "The web server did not accept the change. Nothing was changed."},
		{reloadWebServer, notAnswered, "The server gave no answer. Nothing was changed."},
	}
	for _, failure := range failures {
		fixture := rowsFixture(t)
		fixture.rootService.failures[failure.failing] = failure.failure
		wantFailed(t, fixture.protect(membersOnly, nil), failure.says)
		fixture.wantProtections("one.example.org", "")

		delete(fixture.rootService.failures, failure.failing)
		if err := fixture.protect(membersOnly, nil); err != nil {
			t.Fatal(err)
		}
		fixture.rootService.failures[failure.failing] = failure.failure
		fixture.forgetAsked()
		changed := Protection{Path: "members", Prompt: "Other words", User: "anna", Password: "a long password"}
		wantFailed(t, fixture.protect(changed, nil), failure.says)
		// The first try used up the number 1: no number is given twice.
		fixture.wantProtections("one.example.org", "2 /members (Members only): betauser")
		if asked := fixture.asked(); strings.Contains(asked, setUser) {
			t.Errorf("after %s failed the root service was asked %q, want no user set", failure.failing, asked)
		}
	}
}

// Rule: the user is given its password once the web server has loaded the site. When that
// step fails or is stopped, the protection stays and the user is not listed: a name that is
// listed has a password.
func TestAUserThatIsNotStoredIsNotListed(t *testing.T) {
	const folderStays = " The folder is protected, but the user was not stored."
	tests := map[string]struct {
		arrange func(fixture *fixture, watcher *follower)
		says    string
	}{
		"refused":      {func(fixture *fixture, watcher *follower) { fixture.rootService.failures[setUser] = refusal }, "The server refused: the root service says no." + folderStays},
		"not answered": {func(fixture *fixture, watcher *follower) { fixture.rootService.failures[setUser] = notAnswered }, "The server gave no answer." + folderStays},
		"stopped":      {func(fixture *fixture, watcher *follower) { watcher.stopBefore = "one.example.org 2" }, stoppedSays + folderStays},
	}
	for name, test := range tests {
		fixture := rowsFixture(t)
		watcher := &follower{}
		test.arrange(fixture, watcher)

		wantFailed(t, fixture.protect(membersOnly, watcher), test.says)
		if got := fixture.protections("one.example.org"); got != "1 /members (Members only):" {
			t.Errorf("%s: protected is %q, want the folder without the user", name, got)
		}
	}
}

// Rule: without the tick the protection and its users are removed, and the site is written
// without the folder. A folder that is not protected is not allowed.
func TestUnprotect(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	for _, protection := range []Protection{membersOnly, {Path: "members", Prompt: "Members only", User: "anna", Password: "a long password"}, {Path: "beta", Prompt: "Beta site"}} {
		if err := fixture.protect(protection, nil); err != nil {
			t.Fatal(err)
		}
	}
	fixture.forgetAsked()

	if err := fixture.service.Unprotect(ctx, alice, "one.example.org", "members", nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked(siteOfOne+" protected=2:beta(Beta_site)", "reload-web")
	fixture.wantProtections("one.example.org", "2 /beta (Beta site):")
	var users int
	if err := fixture.database.QueryRow("SELECT COUNT(*) FROM directory_users").Scan(&users); err != nil || users != 0 {
		t.Errorf("%d users outlived their folder (%v)", users, err)
	}

	fixture.forgetAsked()
	for _, path := range []string{"members", "nowhere", "../etc"} {
		if err := fixture.service.Unprotect(ctx, alice, "one.example.org", path, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("unprotect %q, which is not protected: %v, want not allowed", path, err)
		}
	}
	fixture.wantAsked()

	// A folder protected anew gets a number no folder had before.
	if err := fixture.protect(Protection{Path: "members", Prompt: "Members only"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantProtections("one.example.org", "2 /beta (Beta site):; 3 /members (Members only):")
}

// Rule: when the web server does not take the site without the folder, the protection is put
// back under its number, with its users.
func TestUnprotectTheServerDoesNotTakeIsUndone(t *testing.T) {
	fixture := rowsFixture(t)
	for _, protection := range []Protection{membersOnly, {Path: "members", Prompt: "Members only", User: "anna", Password: "a long password"}} {
		if err := fixture.protect(protection, nil); err != nil {
			t.Fatal(err)
		}
	}
	fixture.rootService.failures[reloadWebServer] = refusal

	err := fixture.service.Unprotect(ctx, fixture.account("alice"), "one.example.org", "members", nil)
	wantFailed(t, err, "The web server did not accept the change. Nothing was changed.")
	fixture.wantProtections("one.example.org", "1 /members (Members only): anna betauser")
}

// Rule: "Delete selected" removes the ticked users: the root service takes them out of the
// password file, then they leave the list. The site is not written again. Each name must be a
// user of that folder; one that is not refuses the whole request and changes nothing.
func TestDeleteDirectoryUsers(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	for _, user := range []string{"anna", "betauser", "carl"} {
		if err := fixture.protect(Protection{Path: "members", Prompt: "Members only", User: user, Password: "a long password"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.protect(Protection{Path: "beta", Prompt: "Beta site", User: "dora", Password: "a long password"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()
	const before = "2 /beta (Beta site): dora; 1 /members (Members only): anna betauser carl"

	refused := []struct {
		path  string
		names []string
	}{
		{"members", []string{"anna", "dora"}},
		{"members", []string{"nobody"}},
		{"beta", []string{"anna"}},
		{"nowhere", []string{"anna"}},
	}
	for _, test := range refused {
		err := fixture.service.DeleteDirectoryUsers(ctx, alice, "one.example.org", test.path, test.names, nil)
		if !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("delete %v of %q: %v, want not allowed", test.names, test.path, err)
		}
	}
	fixture.wantAsked()
	fixture.wantProtections("one.example.org", before)

	fixture.rootService.failures[removeUsers] = refusal
	failed := fixture.service.DeleteDirectoryUsers(ctx, alice, "one.example.org", "members", []string{"anna"}, nil)
	wantFailed(t, failed, "The server refused: the root service says no.")
	fixture.wantProtections("one.example.org", before)
	delete(fixture.rootService.failures, removeUsers)
	fixture.forgetAsked()

	watcher := &follower{}
	// Ticked twice is ticked once.
	if err := fixture.service.DeleteDirectoryUsers(ctx, alice, "one.example.org", "members", []string{"carl", "anna", "carl"}, watcher); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove-users anna+carl in 1 of one.example.org of alice")
	fixture.wantProtections("one.example.org", "2 /beta (Beta site): dora; 1 /members (Members only): betauser")
	watcher.want(t,
		"begin one.example.org: Remove users of /domains/one.example.org/public_html/members",
		"step 0 ended, failed false: ",
		"end one.example.org, failed false",
	)
}

// Rule: {domain} must be a domain of the session's account, and a domain that is not finished
// can only be deleted: nothing of this stage changes one.
func TestProtectionAndErrorPagesOfAnotherAccountsDomainAreNotAllowed(t *testing.T) {
	fixture := rowsFixture(t)
	alan := fixture.account("alan")
	changes := map[string]func(domain string) error{
		"protect":   func(domain string) error { return fixture.service.Protect(ctx, alan, domain, membersOnly, nil) },
		"unprotect": func(domain string) error { return fixture.service.Unprotect(ctx, alan, domain, "members", nil) },
		"delete users": func(domain string) error {
			return fixture.service.DeleteDirectoryUsers(ctx, alan, domain, "members", []string{"betauser"}, nil)
		},
		"save page": func(domain string) error {
			return fixture.service.SaveErrorPage(ctx, alan, domain, 404, "Not here.", nil)
		},
		"reset page": func(domain string) error { return fixture.service.ResetErrorPage(ctx, alan, domain, 404, nil) },
	}
	if err := fixture.protect(membersOnly, nil); err != nil {
		t.Fatal(err)
	}
	fixture.forgetAsked()
	for name, change := range changes {
		for _, domain := range []string{"one.example.org", "nobody.example.org"} {
			if err := change(domain); !errors.Is(err, accounts.ErrNotAllowed) {
				t.Errorf("%s on %s as alan: %v, want not allowed", name, domain, err)
			}
		}
	}
	fixture.wantAsked()
	fixture.wantProtections("one.example.org", "1 /members (Members only): betauser")

	fixture.exec("UPDATE domains SET not_finished = 1 WHERE name = 'alan.example.org'")
	for name, change := range changes {
		var refused *accounts.FieldError
		if err := change("alan.example.org"); !errors.As(err, &refused) || refused.Message != "alan.example.org is not finished: it can only be deleted." {
			t.Errorf("%s on a domain that is not finished: %v, want a refusal", name, err)
		}
	}
	fixture.wantAsked()
}

// Rule: all of this runs under the one lock: beside a running job a change of this stage gives
// up as busy after the wait and writes nothing.
func TestProtectionAndErrorPagesBesideARunningJobAreBusy(t *testing.T) {
	fixture := rowsFixture(t)
	alice := fixture.account("alice")
	if err := fixture.protect(membersOnly, nil); err != nil {
		t.Fatal(err)
	}
	fixture.service.lockWait = shortWait
	entered, release := fixture.holdFirstOperation()
	first := make(chan error, 1)
	go func() {
		first <- fixture.service.Suspend(ctx, fixture.account("alan"), []string{"alan.example.org"}, nil)
	}()
	<-entered

	changes := map[string]func() error{
		"protect":   func() error { return fixture.protect(Protection{Path: "beta", Prompt: "Beta site"}, nil) },
		"unprotect": func() error { return fixture.service.Unprotect(ctx, alice, domainOne, "members", nil) },
		"delete users": func() error {
			return fixture.service.DeleteDirectoryUsers(ctx, alice, domainOne, "members", []string{"betauser"}, nil)
		},
		"save page":  func() error { return fixture.service.SaveErrorPage(ctx, alice, domainOne, 404, "Not here.", nil) },
		"reset page": func() error { return fixture.service.ResetErrorPage(ctx, alice, domainOne, 404, nil) },
	}
	for name, change := range changes {
		started := time.Now()
		if err := change(); !errors.Is(err, ErrBusy) {
			t.Errorf("%s beside a running job: %v, want busy", name, err)
		}
		if waited := time.Since(started); waited < shortWait {
			t.Errorf("%s gave up after %s, before the wait of %s was over", name, waited, shortWait)
		}
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	fixture.wantProtections("one.example.org", "1 /members (Members only): betauser")
}

// Rule: everything that hangs on a domain goes with the domain's row, the protected folders
// and their users too.
func TestProtectedFoldersGoWithTheirDomain(t *testing.T) {
	fixture := rowsFixture(t)
	if err := fixture.protect(membersOnly, nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"one.example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"protected_directories", "directory_users"} {
		var rows int
		if err := fixture.database.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&rows); err != nil || rows != 0 {
			t.Errorf("%d rows of %s outlived their domain (%v)", rows, table, err)
		}
	}
}

// Rule: Find a directory lists the folders inside one folder of the site, read by the root
// service as the account; a path that breaks the rule is not asked about.
func TestFolders(t *testing.T) {
	fixture := rowsFixture(t)
	one, err := domainsWhere(ctx, fixture.database, "name = ?", domainOne)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"..", "a//b", "/members", "members/", `a"b`} {
		_, err := fixture.service.Folders(ctx, one[0], path)
		wantRefusedAtField(t, err, FieldPath)
	}
	fixture.wantAsked()

	fixture.rootService.missingFolders = []string{"gone"}
	list, err := fixture.service.Folders(ctx, one[0], "members/area")
	if err != nil || !list.Exists {
		t.Errorf("the folder members/area: %+v, %v, want one that is there", list, err)
	}
	if list, err := fixture.service.Folders(ctx, one[0], "gone"); err != nil || list.Exists {
		t.Errorf("the folder gone: %+v, %v, want one that is not there", list, err)
	}
	fixture.wantAsked("list-folders /members/area of one.example.org of alice", "list-folders /gone of one.example.org of alice")

	fixture.rootService.failures[listFolders] = refusal
	_, err = fixture.service.Folders(ctx, one[0], "")
	wantFailed(t, err, "The server refused: the root service says no.")
}
