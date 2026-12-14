package accounts

import (
	"context"
	"strings"
	"testing"
)

// Who reads and writes the comment on whom: whoever may modify the account at that level.
func TestCommentFollowsTheRules(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newPopulatedService(t)
	if err := service.SetComment(ctx, boss, LevelAdmin, "hostco", "Is owed one IP address."); err != nil {
		t.Fatal(err)
	}
	if err := service.SetComment(ctx, hostco, LevelReseller, "alice", "Pays per year."); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		actor    Account
		level    Level
		username string
		want     string
		allowed  bool
	}{
		{"an admin and a reseller", boss, LevelAdmin, "hostco", "Is owed one IP address.", true},
		{"another admin and that reseller", second, LevelAdmin, "hostco", "Is owed one IP address.", true},
		{"a reseller and its user", hostco, LevelReseller, "alice", "Pays per year.", true},
		{"an admin at Reseller level and its own user", boss, LevelReseller, "dave", "", true},
		{"a reseller and itself", hostco, LevelReseller, "hostco", "", false},
		{"a user and itself", alice, LevelUser, "alice", "", false},
		{"a user at a level it has not", alice, LevelReseller, "alice", "", false},
		{"a reseller and another reseller's user", hostco, LevelReseller, "carol", "", false},
		{"an admin and a reseller's user", boss, LevelAdmin, "alice", "", false},
		{"an admin at Reseller level and a reseller's user", boss, LevelReseller, "alice", "", false},
		{"an admin and an admin", boss, LevelAdmin, "second", "", false},
		{"a name that does not exist", boss, LevelAdmin, "nobody", "", false},
	}
	for _, test := range tests {
		comment, err := service.Comment(ctx, test.actor, test.level, test.username)
		if test.allowed != (err == nil) || comment != test.want {
			t.Errorf("reading, %s: %q, %v", test.name, comment, err)
		}
		if test.allowed {
			continue
		}
		if err != ErrNotAllowed {
			t.Errorf("reading, %s: %v, want ErrNotAllowed", test.name, err)
		}
		if err := service.SetComment(ctx, test.actor, test.level, test.username, "written by a stranger"); err != ErrNotAllowed {
			t.Errorf("writing, %s: %v, want ErrNotAllowed", test.name, err)
		}
	}
	if stored := commentRows(t, service.store); strings.Contains(stored, "stranger") {
		t.Errorf("a refused comment was stored: %s", stored)
	}
}

func TestSetCommentFollowsTheTextRule(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newPopulatedService(t)
	read := func() string {
		comment, err := service.Comment(ctx, boss, LevelAdmin, "hostco")
		if err != nil {
			t.Fatal(err)
		}
		return comment
	}

	// What browsers send for a line end is stored as a line feed; nothing is trimmed.
	if err := service.SetComment(ctx, boss, LevelAdmin, "hostco", " two\r\nlines "); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != " two\nlines " {
		t.Errorf("the stored comment is %q", got)
	}
	longest := strings.Repeat("é", 2000)
	if err := service.SetComment(ctx, boss, LevelAdmin, "hostco", longest); err != nil {
		t.Errorf("a comment of 2000 characters: %v", err)
	}

	refused := map[string]string{
		"2001 characters":     longest + "é",
		"a tab":               "one\ttwo",
		"a lone CR":           "one\rtwo",
		"spaces only":         "   ",
		"not UTF-8":           "\xff",
		"a control character": "one\x00two",
	}
	for name, typed := range refused {
		wantFieldError(t, service.SetComment(ctx, boss, LevelAdmin, "hostco", typed), FieldComment)
		if got := read(); got != longest {
			t.Fatalf("%s: the refused comment changed what is stored", name)
		}
	}

	if err := service.SetComment(ctx, boss, LevelAdmin, "hostco", ""); err != nil {
		t.Errorf("an empty comment: %v", err)
	}
	if got := read(); got != "" {
		t.Errorf("after an empty comment was saved the comment is %q", got)
	}
}

// A comment and a chosen appearance go with their account, and with nobody else's.
func TestDeletingAnAccountTakesItsCommentAndAppearance(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	for _, username := range []string{"hostco", "webco"} {
		if err := service.SetComment(ctx, boss, LevelAdmin, username, "about "+username); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.SetComment(ctx, hostco, LevelReseller, "alice", "about alice"); err != nil {
		t.Fatal(err)
	}
	for _, account := range []Account{hostco, webco} {
		if err := service.SetAppearance(ctx, account, true); err != nil {
			t.Fatal(err)
		}
	}

	if err := service.Delete(ctx, boss, LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	if got := commentRows(t, store); got != "webco: about webco\n" {
		t.Errorf("the comments after hostco and its users were deleted:\n%s", got)
	}
	var preferences int
	if err := store.database.QueryRow("SELECT COUNT(*) FROM preferences").Scan(&preferences); err != nil {
		t.Fatal(err)
	}
	if preferences != 1 {
		t.Errorf("%d accounts have a chosen appearance, want that of webco alone", preferences)
	}
}

// commentRows is every stored comment, as a text to compare.
func commentRows(t *testing.T, store *Store) string {
	t.Helper()
	rows, err := store.database.Query("SELECT username, comment FROM account_comments ORDER BY username")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var text strings.Builder
	for rows.Next() {
		var username, comment string
		if err := rows.Scan(&username, &comment); err != nil {
			t.Fatal(err)
		}
		text.WriteString(username + ": " + comment + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return text.String()
}

func TestSetAppearance(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newPopulatedService(t)
	prefersDark := func(account Account) bool {
		dark, err := service.PrefersDark(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		return dark
	}

	if prefersDark(alice) {
		t.Fatal("an account that chose nothing has the dark appearance")
	}
	for _, want := range []bool{true, true, false, false, true} {
		if err := service.SetAppearance(ctx, alice, want); err != nil {
			t.Fatal(err)
		}
		if prefersDark(alice) != want {
			t.Fatalf("after setting it to %v the dark appearance is %v", want, !want)
		}
	}
	if prefersDark(bob) || prefersDark(hostco) {
		t.Error("setting the appearance of alice set that of another account")
	}
}
