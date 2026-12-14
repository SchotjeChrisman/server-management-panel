package databases

import (
	"testing"
)

const (
	accountLimitSentence  = "This account has as many databases as its package allows."
	resellerLimitSentence = "The reseller of this account has as many databases as its package allows."
)

// setLimit gives an account a MySQL databases limit of this number.
func (fixture *fixture) setLimit(username string, limit int) {
	fixture.t.Helper()
	fixture.exec(`UPDATE accounts SET limits = json_set(limits, '$.MySQLDatabases', json_object('Unlimited', json('false'), 'Value', ?))
		WHERE username = ?`, limit, username)
}

// Rule: the account's databases, unfinished ones included, count against its limit, and the one
// that would pass it is refused before anything is written or asked.
func TestCreateRefusesAtTheAccountsLimit(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("alice", "alice_half", true, "alice_half")
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	fixture.setLimit("alice", 2)
	before := fixture.rows()

	_, err := fixture.service.Create(ctx, fixture.account("alice"), typed("more", "more"), nil)
	wantRefusedAt(t, err, "", accountLimitSentence)
	fixture.wantRows(before)
	fixture.wantAsked()

	fixture.exec("DELETE FROM databases WHERE name = 'alice_half'")
	if _, err := fixture.service.Create(ctx, fixture.account("alice"), typed("more", "more"), nil); err != nil {
		t.Errorf("the second database within a limit of 2 was refused: %v", err)
	}
}

// Rule: a limit of 0 refuses the first database, an empty limit refuses none, and a limit lowered
// below what exists removes nothing and refuses the next one.
func TestCreateByTheLimitsNumber(t *testing.T) {
	fixture := newFixture(t)
	fixture.setLimit("alice", 0)
	_, err := fixture.service.Create(ctx, fixture.account("alice"), typed("first", "first"), nil)
	wantRefusedAt(t, err, "", accountLimitSentence)
	fixture.wantRows("")

	for _, name := range []string{"a", "b", "c"} {
		if _, err := fixture.service.Create(ctx, fixture.account("alan"), typed(name, name), nil); err != nil {
			t.Fatalf("alan, without a limit, was refused the database %s: %v", name, err)
		}
	}
	fixture.setLimit("alan", 1)
	_, err = fixture.service.Create(ctx, fixture.account("alan"), typed("d", "d"), nil)
	wantRefusedAt(t, err, "", accountLimitSentence)
	fixture.wantRows("alan_a[alan_a], alan_b[alan_b], alan_c[alan_c]")
}

// Rule: a user's databases count against the limit of its reseller too, together with the
// reseller's own and those of its other users, unfinished ones included; the reseller's own
// databases count its users' as well.
func TestCreateRefusesAtTheResellersLimit(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("hostco", "hostco_main", false, "hostco_main")
	fixture.addDatabase("alan", "alan_half", true, "alan_half")
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.setLimit("hostco", 3)
	before := fixture.rows()

	_, err := fixture.service.Create(ctx, fixture.account("alice"), typed("more", "more"), nil)
	wantRefusedAt(t, err, "", resellerLimitSentence)
	_, err = fixture.service.Create(ctx, fixture.account("hostco"), typed("more", "more"), nil)
	wantRefusedAt(t, err, "", accountLimitSentence)
	fixture.wantRows(before)
	fixture.wantAsked()

	fixture.setLimit("hostco", 4)
	if _, err := fixture.service.Create(ctx, fixture.account("alice"), typed("more", "more"), nil); err != nil {
		t.Errorf("a database within the reseller's limit was refused: %v", err)
	}
}

// Rule: the count of an account is its own databases, unfinished ones included, and no other
// account's.
func TestCount(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("alice", "alice_half", true)
	fixture.addDatabase("alan", "alan_shop", false)
	for username, want := range map[string]int{"alice": 2, "alan": 1, "hostco": 0} {
		got, err := fixture.service.Count(ctx, username)
		if err != nil || got != want {
			t.Errorf("Count(%s) = %d, %v; want %d", username, got, err, want)
		}
	}
}
