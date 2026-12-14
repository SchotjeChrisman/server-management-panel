package dbrules

import (
	"strings"
	"testing"
)

const username = "abcd"

func TestPrefix(t *testing.T) {
	prefix, err := Prefix(username)
	if err != nil || prefix != "abcd_" {
		t.Errorf("Prefix(%q) = %q, %v, want abcd_", username, prefix, err)
	}
	for _, refused := range []string{"", "ab_c", "Abcd", "root", "abcdefghi", "abcd_"} {
		if prefix, err := Prefix(refused); err == nil {
			t.Errorf("Prefix(%q) = %q, want the username refused", refused, prefix)
		}
	}
}

func TestNameRule(t *testing.T) {
	taken := []string{
		"abcd_a",
		"abcd_0",
		"abcd__",
		"abcd_x_y",
		"abcd_" + strings.Repeat("z", 32),
		"abcd_" + strings.Repeat("_", 32),
	}
	refused := []struct {
		reason string
		name   string
	}{
		{"nothing", ""},
		{"no prefix", "site"},
		{"the username without _", "abcdsite"},
		{"another account's prefix", "efgh_site"},
		{"an account whose username begins with this one", "abcd1x_y"},
		{"the prefix in upper case", "ABCD_site"},
		{"the prefix alone", "abcd_"},
		{"33 characters after the prefix", "abcd_" + strings.Repeat("a", 33)},
		{"an upper-case letter", "abcd_Site"},
		{"-", "abcd_my-site"},
		{".", "abcd_my.site"},
		{"a space", "abcd_my site"},
		{"a space in front", " abcd_site"},
		{"a backtick", "abcd_site`"},
		{"a single quote", "abcd_site'"},
		{"a double quote", `abcd_site"`},
		{"a backslash", `abcd_site\`},
		{"%", "abcd_site%"},
		{"a line feed", "abcd_site\n"},
		{"a zero byte", "abcd_site\x00"},
		{"a letter outside ASCII", "abcd_sité"},
		{"a byte that is no UTF-8", "abcd_site\xff"},
	}
	for _, name := range taken {
		database, err := CheckDatabaseName(username, name)
		if err != nil || database.String() != name {
			t.Errorf("CheckDatabaseName(%q) = %q, %v, want it taken as it is", name, database, err)
		}
		user, err := CheckUserName(username, name)
		if err != nil || user.String() != name {
			t.Errorf("CheckUserName(%q) = %q, %v, want it taken as it is", name, user, err)
		}
	}
	for _, test := range refused {
		if _, err := CheckDatabaseName(username, test.name); err == nil {
			t.Errorf("CheckDatabaseName with %s (%q) was taken, want it refused", test.reason, test.name)
		}
		if _, err := CheckUserName(username, test.name); err == nil {
			t.Errorf("CheckUserName with %s (%q) was taken, want it refused", test.reason, test.name)
		}
	}
}

func TestNameRuleRefusesForAUsernameThatBreaksItsRule(t *testing.T) {
	for _, badUsername := range []string{"", "ab_c", "root"} {
		if _, err := CheckDatabaseName(badUsername, badUsername+"_site"); err == nil {
			t.Errorf("CheckDatabaseName for the username %q was taken, want it refused", badUsername)
		}
		if _, err := CheckUserName(badUsername, badUsername+"_site"); err == nil {
			t.Errorf("CheckUserName for the username %q was taken, want it refused", badUsername)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	taken := []string{
		strings.Repeat("a", 12),
		strings.Repeat("a", 128),
		`Corr3ct-horse"battery\staple;x`,
	}
	refused := []string{
		strings.Repeat("a", 11),
		strings.Repeat("a", 129),
		"correct horse battery",
		"correct\nhorse-battery",
		"correct-horse-bättery",
	}
	for _, password := range taken {
		if err := CheckPassword(password); err != nil {
			t.Errorf("CheckPassword(%q) = %v, want it taken", password, err)
		}
	}
	for _, password := range refused {
		if err := CheckPassword(password); err == nil {
			t.Errorf("CheckPassword(%q) was taken, want it refused", password)
		}
	}
}

func TestCaps(t *testing.T) {
	caps := []struct {
		name string
		cap  int
		want int
	}{
		{"databases of an account", MaxDatabasesPerAccount, 1000},
		{"users of a database", MaxUsersPerDatabase, 50},
		{"connections of a database user", MaxUserConnections, 30},
	}
	for _, test := range caps {
		if test.cap != test.want {
			t.Errorf("cap on %s = %d, want %d", test.name, test.cap, test.want)
		}
	}
}

func TestTheOwnerOfAUserIsTheNameBeforeThePrefixEnd(t *testing.T) {
	user, err := CheckUserName("alice", "alice_site_two")
	if err != nil {
		t.Fatal(err)
	}
	if user.Owner() != "alice" {
		t.Errorf("the owner of %s is %q", user, user.Owner())
	}
}
