package welcome

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

// newStore returns a store on a database file of its own, with the accounts boss and hostco.
func newStore(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := accounts.NewStore(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchema(ctx, database, Schema); err != nil {
		t.Fatal(err)
	}
	// The rows are written here because the account service hashes a password for each account.
	for _, username := range []string{"boss", "hostco"} {
		const insert = `INSERT INTO accounts (username, role, creator, email, password_hash, limits, package_owner,
				package_name, suspended, not_finished, sessions_count_from)
			VALUES (?, 'admin', 'boss', '', '', '{}', '', '', 0, 0, 0)`
		if _, err := database.Exec(insert, username); err != nil {
			t.Fatal(err)
		}
	}
	return NewStore(database), database
}

// Rule: the defaults are the drawn texts without the lines the panel cannot fill in yet, with
// the link line of the panel; the admin message is the reseller one without its domain and
// its limits.
func TestDefaults(t *testing.T) {
	reseller := Default(accounts.RoleReseller)
	wantReseller := Text{
		Subject: "Your reseller account is now ready for use.",
		Message: "Dear customer,\n\n" +
			"Your reseller account has been created with the following details:\n\n" +
			"Username: |username|\n" +
			"Domain: |domain|\n\n" +
			"To sign in, follow this link: |panel|\n\n" +
			"Bandwidth: |bandwidth| megabytes\n" +
			"Disk space: |quota| megabytes\n" +
			"Domains: |vdomains|\n" +
			"Number of IPs: |ips|\n",
	}
	if reseller != wantReseller {
		t.Errorf("the reseller default is %q, want %q", reseller, wantReseller)
	}
	user := Default(accounts.RoleUser)
	wantUser := Text{
		Subject: "Your account is now ready for use.",
		Message: "Dear customer,\n\n" +
			"Your account has been created with the following details:\n\n" +
			"Username: |username|\n" +
			"Domain: |domain|\n\n" +
			"To sign in, follow this link: |panel|\n\n" +
			"Bandwidth: |bandwidth| megabytes\n" +
			"Disk space: |quota| megabytes\n" +
			"E-mail accounts: |nemails|\n",
	}
	if user != wantUser {
		t.Errorf("the user default is %q, want %q", user, wantUser)
	}
	admin := Default(accounts.RoleAdmin)
	if !strings.HasSuffix(admin.Message, "Username: |username|\n\nTo sign in, follow this link: |panel|\n") || strings.Contains(admin.Message, "megabytes") {
		t.Errorf("the admin default is %q, want the text without a domain and without limits", admin.Message)
	}
	for _, role := range []accounts.Role{accounts.RoleAdmin, accounts.RoleReseller, accounts.RoleUser} {
		message := Default(role).Message
		for _, left := range []string{"|password|", "|ip|", "Once your domain resolves", ":2222"} {
			if strings.Contains(message, left) {
				t.Errorf("the %s default still holds %q", role, left)
			}
		}
	}
}

// Rule: the words between bars become the new account's details, an empty limit "unlimited",
// the password "(not shown)" and the panel its address, or "the panel" while it has none. Each
// is replaced once and a replaced value is not looked through again; a word the panel does not
// know stays as typed.
func TestWords(t *testing.T) {
	account := accounts.Account{
		Username: "alice", Email: "alice@example.com", PackageName: "Standard",
		Limits: accounts.Limits{
			BandwidthMB:   accounts.Limit{Value: 50000},
			DiskSpaceMB:   accounts.Limit{Value: 5000},
			Domains:       accounts.Limit{Value: 3},
			EmailAccounts: accounts.Limit{Unlimited: true},
			IPs:           accounts.Limit{Value: 0},
		},
	}
	const address = "https://panel.example.com:2222"
	tests := []struct {
		typed string
		want  string
	}{
		{"|username|", "alice"},
		{"|email|", "alice@example.com"},
		{"|package|", "Standard"},
		{"|bandwidth| megabytes", "50000 megabytes"},
		{"|quota|", "5000"},
		{"|vdomains|", "3"},
		{"|nemails|", "unlimited"},
		{"|ips|", "0"},
		{"|panel|", address},
		{"|password|", "(not shown)"},
		{"|username| and |username|", "alice and alice"},
		{"|domain| on |ip|", "shop.example.org on 203.0.113.11"},
		{"|Username| |user name| |username |", "|Username| |user name| |username |"},
		{"username| |username", "username| |username"},
		{"||username||", "|alice|"},
		{"no words at all", "no words at all"},
	}
	for _, test := range tests {
		got := Text{Subject: test.typed, Message: test.typed}.For(account, Details{PanelAddress: address, Domain: "shop.example.org", IP: "203.0.113.11"})
		if got.Subject != test.want || got.Message != test.want {
			t.Errorf("%q becomes %q in the subject and %q in the message, want %q", test.typed, got.Subject, got.Message, test.want)
		}
	}

	if got := (Text{Message: "Sign in at |panel|."}).For(account, Details{}); got.Message != "Sign in at the panel." {
		t.Errorf("without an address the link line is %q", got.Message)
	}
	// A detail that reads like a word between bars is not replaced a second time.
	account.PackageName = "|username|"
	account.Email = "|pass"
	if got := (Text{Message: "|package| |email|word|"}).For(account, Details{PanelAddress: address, Domain: "shop.example.org", IP: "203.0.113.11"}); got.Message != "|username| |password|" {
		t.Errorf("a replaced value was looked through again: %q", got.Message)
	}
	admin := accounts.Account{Username: "sam", Limits: accounts.UnlimitedLimits()}
	if got := (Text{Message: "|package|,|bandwidth|,|ips|"}).For(admin, Details{PanelAddress: address}); got.Message != ",unlimited,unlimited" {
		t.Errorf("for an admin the words become %q", got.Message)
	}
}

// Rule: one text per creator and kind; "Reset to default" removes it, and the default applies.
func TestOneTextPerCreatorAndKind(t *testing.T) {
	t.Parallel()
	store, database := newStore(t)
	ctx := context.Background()
	text := func(creator string, role accounts.Role) Text {
		t.Helper()
		text, err := store.Text(ctx, creator, role)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	ofBoss := Text{Subject: "Welcome to |panel|", Message: "Hello |username|,\r\nyour account is ready."}
	stored := Text{Subject: ofBoss.Subject, Message: "Hello |username|,\nyour account is ready."}
	if err := store.Save(ctx, "boss", accounts.RoleReseller, Text{Subject: "An earlier one", Message: "Earlier."}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(ctx, "boss", accounts.RoleReseller, ofBoss); err != nil {
		t.Fatal(err)
	}
	if got := text("boss", accounts.RoleReseller); got != stored {
		t.Errorf("the saved text is %q, want %q", got, stored)
	}
	for _, other := range []struct {
		creator string
		role    accounts.Role
	}{{"boss", accounts.RoleAdmin}, {"boss", accounts.RoleUser}, {"hostco", accounts.RoleReseller}} {
		if got := text(other.creator, other.role); got != Default(other.role) {
			t.Errorf("the text of %s for a new %s is %q, want the default", other.creator, other.role, got)
		}
	}

	if err := store.Reset(ctx, "hostco", accounts.RoleReseller); err != nil {
		t.Fatal(err)
	}
	if err := store.Reset(ctx, "boss", accounts.RoleUser); err != nil {
		t.Fatal(err)
	}
	if got := text("boss", accounts.RoleReseller); got != stored {
		t.Errorf("a reset of another text changed this one to %q", got)
	}
	if err := store.Reset(ctx, "boss", accounts.RoleReseller); err != nil {
		t.Fatal(err)
	}
	if got := text("boss", accounts.RoleReseller); got != Default(accounts.RoleReseller) {
		t.Errorf("after the reset the text is %q, want the default", got)
	}

	// A text goes with its creator.
	if err := store.Save(ctx, "hostco", accounts.RoleUser, ofBoss); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec("DELETE FROM accounts WHERE username = 'hostco'"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := database.QueryRow("SELECT COUNT(*) FROM welcome_messages").Scan(&left); err != nil || left != 0 {
		t.Errorf("%d texts are left after their creator was deleted, %v", left, err)
	}
}

// Rule: the subject is 1 to 200 characters on one line and the message 1 to 5000 on several.
func TestTextRule(t *testing.T) {
	t.Parallel()
	store, _ := newStore(t)
	ctx := context.Background()
	tests := []struct {
		why  string
		text Text
		// field is the field the refusal belongs under; "ok" means the text is taken.
		field string
	}{
		{"200 and 5000 characters", Text{Subject: strings.Repeat("é", 200), Message: strings.Repeat("é", 5000)}, "ok"},
		{"no subject", Text{Message: "m"}, FieldSubject},
		{"a subject of 201 characters", Text{Subject: strings.Repeat("é", 201), Message: "m"}, FieldSubject},
		{"a subject of two lines", Text{Subject: "one\ntwo", Message: "m"}, FieldSubject},
		{"no message", Text{Subject: "s"}, FieldMessage},
		{"a message of 5001 characters", Text{Subject: "s", Message: strings.Repeat("é", 5001)}, FieldMessage},
		{"a message with a tab", Text{Subject: "s", Message: "a\tb"}, FieldMessage},
	}
	for _, test := range tests {
		err := store.Save(ctx, "boss", accounts.RoleUser, test.text)
		if test.field == "ok" {
			if err != nil {
				t.Errorf("%s: %v", test.why, err)
			}
			continue
		}
		var fieldError *accounts.FieldError
		if !errors.As(err, &fieldError) || fieldError.Field != test.field {
			t.Errorf("%s: %v, want an error for the field %s", test.why, err, test.field)
		}
		if stored, _ := store.Text(ctx, "boss", accounts.RoleUser); stored == test.text {
			t.Errorf("%s was refused, but stored", test.why)
		}
	}
}
