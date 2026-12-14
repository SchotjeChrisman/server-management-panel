package databases

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// Rule: 054 reads the figures with the statements for every showing, and the sizes with a read of
// their own only when the kept ones are 60 seconds old; without MariaDB it is not installed.
func TestTheServerStatusKeepsItsSizesFor60Seconds(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.rootService.status = rootapi.DatabaseStatus{
		ThreadsConnected: 14, MaxConnections: 151,
		Queries: []rootapi.RunningQuery{{ID: 88121, User: "alice_shop", Database: "alice_shop", Seconds: 48, Query: "UPDATE products SET stock = stock - 1"}},
		Sizes:   []rootapi.SchemaSize{{Name: "alice_shop", Tables: 212, Bytes: 1900000000}},
	}
	status, err := fixture.service.ServerStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !status.IsInstalled || status.ThreadsConnected != 14 || len(status.Queries) != 1 || !reflect.DeepEqual(status.Sizes, fixture.rootService.status.Sizes) {
		t.Errorf("the status: %+v", status)
	}
	fixture.clock.pass(59 * time.Second)
	if _, err := fixture.service.ServerStatus(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.clock.pass(time.Second)
	if _, err := fixture.service.ServerStatus(ctx); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("status sizes=false", "status sizes=true", "status sizes=false", "status sizes=false", "status sizes=true")

	fixture.rootService.failures[readStatus] = refusedWith(rootapi.CodeUnreachable)
	status, err = fixture.service.ServerStatus(ctx)
	if err != nil || status.IsInstalled {
		t.Errorf("without MariaDB: %+v, %v", status, err)
	}
}

// Rule: only a database user by milestone 6's name rule belongs to an account; root and MariaDB's
// own users belong to none.
func TestTheOwnerOfADatabaseUser(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"shopco_shop": "shopco", "alice_a_b": "alice"} {
		if owner, isPanelMade := OwnerOf(name); !isPanelMade || owner != want {
			t.Errorf("OwnerOf(%q) = %q, %v; want %q", name, owner, isPanelMade, want)
		}
	}
	for _, name := range []string{"root", "mariadb.sys", "_shop", "shopco_", "Shopco_shop", "shopco_shop-2"} {
		if owner, isPanelMade := OwnerOf(name); isPanelMade {
			t.Errorf("OwnerOf(%q) = %q, want none", name, owner)
		}
	}
}

// Rule: a stop ends the statement by its ID; one that ended meanwhile is no longer running.
func TestStoppingAQuery(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	if err := fixture.service.StopQuery(ctx, 88121, "alice_shop", nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantAsked("stop-query 88121")
	fixture.rootService.failures[stopQuery] = refusedWith(rootapi.CodeMissing)
	if err := fixture.service.StopQuery(ctx, 88121, "alice_shop", nil); !errors.Is(err, ErrQueryNotRunning) {
		t.Errorf("a query that ended: %v", err)
	}
	if got := StopQueryPhrase(88121, "alice_shop"); got != "Stop query 88121 of alice_shop" {
		t.Errorf("the phrase: %q", got)
	}
}

// Rule: a stop acts only on a database user the panel's own records hold, so a user made by plain
// SQL or MariaDB's event_scheduler, whose names pass the name rule, is refused and the root service
// is not asked.
func TestAQueryOfAUserThePanelDidNotMakeIsNotStopped(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	for _, user := range []string{"alice_other", "event_scheduler", "root"} {
		if err := fixture.service.StopQuery(ctx, 88121, user, nil); !errors.Is(err, accounts.ErrNotAllowed) {
			t.Errorf("a stop of a query of %s: %v, want not allowed", user, err)
		}
	}
	fixture.wantAsked()
}
