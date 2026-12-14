package databases

import (
	"errors"
	"testing"

	"serverpanel/internal/rootapi"
)

// Rule: before an account is deleted, every database row of it, unfinished ones included, has the
// root service remove that database with the users of its rows, and then its rows go; another
// account's rows stay.
func TestRemoveAllOfRemovesEveryDatabaseOfTheAccount(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop", "alice_report")
	fixture.addDatabase("alice", "alice_blog", true, "alice_blog")
	fixture.addDatabase("alice", "alice_empty", false)
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	if err := fixture.service.RemoveAllOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("remove alice alice_blog alice_blog", "remove alice alice_empty ", "remove alice alice_shop alice_report+alice_shop")
	fixture.wantRows("alan_shop[alan_shop]")
}

// Rule: an account without databases asks nothing.
func TestRemoveAllOfWithoutDatabases(t *testing.T) {
	fixture := newFixture(t)
	if err := fixture.service.RemoveAllOf(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked()
}

// Rule: a removal that failed stops the delete with the root service's answer, for the log, and
// leaves the rows of that database and of those after it, to be removed when the delete is
// repeated.
func TestRemoveAllOfThatFailed(t *testing.T) {
	for _, failure := range []error{refusedWith(rootapi.CodeNotPanelMade), refusedWith(rootapi.CodeFailed), notAnswered} {
		t.Run(failure.Error(), func(t *testing.T) {
			fixture := newFixture(t)
			fixture.addDatabase("alice", "alice_blog", false, "alice_blog")
			fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
			fixture.rootService.failures[removeDatabase] = failure
			err := fixture.service.RemoveAllOf(ctx, "alice")
			if !errors.Is(err, failure) {
				t.Errorf("RemoveAllOf answered %v, want the root service's answer", err)
			}
			fixture.wantAsked("remove alice alice_blog alice_blog")
			fixture.wantRows("alice_blog[alice_blog], alice_shop[alice_shop]")
		})
	}
}

// Rule: before an account's delete takes its first step, the root service is asked about every
// database row of the account and every user row of them, unfinished ones included; another
// account's rows are not named, and nothing changes.
func TestCheckRemovableAsksAboutEveryRowOfTheAccount(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop", "alice_report")
	fixture.addDatabase("alice", "alice_blog", true, "alice_blog")
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	if err := fixture.service.CheckRemovable(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("leftovers alice alice_blog+alice_shop alice_blog+alice_report+alice_shop")
	fixture.wantRows("alan_shop[alan_shop], alice_blog*[alice_blog*], alice_shop[alice_report alice_shop]")
}

// Rule: what MariaDB holds that the panel did not make, and MariaDB that cannot be asked, refuse
// the delete with a message for the list; a root service that did not answer fails it.
func TestCheckRemovableRefusesWhatWouldStopTheDelete(t *testing.T) {
	for failure, want := range map[error]string{
		refusedWith(rootapi.CodeNotPanelMade): "alice cannot be deleted: " + outputOfRoot + ". The server's owner has to remove or rename it first.",
		refusedWith(rootapi.CodeUnreachable):  "alice cannot be deleted while the database server cannot be reached.",
	} {
		t.Run(failure.Error(), func(t *testing.T) {
			fixture := newFixture(t)
			fixture.rootService.failures[checkLeftovers] = failure
			wantRefusedAt(t, fixture.service.CheckRemovable(ctx, "alice"), "", want)
		})
	}
	t.Run("no answer", func(t *testing.T) {
		fixture := newFixture(t)
		fixture.rootService.failures[checkLeftovers] = notAnswered
		if err := fixture.service.CheckRemovable(ctx, "alice"); !errors.Is(err, notAnswered) {
			t.Errorf("CheckRemovable answered %v, want the root service's failure", err)
		}
	})
}
