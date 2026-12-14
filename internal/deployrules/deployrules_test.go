package deployrules

import (
	"strings"
	"testing"
)

// Rule: an address is <user>@<host>:<path> or ssh://<user>@<host>[:<port>]/<path>, at most 300
// bytes, with the user, host, port and path each by its rule.
func TestAddresses(t *testing.T) {
	taken := map[string]Address{
		"git@github.com:example/site.git":                   {User: "git", Place: Place{Host: "github.com", Port: 22}, Path: "example/site.git"},
		"ssh://git@git.example.net:2222/example/site.git":   {User: "git", Place: Place{Host: "git.example.net", Port: 2222}, Path: "example/site.git"},
		"ssh://deploy.user@git.example.net/~chris/site.git": {User: "deploy.user", Place: Place{Host: "git.example.net", Port: 22}, Path: "~chris/site.git"},
		"git@github.com:/srv/git/site":                      {User: "git", Place: Place{Host: "github.com", Port: 22}, Path: "/srv/git/site"},
		"ssh://git@git.example.net:65535/a":                 {User: "git", Place: Place{Host: "git.example.net", Port: 65535}, Path: "a"},
	}
	for text, want := range taken {
		got, err := ParseAddress(text)
		want.Text = text
		if err != nil || got != want {
			t.Errorf("%q: got %+v, %v; want %+v", text, got, err, want)
		}
	}
	longest := "git@github.com:" + strings.Repeat("a/", 99) + "ab"
	if len(longest) > MaxAddressBytes {
		longest = longest[:MaxAddressBytes]
	}
	refused := map[string]string{
		"ext::":                     "ext::sh -c touch% /tmp/pwned",
		"file://":                   "file:///srv/git/site.git",
		"https://":                  "https://github.com/example/site.git",
		"a path alone":              "/srv/git/site.git",
		"no user":                   "github.com:example/site.git",
		"a user that begins with -": "-oProxyCommand=x@github.com:a",
		"a user that begins with .": ".git@github.com:a",
		"a host that begins with -": "git@-oProxyCommand=x:a",
		"a path that begins with -": "git@github.com:-upload-pack=x",
		"a space":                   "git@github.com:example/site .git",
		"a quote":                   "git@github.com:example/'site'.git",
		"$(":                        "git@github.com:$(touch x)",
		"a backtick":                "git@github.com:`touch x`",
		"a port of 0":               "ssh://git@github.com:0/a",
		"a port of 65536":           "ssh://git@github.com:65536/a",
		"a port with a zero":        "ssh://git@github.com:022/a",
		"an empty port":             "ssh://git@github.com:/a",
		"a port in the short form":  "git@github.com:22:a",
		"an address as host":        "git@192.0.2.10:a",
		"an IPv6 address":           "ssh://git@[2001:db8::1]/a",
		"a host without a dot":      "git@localhost:a",
		"an upper-case host":        "git@GitHub.com:a",
		"an empty path":             "git@github.com:",
		"a URL without a path":      "ssh://git@github.com",
		"a user of 33 bytes":        strings.Repeat("a", 33) + "@github.com:a",
		"a path of 201 bytes":       "git@github.com:" + strings.Repeat("a", 201),
		"a line feed":               "git@github.com:a\nb",
		"301 bytes":                 "ssh://git@github.com/" + strings.Repeat("a", 280),
		"nothing":                   "",
	}
	for what, text := range refused {
		if _, err := ParseAddress(text); err == nil {
			t.Errorf("%s (%q): taken, want it refused", what, text)
		}
	}
	if _, err := ParseAddress("ssh://git@github.com/" + strings.Repeat("a", 280)); err != ErrAddressLong {
		t.Errorf("an address of 301 bytes: got %v, want %v", err, ErrAddressLong)
	}
}

// Rule: a branch is 1 to 100 of A-Z, a-z, 0-9, '.', '_', '-' and '/', without an empty part, a
// part that begins with '.' or '-' or ends in ".lock", "..", or a '.' at the end.
func TestBranches(t *testing.T) {
	for _, branch := range []string{"main", "release/2.4", "feature_x-1", "v1.2", strings.Repeat("a", 100)} {
		if err := CheckBranch(branch); err != nil {
			t.Errorf("%q: got %v, want it taken", branch, err)
		}
	}
	refused := map[string]string{
		"..":                     "a..b",
		".lock":                  "main.lock",
		".lock in a part":        "a.lock/b",
		"a leading -":            "-main",
		"a part that begins - ":  "a/-b",
		"a part that begins .":   "a/.b",
		"an empty part":          "a//b",
		"a slash at the end":     "main/",
		"a slash at the start":   "/main",
		"a dot at the end":       "main.",
		"101 bytes":              strings.Repeat("a", 101),
		"a space":                "ma in",
		"a colon":                "a:b",
		"a refspec's plus":       "+main",
		"nothing":                "",
		"a non-ASCII letter":     "mäin",
		"a caret":                "main^{commit}",
		"a backslash":            `a\b`,
		"an asterisk":            "a*",
		"a question mark":        "a?",
		"an opening bracket":     "a[b",
		"a line feed":            "a\nb",
		"a tilde":                "a~1",
		"an at with a brace":     "a@{1}",
		"a branch of only a dot": ".",
	}
	for what, branch := range refused {
		if err := CheckBranch(branch); err == nil {
			t.Errorf("%s (%q): taken, want it refused", what, branch)
		}
	}
}

// Rule: a commit is 40 lower-case hexadecimal digits.
func TestCommits(t *testing.T) {
	if err := CheckCommit("a41c9e2b7be0d15c09f3aa0123456789abcdef01"); err != nil {
		t.Errorf("a commit: got %v", err)
	}
	for _, commit := range []string{"", "a41c9e2", strings.Repeat("a", 39), strings.Repeat("a", 41), strings.Repeat("A", 40), strings.Repeat("g", 40), "-" + strings.Repeat("a", 39)} {
		if err := CheckCommit(commit); err == nil {
			t.Errorf("%q: taken, want it refused", commit)
		}
	}
}

// Rule: a deploy script is text of at most 8192 bytes.
func TestScripts(t *testing.T) {
	for _, script := range []string{"", "composer install --no-dev\nnpm ci && npm run build\n", strings.Repeat("a", MaxScriptBytes)} {
		if err := CheckScript(script); err != nil {
			t.Errorf("%d bytes: got %v, want it taken", len(script), err)
		}
	}
	for what, script := range map[string]string{"8193 bytes": strings.Repeat("a", MaxScriptBytes+1), "a zero byte": "a\x00b", "bytes that are no UTF-8": "a\xffb"} {
		if err := CheckScript(script); err == nil {
			t.Errorf("%s: taken, want it refused", what)
		}
	}
}

// Rule: a port is 1 to 65535 without a sign or a leading zero.
func TestPorts(t *testing.T) {
	for text, want := range map[string]int{"1": 1, "22": 22, "65535": 65535} {
		if got, err := ParsePort(text); err != nil || got != want {
			t.Errorf("%q: got %d, %v", text, got, err)
		}
	}
	for _, text := range []string{"", "0", "022", "65536", "-1", "+22", "2 2", "99999999999999999999"} {
		if _, err := ParsePort(text); err == nil {
			t.Errorf("%q: taken, want it refused", text)
		}
	}
}
