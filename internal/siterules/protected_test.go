package siterules

import (
	"strings"
	"testing"
)

func TestCheckFolderPath(t *testing.T) {
	name63 := strings.Repeat("a", 63)
	// Four names of 63 bytes and three slashes are 255 bytes.
	path255 := strings.Join([]string{name63, name63, name63, name63}, "/")
	taken := []string{
		"",
		"members",
		"members/area",
		"a/b/c/d/e/f/g/h",
		"Members.Area_1-x",
		".well-known",
		"...",
		"a.b",
		strings.Repeat("a", 64),
		path255,
	}
	refused := []string{
		"/",
		"/members",
		"members/",
		"a//b",
		".",
		"..",
		"../a",
		"a/..",
		"a/../b",
		"a/./b",
		"../../etc",
		"a/b/c/d/e/f/g/h/i",
		strings.Repeat("a", 65),
		"a" + path255,
		"a b",
		"a~b",
		"a*",
		"a>",
		"a:b",
		`a\b`,
		`a"b`,
		`a">` + "\nRequire all granted",
		"a\nb",
		"a\x00b",
		"${APACHE_RUN_USER}",
		"%{file:/etc/passwd}",
		"$2",
		"é",
	}
	checkEach(t, "CheckFolderPath", CheckFolderPath, taken, refused)
}

func TestIsFolderName(t *testing.T) {
	tests := []struct {
		name         string
		isFolderName bool
	}{
		{"members", true},
		{"cgi-bin", true},
		{".git", true},
		{"A_b.c-1", true},
		{strings.Repeat("a", 64), true},

		{"", false},
		{".", false},
		{"..", false},
		{"a/b", false},
		{"a b", false},
		{"a\n", false},
		{`a"`, false},
		{"é", false},
		{"a\xff", false},
		{strings.Repeat("a", 65), false},
	}
	for _, test := range tests {
		if isFolderName := IsFolderName(test.name); isFolderName != test.isFolderName {
			t.Errorf("IsFolderName(%q) = %v, want %v", test.name, isFolderName, test.isFolderName)
		}
	}
}

func TestCheckPrompt(t *testing.T) {
	taken := []string{
		"Beta site",
		"Member's area",
		"Staff only (ask Jo)!",
		"What? Yes, really - ok_1.",
		"a",
		" a ",
		strings.Repeat("a", 64),
	}
	refused := []string{
		"",
		" ",
		"    ",
		strings.Repeat("a", 65),
		`Say "hi"`,
		`Beta" ` + "\nRequire all granted",
		`a\b`,
		"a\nb",
		"a\r\nb",
		"a\tb",
		"a\x00",
		"${APACHE_RUN_USER}",
		"%{file:/etc/passwd}",
		"$2",
		"a:b",
		"a/b",
		"a;b",
		"a#b",
		"a&b",
		"<b>a</b>",
		"café",
	}
	checkEach(t, "CheckPrompt", CheckPrompt, taken, refused)
}

func TestCheckDirectoryUser(t *testing.T) {
	taken := []string{"betauser", "a", "0", "Jo.Smith_1-x", "a-", strings.Repeat("a", 32)}
	refused := []string{
		"",
		"-rf",
		"-D",
		"-",
		".hidden",
		"_a",
		":",
		"a:b",
		"a:$2y$10$x",
		"a b",
		"a@b",
		"a/b",
		"a\n",
		"a\nroot:x",
		"a\x00",
		`a"b`,
		`a\b`,
		"$2",
		"${APACHE_RUN_USER}",
		"é",
		strings.Repeat("a", 33),
	}
	checkEach(t, "CheckDirectoryUser", CheckDirectoryUser, taken, refused)
}

func TestCheckDirectoryPassword(t *testing.T) {
	taken := []string{
		"password",
		"pass word",
		`p"ss\word '$1 ${x} %{y}`,
		"pässwörd",
		"éééé",
		strings.Repeat("a", 72),
		strings.Repeat("€", 24),
	}
	refused := []string{
		"",
		"1234567",
		"ééé",
		strings.Repeat("a", 73),
		strings.Repeat("€", 25),
		"passwor\n",
		"pass\nword",
		"pass\rword",
		"pass\r\nword",
		"pass\tword",
		"pass\x00word",
		"pass\x1bword",
		"pass\x7fword",
		"pass\u0085word",
		"passwor\xff",
		"\xc3password",
	}
	checkEach(t, "CheckDirectoryPassword", CheckDirectoryPassword, taken, refused)
}
