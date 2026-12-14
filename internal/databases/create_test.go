package databases

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

func typed(name, user string) Typed {
	return Typed{Name: name, User: user, Password: goodPassword}
}

// Rule: Create puts the session's prefix in front of each typed name, writes both rows not
// finished, has the root service create the database with its user, and then clears the marks.
func TestCreateWritesTheRowsAndAsksTheRootService(t *testing.T) {
	fixture := newFixture(t)
	told := &watcher{}
	database, err := fixture.service.Create(ctx, fixture.account("alice"), typed("shop", "shop"), told)
	if err != nil {
		t.Fatal(err)
	}
	if database != "alice_shop" {
		t.Errorf("Create answered the name %q, want alice_shop", database)
	}
	fixture.wantRows("alice_shop[alice_shop]")
	fixture.wantAsked("create alice alice_shop alice_shop password=" + goodPassword)
	if got, want := told.jobs(), "alice_shop: Create database alice_shop with user alice_shop"; got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}
	if strings.Contains(strings.Join(told.told, "\n"), goodPassword) {
		t.Errorf("the watcher was told the password: %q", told.told)
	}
}

// Rule: a typed name is always what follows the session's prefix: another account's prefix in it
// becomes part of the name or breaks the rule.
func TestCreateKeepsTheSessionsPrefix(t *testing.T) {
	fixture := newFixture(t)
	if _, err := fixture.service.Create(ctx, fixture.account("alice"), typed("alan_x", "alan_y"), nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows("alice_alan_x[alice_alan_y]")
}

// Rule: each name and the password break their rule at their own field, and nothing is written or
// asked.
func TestCreateRefusesWhatBreaksARule(t *testing.T) {
	const nameRule = "Give 1 to 32 lower-case letters, digits and _."
	for _, test := range []struct {
		name         string
		typed        Typed
		field, error string
	}{
		{"no name", typed("", "shop"), FieldName, nameRule},
		{"an upper-case letter", typed("Shop", "shop"), FieldName, nameRule},
		{"a backtick", typed("shop`", "shop"), FieldName, nameRule},
		{"33 characters", typed(strings.Repeat("a", 33), "shop"), FieldName, nameRule},
		{"no user", typed("shop", ""), FieldUser, nameRule},
		{"a quote in the user", typed("shop", "sh'op"), FieldUser, nameRule},
		{"a short password", Typed{Name: "shop", User: "shop", Password: "elevenbytes"}, FieldPassword, "A password has 12 to 128 characters."},
		{"a space in the password", Typed{Name: "shop", User: "shop", Password: "twelve bytes"}, FieldPassword, "Use only letters, digits and signs of an English keyboard, without spaces."},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newFixture(t)
			_, err := fixture.service.Create(ctx, fixture.account("alice"), test.typed, nil)
			wantRefusedAt(t, err, test.field, test.error)
			fixture.wantRows("")
			fixture.wantAsked()
		})
	}
}

// Rule: a database name the account has, a user name it has in any of its databases, and a
// database beyond the cap of the panel are refused before anything is asked.
func TestCreateRefusesWhatTheAccountHas(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("alice", "alice_blog", false, "alice_writer")
	before := fixture.rows()

	_, err := fixture.service.Create(ctx, fixture.account("alice"), typed("shop", "other"), nil)
	wantRefusedAt(t, err, FieldName, "This account has a database of that name already.")
	_, err = fixture.service.Create(ctx, fixture.account("alice"), typed("new", "writer"), nil)
	wantRefusedAt(t, err, FieldUser, "This account has a database user of that name already.")
	fixture.wantRows(before)
	fixture.wantAsked()
}

func TestCreateRefusesBeyondTheCap(t *testing.T) {
	fixture := newFixture(t)
	transaction, err := fixture.database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for number := range 1000 {
		if _, err := transaction.Exec("INSERT INTO databases (name, username, not_finished) VALUES (?, 'alice', 0)", fmt.Sprintf("alice_d%d", number)); err != nil {
			t.Fatal(err)
		}
	}
	if err := transaction.Commit(); err != nil {
		t.Fatal(err)
	}
	_, err = fixture.service.Create(ctx, fixture.account("alice"), typed("more", "more"), nil)
	wantRefusedAt(t, err, "", "This account has 1000 databases, the most the panel allows.")
	fixture.wantAsked()

	fixture.exec("DELETE FROM databases WHERE name = (SELECT MIN(name) FROM databases)")
	if _, err := fixture.service.Create(ctx, fixture.account("alice"), typed("more", "more"), nil); err != nil {
		t.Errorf("the 1000th database was refused: %v", err)
	}
}

// Rule: an answer of the root service that nothing was changed removes both rows again. exists
// and too_many are told above the form; the other codes are a failed job with their sentence.
func TestCreateThatTheRootServiceRefused(t *testing.T) {
	for _, test := range []struct {
		code, sentence string
		isForForm      bool
	}{
		{rootapi.CodeExists, "The database server already has a database or a user of that name.", true},
		{rootapi.CodeTooMany, "The database server holds as many databases or users of this account as the panel allows.", true},
		{rootapi.CodeUnreachable, "The database server could not be reached.", false},
		{rootapi.CodeInvalid, "The root service did not accept a name or the password.", false},
		{rootapi.CodeNotPanelMade, "The database server holds something under this account's name that the panel did not make. The server's owner has to remove it first.", false},
	} {
		t.Run(test.code, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.rootService.failures[createDatabase] = refusedWith(test.code)
			_, err := fixture.service.Create(ctx, fixture.account("alice"), typed("shop", "shop"), nil)
			if test.isForForm {
				wantRefusedAt(t, err, "", test.sentence)
			} else {
				wantFailedWith(t, err, test.sentence)
			}
			fixture.wantRows("")
			fixture.wantAsked("create alice alice_shop alice_shop password=" + goodPassword)
		})
	}
}

// Rule: a create that failed or got no answer is undone by name as the step "Remove database",
// with its user; the rows go when that works and stay not finished when it does not.
func TestCreateThatFailedIsUndone(t *testing.T) {
	const failedSentence = "The database server did not finish the change; see Activity."
	for _, test := range []struct {
		name          string
		createFails   error
		undoFails     error
		reason, rows  string
		jobsInWatcher string
	}{
		{"failed and undone", refusedWith(rootapi.CodeFailed), nil, failedSentence, "",
			"alice_shop: Create database alice_shop with user alice_shop | alice_shop: Remove database alice_shop"},
		{"no answer and undone", notAnswered, nil, "The server gave no answer.", "",
			"alice_shop: Create database alice_shop with user alice_shop | alice_shop: Remove database alice_shop"},
		{"a code the panel does not know, undone", refusedWith("melted"), nil, failedSentence, "",
			"alice_shop: Create database alice_shop with user alice_shop | alice_shop: Remove database alice_shop"},
		{"failed and not undone", refusedWith(rootapi.CodeFailed), refusedWith(rootapi.CodeUnreachable), failedSentence + notFinishedLeft, "alice_shop*[alice_shop*]",
			"alice_shop: Create database alice_shop with user alice_shop | alice_shop: Remove database alice_shop"},
		{"no answer to either", notAnswered, notAnswered, "The server gave no answer." + notFinishedLeft, "alice_shop*[alice_shop*]",
			"alice_shop: Create database alice_shop with user alice_shop | alice_shop: Remove database alice_shop"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.rootService.failures[createDatabase] = test.createFails
			fixture.rootService.failures[removeDatabase] = test.undoFails
			told := &watcher{}
			_, err := fixture.service.Create(ctx, fixture.account("alice"), typed("shop", "shop"), told)
			wantFailedWith(t, err, test.reason)
			fixture.wantRows(test.rows)
			fixture.wantAsked("create alice alice_shop alice_shop password="+goodPassword, "remove alice alice_shop alice_shop")
			if got := told.jobs(); got != test.jobsInWatcher {
				t.Errorf("the watcher was told %q, want %q", got, test.jobsInWatcher)
			}
		})
	}
}

// Rule: a job that has the lock looks the account up again and does nothing for one that is kept
// out by then: suspended itself, or a user whose reseller is.
func TestCreateForAnAccountKeptOutByThen(t *testing.T) {
	for _, suspended := range []string{"alice", "hostco"} {
		t.Run(suspended, func(t *testing.T) {
			fixture := newFixture(t)
			alice := fixture.account("alice")
			fixture.exec("UPDATE accounts SET suspended = 1 WHERE username = ?", suspended)
			if _, err := fixture.service.Create(ctx, alice, typed("shop", "shop"), nil); !errors.Is(err, accounts.ErrNotAllowed) {
				t.Errorf("Create answered %v, want not allowed", err)
			}
			fixture.wantRows("")
			fixture.wantAsked()
		})
	}
}

// Rule: every change runs under the one lock of sites, and gives up as busy after its wait.
func TestCreateBesideARunningJobIsBusy(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	holding, release := make(chan struct{}), make(chan struct{})
	go fixture.domains.RunAlone(ctx, func(context.Context) error {
		close(holding)
		<-release
		return nil
	})
	defer close(release)
	<-holding
	started := time.Now()
	_, err := fixture.service.Create(ctx, fixture.account("alice"), typed("shop", "shop"), nil)
	if !errors.Is(err, sites.ErrBusy) || time.Since(started) < sites.LockWait {
		t.Errorf("beside a running job Create answered %v after %s, want busy after %s", err, time.Since(started), sites.LockWait)
	}
	fixture.wantRows("")
	fixture.wantAsked()
}

// stoppingWatcher is a watcher whose admin pressed Stop before the first step.
type stoppingWatcher struct{ watcher }

func (stopping *stoppingWatcher) StepStarts(ctx context.Context, position int) bool { return false }

// Rule: a create that an admin stopped before its step changed nothing, so its rows go again.
func TestCreateStoppedBeforeItsStep(t *testing.T) {
	fixture := newFixture(t)
	_, err := fixture.service.Create(ctx, fixture.account("alice"), typed("shop", "shop"), &stoppingWatcher{})
	wantFailedWith(t, err, "An administrator stopped this before it was finished.")
	fixture.wantRows("")
	fixture.wantAsked()
}
