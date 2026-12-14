package databases

import (
	"errors"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

func (fixture *fixture) suspend(username string, isSuspended bool) {
	fixture.t.Helper()
	fixture.exec("UPDATE accounts SET suspended = ? WHERE username = ?", isSuspended, username)
}

// Rule: suspending an account locks the database users of the account and of each user kept out
// with it, and unsuspending unlocks them; an account without a database row is not asked about,
// and no row changes.
func TestFollowAccountLocksAndUnlocksTheUsersKeptOut(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("hostco", "hostco_main", false, "hostco_main")
	fixture.addDatabase("alice", "alice_shop", true, "alice_shop")
	fixture.addDatabase("boss", "boss_tools", false, "boss_tools")
	rows := fixture.rows()

	fixture.suspend("hostco", true)
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("lock hostco locked=true", "lock alice locked=true")

	fixture.rootService.asked = nil
	fixture.suspend("hostco", false)
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("lock hostco locked=false", "lock alice locked=false")
	fixture.wantRows(rows)
}

// Rule: a user suspended on its own has its own database users locked, and its reseller's stay
// as they are.
func TestFollowAccountOfAUser(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("hostco", "hostco_main", false, "hostco_main")
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.suspend("alice", true)
	if err := fixture.service.FollowAccount(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("lock alice locked=true")
}

// Rule: an account without a database row needs nothing of the database server when it is
// suspended.
func TestFollowAccountWithoutDatabases(t *testing.T) {
	fixture := newFixture(t)
	fixture.rootService.failures[lockUsers] = refusedWith(rootapi.CodeUnreachable)
	fixture.suspend("hostco", true)
	if err := fixture.service.FollowAccount(ctx, "hostco"); err != nil {
		t.Errorf("FollowAccount answered %v, want nothing asked and no error", err)
	}
	fixture.wantAsked()
}

// Rule: a lock that the root service refused or did not answer is the error of FollowAccount,
// with the sentence for its code.
func TestFollowAccountThatFailed(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.rootService.failures[lockUsers] = refusedWith(rootapi.CodeUnreachable)
	fixture.suspend("alice", true)
	err := fixture.service.FollowAccount(ctx, "alice")
	wantFailedWith(t, err, "The database server could not be reached.")
}

// Rule: the start of the panel closes the doors of every account with a database row and locks
// the database users of every one of them that is kept out, unfinished ones included, as one job
// about the whole server; it sends nothing for any other account and never unlocks.
func TestBringInStepLocksTheKeptOutAccountsWithDatabases(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("hostco", "hostco_main", true)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("boss", "boss_tools", false, "boss_tools")
	fixture.addAccount("bella", accounts.RoleUser, "boss")
	fixture.suspend("hostco", true)
	fixture.suspend("bella", true)

	told := &watcher{}
	if err := fixture.service.BringInStep(ctx, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("close-doors alice", "close-doors boss", "close-doors hostco", "lock alice locked=true", "lock hostco locked=true")
	want := ": Close the doors of the database users of alice; Close the doors of the database users of boss; " +
		"Close the doors of the database users of hostco; Lock database users of alice; Lock database users of hostco"
	if got := told.jobs(); got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}
}

// Rule: with no database row, the start of the panel asks nothing and the watcher is told of no
// job.
func TestBringInStepWithNoDatabase(t *testing.T) {
	fixture := newFixture(t)
	fixture.suspend("alan", true)
	told := &watcher{}
	if err := fixture.service.BringInStep(ctx, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked()
	if len(told.told) != 0 {
		t.Errorf("the watcher was told %q, want nothing", told.told)
	}
}

// Rule: a lock at the start that failed is the error of the run, for the log.
func TestBringInStepThatFailed(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.suspend("alice", true)
	fixture.rootService.failures[lockUsers] = notAnswered
	if err := fixture.service.BringInStep(ctx, nil); !errors.Is(err, notAnswered) {
		t.Errorf("BringInStep answered %v, want the root service's failure", err)
	}
}
