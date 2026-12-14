package databases

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

func typedUser(user string) TypedUser {
	return TypedUser{User: user, Password: goodPassword}
}

// Rule: CreateUser puts the session's prefix in front of the typed name, writes the row not
// finished, has the root service create the user on the database, and then clears the mark.
func TestCreateUserWritesTheRowAndAsksTheRootService(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	told := &watcher{}
	user, err := fixture.service.CreateUser(ctx, fixture.account("alice"), "alice_shop", typedUser("alan_report"), told)
	if err != nil {
		t.Fatal(err)
	}
	if user != "alice_alan_report" {
		t.Errorf("CreateUser answered the name %q, want alice_alan_report", user)
	}
	fixture.wantRows("alice_shop[alice_alan_report alice_shop]")
	fixture.wantAsked("create-user alice alice_shop alice_alan_report password=" + goodPassword)
	if got, want := told.jobs(), "alice_alan_report: Create database user alice_alan_report on alice_shop"; got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}
	if strings.Contains(strings.Join(told.told, "\n"), goodPassword) {
		t.Errorf("the watcher was told the password: %q", told.told)
	}
}

// Rule: CreateUser refuses a name or password that breaks its rule, a user name the account has in
// any of its databases, a database that is not finished and one at the cap of users, and nothing
// is written or asked. A database of another account is not allowed.
func TestCreateUserRefusals(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("alice", "alice_blog", false, "alice_writer")
	fixture.addDatabase("alice", "alice_half", true, "alice_half")
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	var fifty []string
	for number := range 50 {
		fifty = append(fifty, fmt.Sprintf("alice_u%d", number))
	}
	fixture.addDatabase("alice", "alice_full", false, fifty...)
	before := fixture.rows()
	for _, test := range []struct {
		name, database string
		typed          TypedUser
		field, says    string
	}{
		{"no name", "alice_shop", typedUser(""), FieldUser, "Give 1 to 32 lower-case letters, digits and _."},
		{"a quote", "alice_shop", typedUser("o'k"), FieldUser, "Give 1 to 32 lower-case letters, digits and _."},
		{"a short password", "alice_shop", TypedUser{User: "new", Password: "elevenbytes"}, FieldPassword, "A password has 12 to 128 characters."},
		{"a user of another database", "alice_shop", typedUser("writer"), FieldUser, "This account has a database user of that name already."},
		{"a database not finished", "alice_half", typedUser("new"), "", "This database is not finished, so it takes no users. Delete it and create it again."},
		{"the cap of users", "alice_full", typedUser("new"), "", "This database has 50 users, the most the panel allows."},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := fixture.service.CreateUser(ctx, fixture.account("alice"), test.database, test.typed, nil)
			wantRefusedAt(t, err, test.field, test.says)
		})
	}
	for _, foreign := range []string{"alan_shop", "alice_nosuch"} {
		if _, err := fixture.service.CreateUser(ctx, fixture.account("alice"), foreign, typedUser("new"), nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("a user for %s answered %v, want not allowed", foreign, err)
		}
	}
	fixture.wantRows(before)
	fixture.wantAsked()

	fixture.exec("DELETE FROM database_users WHERE name = 'alice_u0'")
	if _, err := fixture.service.CreateUser(ctx, fixture.account("alice"), "alice_full", typedUser("new"), nil); err != nil {
		t.Errorf("the 50th user was refused: %v", err)
	}
}

// Rule: an answer that nothing was changed removes the row again; exists is told above the form.
// A create that failed or got no answer is undone by name with remove_database_users, and when
// that fails too the row stays not finished.
func TestCreateUserThatTheRootServiceDidNotDo(t *testing.T) {
	const failedSentence = "The database server did not finish the change; see Activity."
	for _, test := range []struct {
		name              string
		createFails, undo error
		isForForm         bool
		says, rows, jobs  string
		isUndoAsked       bool
	}{
		{"exists", refusedWith(rootapi.CodeExists), nil, true, "The database server already has a database or a user of that name.",
			"alice_shop[alice_shop]", "alice_new: Create database user alice_new on alice_shop", false},
		{"missing", refusedWith(rootapi.CodeMissing), nil, false, "The database server does not have it.",
			"alice_shop[alice_shop]", "alice_new: Create database user alice_new on alice_shop", false},
		{"failed and undone", refusedWith(rootapi.CodeFailed), nil, false, failedSentence,
			"alice_shop[alice_shop]", "alice_new: Create database user alice_new on alice_shop | alice_new: Remove database user alice_new", true},
		{"no answer and undone", notAnswered, nil, false, "The server gave no answer.",
			"alice_shop[alice_shop]", "alice_new: Create database user alice_new on alice_shop | alice_new: Remove database user alice_new", true},
		{"failed and not undone", refusedWith(rootapi.CodeFailed), refusedWith(rootapi.CodeUnreachable), false, failedSentence + userNotFinishedLeft,
			"alice_shop[alice_new* alice_shop]", "alice_new: Create database user alice_new on alice_shop | alice_new: Remove database user alice_new", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
			fixture.rootService.failures[createUser] = test.createFails
			fixture.rootService.failures[removeUsers] = test.undo
			told := &watcher{}
			_, err := fixture.service.CreateUser(ctx, fixture.account("alice"), "alice_shop", typedUser("new"), told)
			if test.isForForm {
				wantRefusedAt(t, err, "", test.says)
			} else {
				wantFailedWith(t, err, test.says)
			}
			fixture.wantRows(test.rows)
			asked := []string{"create-user alice alice_shop alice_new password=" + goodPassword}
			if test.isUndoAsked {
				asked = append(asked, "remove-users alice alice_new")
			}
			fixture.wantAsked(asked...)
			if got := told.jobs(); got != test.jobs {
				t.Errorf("the watcher was told %q, want %q", got, test.jobs)
			}
		})
	}
}

// Rule: a job that has the lock does nothing for an account that is kept out by then.
func TestUserJobsForAnAccountKeptOutByThen(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	alice := fixture.account("alice")
	fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = 'hostco'")
	if _, err := fixture.service.CreateUser(ctx, alice, "alice_shop", typedUser("new"), nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("CreateUser answered %v, want not allowed", err)
	}
	if err := fixture.service.SetPassword(ctx, alice, "alice_shop", "alice_shop", goodPassword, nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("SetPassword answered %v, want not allowed", err)
	}
	if err := fixture.service.DeleteUsers(ctx, alice, "alice_shop", []string{"alice_shop"}, nil); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("DeleteUsers answered %v, want not allowed", err)
	}
	fixture.wantRows("alice_shop[alice_shop]")
	fixture.wantAsked()
}

// Rule: SetPassword has the root service set the password of a finished user of the account's
// database, and no row changes.
func TestSetPassword(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop", "alice_report")
	told := &watcher{}
	if err := fixture.service.SetPassword(ctx, fixture.account("alice"), "alice_shop", "alice_report", goodPassword, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows("alice_shop[alice_report alice_shop]")
	fixture.wantAsked("password alice alice_report password=" + goodPassword)
	if got, want := told.jobs(), "alice_report: Set a new password for alice_report"; got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}
}

// Rule: a password that breaks its rule is refused at its field; a user of another account, of
// another database or that is not finished is not allowed; nothing is asked.
func TestSetPasswordRefusals(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("alice", "alice_blog", false, "alice_blog")
	fixture.addDatabase("alice", "alice_half", true, "alice_half")
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	alice := fixture.account("alice")
	err := fixture.service.SetPassword(ctx, alice, "alice_shop", "alice_shop", "short", nil)
	wantRefusedAt(t, err, FieldPassword, "A password has 12 to 128 characters.")
	for _, where := range [][2]string{{"alan_shop", "alan_shop"}, {"alice_shop", "alan_shop"}, {"alice_shop", "alice_blog"}, {"alice_half", "alice_half"}, {"alice_shop", "alice_nosuch"}} {
		if err := fixture.service.SetPassword(ctx, alice, where[0], where[1], goodPassword, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("the password of %s in %s answered %v, want not allowed", where[1], where[0], err)
		}
	}
	fixture.wantAsked()
}

// Rule: when the root service answers missing the page says that MariaDB has no such user; any
// other failure is a failed job with its sentence. The rows stay.
func TestSetPasswordThatTheRootServiceDidNotDo(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.rootService.failures[setPassword] = refusedWith(rootapi.CodeMissing)
	err := fixture.service.SetPassword(ctx, fixture.account("alice"), "alice_shop", "alice_shop", goodPassword, nil)
	wantRefusedAt(t, err, "", "The database server has no such user. Delete it and create it again.")
	fixture.rootService.failures[setPassword] = refusedWith(rootapi.CodeFailed)
	err = fixture.service.SetPassword(ctx, fixture.account("alice"), "alice_shop", "alice_shop", goodPassword, nil)
	wantFailedWith(t, err, "The database server did not finish the change; see Activity.")
	fixture.wantRows("alice_shop[alice_shop]")
}

// Rule: DeleteUsers has the root service remove the ticked users of the database in one job under
// the database's name, then the rows go; a user that is not finished goes the same way, and the
// database may be left without users.
func TestDeleteUsers(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop", "alice_report")
	fixture.exec("UPDATE database_users SET not_finished = 1 WHERE name = 'alice_report'")
	told := &watcher{}
	if err := fixture.service.DeleteUsers(ctx, fixture.account("alice"), "alice_shop", []string{"alice_shop", "alice_report", "alice_shop"}, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows("alice_shop[]")
	fixture.wantAsked("remove-users alice alice_report+alice_shop")
	if got, want := told.jobs(), "alice_shop: Remove database users alice_report, alice_shop"; got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}
}

// Rule: a ticked name that is not a user of that database of the account refuses the whole
// request before anything changes; more than 100 ticked names are refused.
func TestDeleteUsersRefusals(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("alice", "alice_blog", false, "alice_blog")
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	before := fixture.rows()
	alice := fixture.account("alice")
	for _, test := range []struct {
		database string
		ticked   []string
	}{
		{"alice_shop", []string{"alice_shop", "alan_shop"}},
		{"alice_shop", []string{"alice_shop", "alice_blog"}},
		{"alice_shop", []string{"alice_nosuch"}},
		{"alan_shop", []string{"alan_shop"}},
	} {
		if err := fixture.service.DeleteUsers(ctx, alice, test.database, test.ticked, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("deleting %v of %s answered %v, want not allowed", test.ticked, test.database, err)
		}
	}
	var many []string
	for number := range 101 {
		many = append(many, fmt.Sprintf("alice_u%d", number))
	}
	wantRefusedAt(t, fixture.service.DeleteUsers(ctx, alice, "alice_shop", many, nil), "", "Tick at most 100 rows at a time.")
	fixture.wantRows(before)
	fixture.wantAsked()
}

// Rule: a delete of users that failed leaves the rows, to be deleted again.
func TestDeleteUsersThatFailed(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.rootService.failures[removeUsers] = notAnswered
	err := fixture.service.DeleteUsers(ctx, fixture.account("alice"), "alice_shop", []string{"alice_shop"}, nil)
	wantFailedWith(t, err, "The server gave no answer.")
	fixture.wantRows("alice_shop[alice_shop]")
}

// Rule: One shows a database of the account with its users and the version MariaDB reported; a
// name that is not one of the account's is not allowed before anything is asked.
func TestOne(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop", "alice_report")
	fixture.addDatabase("alice", "alice_blog", false, "alice_blog")
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_shop", Tables: 14, Bytes: 192937984})

	for _, foreign := range []string{"alan_shop", "alice_nosuch"} {
		if _, err := fixture.service.One(ctx, fixture.account("alice"), foreign); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("One of %s answered %v, want not allowed", foreign, err)
		}
	}
	if count := fixture.rootService.readCount(); count != 0 {
		t.Errorf("a refused One read the sizes %d times", count)
	}
	one, err := fixture.service.One(ctx, fixture.account("alice"), "alice_shop")
	if err != nil {
		t.Fatal(err)
	}
	if one.Name != "alice_shop" || !one.HasSizes || one.Version != "11.8.6" || one.Tables != 14 || one.Bytes != 192937984 || one.IsMissing {
		t.Errorf("One answered %+v", one)
	}
	if got := fmt.Sprint(one.Users); got != "[{alice_report false} {alice_shop false}]" {
		t.Errorf("the users are %s", got)
	}
	// The page and the list share the read for all finished databases of the account.
	if _, err := fixture.service.List(ctx, fixture.account("alice")); err != nil {
		t.Fatal(err)
	}
	if count := fixture.rootService.readCount(); count != 1 {
		t.Errorf("One and List read the sizes %d times, want once", count)
	}
}
