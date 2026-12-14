package mailrules

import (
	"strings"
	"testing"
)

func TestCheckName(t *testing.T) {
	taken := []string{
		"a",
		"0",
		"info",
		"jo.smith",
		"jo_smith-2",
		"a.b.c",
		"a-_b",
		"creates",
		"undelete",
		strings.Repeat("z", 32),
	}
	refused := []string{
		"",
		strings.Repeat("z", 33),
		".info",
		"info.",
		"_info",
		"info_",
		"-info",
		"info-",
		"jo..smith",
		"Info",
		"INFO",
		"create",
		"delete",
		"jo smith",
		"jo+smith",
		"jo@smith",
		"jo=smith",
		"jo\nsmith",
		"jo\x00",
		"jösmith",
		"jo\xffsmith",
		"K",
	}
	checkEach(t, "CheckName", CheckName, taken, refused)
}

func TestCheckNameRefusesTheRouteWordsForBeingRouteWords(t *testing.T) {
	for _, word := range []string{"create", "delete"} {
		if err := CheckName(word); err != errRouteWordName {
			t.Errorf("CheckName(%q) = %v, want %v", word, err, errRouteWordName)
		}
	}
}

func TestTypedName(t *testing.T) {
	checkTyped(t, "TypedName", TypedName, []typedCase{
		{"info", "info"},
		{"Info", "info"},
		{"JO.SMITH", "jo.smith"},
		{"CREATE", ""},
		{"Delete", ""},
		// The Kelvin sign is made "k" by strings.ToLower; the rule must not take it.
		{"K", ""},
		{"İnfo", ""},
		{"jo..Smith", ""},
	})
}

func TestCheckMailboxOrForwarderName(t *testing.T) {
	const username = "alice"
	if err := CheckMailboxOrForwarderName("info", username); err != nil {
		t.Errorf("a name other than the username: %v", err)
	}
	if err := CheckMailboxOrForwarderName(username, username); err != errUsernameName {
		t.Errorf("the username: %v, want %v", err, errUsernameName)
	}
	if err := CheckMailboxOrForwarderName("Info", username); err == nil {
		t.Error("a name that breaks the name rule was taken")
	}
	if err := CheckName(username); err != nil {
		t.Errorf("an autoresponder may have the username as its name: %v", err)
	}
}

func TestSignInNameIsAtMost113Bytes(t *testing.T) {
	longestDomain := strings.Repeat("d", 76) + ".com"
	name := SignInName(strings.Repeat("n", 32), longestDomain)
	if len(name) != 113 {
		t.Errorf("the longest sign-in name has %d bytes, want 113", len(name))
	}
	if got := SignInName("info", "example.com"); got != "info@example.com" {
		t.Errorf("SignInName = %q", got)
	}
}

func TestFolders(t *testing.T) {
	if got := MailboxFolder("alice", "example.com", "info"); got != "/home/alice/domains/example.com/mail/info" {
		t.Errorf("MailboxFolder = %q", got)
	}
	if got := MainMailboxFolder("alice"); got != "/home/alice" {
		t.Errorf("MainMailboxFolder = %q", got)
	}
}

func TestCheckPassword(t *testing.T) {
	taken := []string{
		strings.Repeat("a", 12),
		strings.Repeat("a", 128),
		"!~" + strings.Repeat("Z", 10),
		`a"b\c:d$e{f}g|`,
	}
	refused := []string{
		"",
		strings.Repeat("a", 11),
		strings.Repeat("a", 129),
		"correct horse battery",
		strings.Repeat("a", 12) + "\n",
		strings.Repeat("a", 12) + "\t",
		strings.Repeat("a", 12) + "\x7f",
		strings.Repeat("a", 12) + "é",
	}
	checkEach(t, "CheckPassword", CheckPassword, taken, refused)
}

func TestParseMailboxSize(t *testing.T) {
	tests := []struct {
		typed     string
		megabytes int
		taken     bool
	}{
		{"0", 0, true},
		{"1", 1, true},
		{"5120", 5120, true},
		{"1000000", 1000000, true},
		{"1000001", 0, false},
		{"", 0, false},
		{"-1", 0, false},
		{"+1", 0, false},
		{"01", 0, false},
		{"1.5", 0, false},
		{" 1", 0, false},
		{"1 MB", 0, false},
		{"99999999999999999999", 0, false},
	}
	for _, test := range tests {
		megabytes, err := ParseMailboxSize(test.typed)
		if taken := err == nil; megabytes != test.megabytes || taken != test.taken {
			t.Errorf("ParseMailboxSize(%q) = %d, %v; want %d, taken %v", test.typed, megabytes, err, test.megabytes, test.taken)
		}
	}
	for _, refused := range []int{-1, 1000001} {
		if CheckMailboxSize(refused) == nil {
			t.Errorf("CheckMailboxSize(%d) was taken", refused)
		}
	}
}
