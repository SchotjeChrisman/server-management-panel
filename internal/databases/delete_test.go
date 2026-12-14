package databases

import (
	"errors"
	"fmt"
	"testing"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// Rule: Delete has the root service remove each ticked database with the users of its rows, one
// job per database, and then the rows go; a database that is not finished goes the same way.
func TestDeleteRemovesEachDatabaseWithItsUsers(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop", "alice_report")
	fixture.addDatabase("alice", "alice_blog", true, "alice_blog")
	fixture.addDatabase("alice", "alice_keep", false, "alice_keep")
	told := &watcher{}
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"alice_shop", "alice_blog", "alice_shop"}, told); err != nil {
		t.Fatal(err)
	}
	fixture.wantRows("alice_keep[alice_keep]")
	fixture.wantAsked("remove alice alice_blog alice_blog", "remove alice alice_shop alice_report+alice_shop")
	if got, want := told.jobs(), "alice_blog: Remove database alice_blog | alice_shop: Remove database alice_shop"; got != want {
		t.Errorf("the watcher was told %q, want %q", got, want)
	}
}

// Rule: a ticked name that is not a database of the account refuses the whole request before
// anything changes, the same as one nobody has.
func TestDeleteRefusesARowOfAnotherAccount(t *testing.T) {
	for _, foreign := range []string{"alan_shop", "alice_nosuch", "alice_writer"} {
		t.Run(foreign, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.addDatabase("alice", "alice_shop", false, "alice_writer")
			fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
			before := fixture.rows()
			err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"alice_shop", foreign}, nil)
			if !errors.Is(err, accounts.ErrNotAllowed) {
				t.Errorf("Delete answered %v, want not allowed", err)
			}
			if _, err := fixture.service.Named(ctx, fixture.account("alice"), []string{foreign}); !errors.Is(err, accounts.ErrNotAllowed) {
				t.Errorf("Named answered %v, want not allowed", err)
			}
			fixture.wantRows(before)
			fixture.wantAsked()
		})
	}
}

// Rule: at most 100 ticked rows; the 101st refuses the request.
func TestDeleteTakesAtMostAHundredRows(t *testing.T) {
	fixture := newFixture(t)
	var ticked []string
	for number := range 101 {
		name := fmt.Sprintf("alice_d%d", number)
		fixture.addDatabase("alice", name, false)
		ticked = append(ticked, name)
	}
	err := fixture.service.Delete(ctx, fixture.account("alice"), ticked, nil)
	wantRefusedAt(t, err, "", "Tick at most 100 rows at a time.")
	fixture.wantAsked()
	if err := fixture.service.Delete(ctx, fixture.account("alice"), ticked[:100], nil); err != nil {
		t.Errorf("100 ticked rows were refused: %v", err)
	}
}

// Rule: a delete that failed leaves the rows of that database and ends the request, with the
// sentence for the code; the databases before it are gone.
func TestDeleteThatFailedLeavesTheRows(t *testing.T) {
	for _, test := range []struct {
		failure error
		reason  string
	}{
		{refusedWith(rootapi.CodeNotPanelMade), "The database server holds something under this account's name that the panel did not make. The server's owner has to remove it first."},
		{refusedWith(rootapi.CodeFailed), "The database server did not finish the change; see Activity."},
		{notAnswered, "The server gave no answer."},
	} {
		t.Run(test.reason, func(t *testing.T) {
			fixture := newFixture(t)
			fixture.addDatabase("alice", "alice_a", false, "alice_a")
			fixture.addDatabase("alice", "alice_b", false, "alice_b")
			fixture.rootService.failures[removeDatabase] = test.failure
			err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"alice_a", "alice_b"}, nil)
			wantFailedWith(t, err, test.reason)
			fixture.wantRows("alice_a[alice_a], alice_b[alice_b]")
			fixture.wantAsked("remove alice alice_a alice_a")
		})
	}
}

// Rule: the sentence for a code the panel does not know is the one for failed.
func TestAnUnknownCodeReadsAsFailed(t *testing.T) {
	if got, want := sentenceFor("melted"), sentenceFor(rootapi.CodeFailed); got != want {
		t.Errorf("an unknown code reads %q, want %q", got, want)
	}
}
