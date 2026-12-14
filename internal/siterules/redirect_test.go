package siterules

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckRedirectPath(t *testing.T) {
	taken := []string{
		"/",
		"/*",
		"/shop",
		"/shop/*",
		"/a/b/c",
		"/a/b/c/*",
		"/Blog.2026/x_y~z-1",
		"/a.b",
		"/...",
		"/.well-known",
		"/" + strings.Repeat("a", 199),
		"/" + strings.Repeat("a", 197) + "/*",
	}
	refused := []string{
		"",
		"shop",
		"*",
		"/shop/",
		"//",
		"//*",
		"/a//b",
		"/a//*",
		"/.",
		"/..",
		"/a/..",
		"/a/../b",
		"/a/./b",
		"/../*",
		"/./*",
		"/a*",
		"/a/*/b",
		"/a/**",
		"/*/*",
		"/a b",
		"/a?b",
		"/a#b",
		"/a%20b",
		"/a(b)",
		"/a|b",
		"/a^",
		"/a$",
		"/$1",
		"/a+",
		"/[a]",
		`/a"b`,
		`/a\b`,
		"/a\nb",
		"/a\r\nRedirect 301 / http://evil.example/",
		"/a\x00",
		"/${APACHE_RUN_USER}",
		"/%{file:/etc/passwd}",
		"/$2",
		"/ä",
		"/" + strings.Repeat("a", 200),
		"/" + strings.Repeat("a", 198) + "/*",
	}
	checkEach(t, "CheckRedirectPath", CheckRedirectPath, taken, refused)
}

func TestSplitRedirectPath(t *testing.T) {
	tests := []struct {
		path      string
		plainPath string
		hasStar   bool
	}{
		{"/", "/", false},
		{"/shop", "/shop", false},
		{"/*", "", true},
		{"/blog/*", "/blog", true},
		{"/a/b/*", "/a/b", true},
	}
	for _, test := range tests {
		plainPath, hasStar := SplitRedirectPath(test.path)
		if plainPath != test.plainPath || hasStar != test.hasStar {
			t.Errorf("SplitRedirectPath(%q) = %q, %v; want %q, %v", test.path, plainPath, hasStar, test.plainPath, test.hasStar)
		}
	}
}

func TestCheckRedirectDestination(t *testing.T) {
	const plainPath, starPath = "/shop", "/blog/*"
	longest := "https://example.com/" + strings.Repeat("a", 480)
	tests := []struct {
		name        string
		destination string
		path        string
		taken       bool
	}{
		{"https and a path", "https://example.com/page", plainPath, true},
		{"http", "http://example.com/", plainPath, true},
		{"no path at all", "https://example.com", plainPath, true},
		{"12 bytes", "http://a.bc/", plainPath, true},
		{"500 bytes", longest, plainPath, true},
		{"a port, a query and a fragment", "https://example.com:8443/x?y=1&z=2#top", plainPath, true},
		{"a query straight after the hostname", "https://example.com?x=1", plainPath, true},
		{"the lowest port", "https://example.com:1/", plainPath, true},
		{"the highest port", "https://example.com:65535/", plainPath, true},
		{"every character of the list", "https://example.com/Az09-._~/?&=+:@,;%2F#", plainPath, true},
		{"percent escapes", "https://example.com/a%20b%2f%C3%A9", plainPath, true},
		{"$1 with a star", "https://example.com/$1", starPath, true},
		{"$1 with the star of the whole site", "https://example.com/new/$1?from=old", "/*", true},
		{"$1 and a digit after it", "https://example.com/$10", starPath, true},
		{"a star path without $1", "https://example.com/gone", starPath, true},

		{"nothing", "", plainPath, false},
		{"11 bytes", "http://a.bc", plainPath, false},
		{"501 bytes", longest + "a", plainPath, false},
		{"no scheme", "example.com/page/long/enough", plainPath, false},
		{"a scheme the browser would run", "javascript:alert(document.cookie)", plainPath, false},
		{"ftp", "ftp://example.com/file", plainPath, false},
		{"the scheme in upper case", "HTTPS://example.com/", plainPath, false},
		{"no scheme but its slashes", "//example.com/page/x", plainPath, false},
		{"one slash", "https:/example.com/page", plainPath, false},
		{"no hostname", "https:///page/long/enough", plainPath, false},
		{"a hostname of one label", "https://localhost/page", plainPath, false},
		{"an IP address", "https://203.0.113.10/page", plainPath, false},
		{"an IPv6 address", "https://[2001:db8::1]/page", plainPath, false},
		{"a hostname in upper case", "https://Example.com/page", plainPath, false},
		{"a dot at the hostname's end", "https://example.com./page", plainPath, false},
		{"a user name", "https://user@example.com/", plainPath, false},
		{"port 0", "https://example.com:0/", plainPath, false},
		{"port 65536", "https://example.com:65536/", plainPath, false},
		{"a port with a leading zero", "https://example.com:080/", plainPath, false},
		{"an empty port", "https://example.com:/page", plainPath, false},
		{"a port with a letter", "https://example.com:80a/", plainPath, false},
		{"a second port", "https://example.com:80:80/", plainPath, false},
		{"a fragment straight after the hostname", "https://example.com#top", plainPath, false},
		{"a space", "https://example.com/a b", plainPath, false},
		{"a quote", `https://example.com/"`, plainPath, false},
		{"a quote that ends the value", `https://example.com/" env=x`, plainPath, false},
		{"a backslash", `https://example.com/\`, plainPath, false},
		{"a line feed", "https://example.com/\n", plainPath, false},
		{"a line break and a directive", "https://example.com/\r\nSetHandler cgi-script", plainPath, false},
		{"a NUL", "https://example.com/\x00", plainPath, false},
		{"a variable of Apache", "https://example.com/${APACHE_RUN_USER}", plainPath, false},
		{"a variable of Apache with a star", "https://example.com/${APACHE_RUN_USER}", starPath, false},
		{"an expression", "https://example.com/%{file:/etc/passwd}", plainPath, false},
		{"$1 without a star", "https://example.com/$1", plainPath, false},
		{"$1 without a star, whole site", "https://example.com/$1", "/", false},
		{"$2", "https://example.com/$2", starPath, false},
		{"$0", "https://example.com/$0", starPath, false},
		{"$1 twice", "https://example.com/$1/$1", starPath, false},
		{"a lone $", "https://example.com/$", starPath, false},
		{"$ before $1", "https://example.com/$$1", starPath, false},
		{"$1 and a lone $", "https://example.com/$1$", starPath, false},
		{"$1 in the hostname", "https://$1.example.com/", starPath, false},
		{"$1 as the port", "https://example.com:$1/", starPath, false},
		{"a lone percent", "https://example.com/%", plainPath, false},
		{"a percent and one digit", "https://example.com/a%2", plainPath, false},
		{"a percent and no hex digits", "https://example.com/%zz", plainPath, false},
		{"a percent whose digits come after $1", "https://example.com/%4$11", starPath, false},
		{"a percent before $1", "https://example.com/%$1", starPath, false},
		{"markup", "https://example.com/<script>", plainPath, false},
		{"an apostrophe", "https://example.com/a'b", plainPath, false},
		{"a pipe", "https://example.com/a|b", plainPath, false},
		{"brackets", "https://example.com/(a)", plainPath, false},
		{"a star", "https://example.com/*", plainPath, false},
		{"a letter outside ASCII", "https://example.com/é", plainPath, false},
		{"bytes that are no UTF-8", "https://example.com/\xff", plainPath, false},
	}
	for _, test := range tests {
		err := CheckRedirectDestination(test.destination, test.path)
		if taken := err == nil; taken != test.taken {
			t.Errorf("%s: CheckRedirectDestination(%q, %q) = %v, want taken %v", test.name, test.destination, test.path, err, test.taken)
		}
	}
}

// A "$" that is refused gets the sentence about "$1", so the person learns what a "$" is for.
func TestRefusedDollarGetsItsOwnSentence(t *testing.T) {
	tests := []struct {
		destination string
		path        string
	}{
		{"https://example.com/$2", "/blog/*"},
		{"https://example.com/$1/$1", "/blog/*"},
		{"https://example.com/$", "/blog/*"},
		{"https://example.com/$1", "/blog"},
		{"https://example.com/${APACHE_RUN_USER}", "/blog"},
	}
	for _, test := range tests {
		if err := CheckRedirectDestination(test.destination, test.path); !errors.Is(err, errDollar) {
			t.Errorf("CheckRedirectDestination(%q, %q) = %v, want %v", test.destination, test.path, err, errDollar)
		}
	}
}

func TestCheckRedirectCode(t *testing.T) {
	for _, code := range []int{301, 302} {
		if err := CheckRedirectCode(code); err != nil {
			t.Errorf("CheckRedirectCode(%d) = %v, want it taken", code, err)
		}
	}
	for _, code := range []int{0, -301, 200, 300, 303, 307, 308, 404, 410, 503, 3010} {
		if err := CheckRedirectCode(code); err == nil {
			t.Errorf("CheckRedirectCode(%d) was taken, want it refused", code)
		}
	}
}

func TestRedirectLoops(t *testing.T) {
	answeredNames := AnsweredNames("example.com", []string{"example.net"}, []string{"shop"})
	tests := []struct {
		name        string
		path        string
		destination string
		loops       bool
	}{
		{"the whole site to the domain", "/", "http://example.com/", true},
		{"the whole site to its www name", "/", "https://www.example.com/start", true},
		{"the whole site to the domain without a path", "/", "http://example.com", true},
		{"the whole site to the domain on another port", "/", "http://example.com:8080/", true},
		{"the whole site to the domain with a query", "/", "http://example.com?x=1", true},
		{"the whole site to a pointer", "/", "http://example.net/", true},
		{"the whole site to a pointer's www name", "/", "http://www.example.net/", true},
		{"the whole site to a subdomain", "/", "http://shop.example.com/", true},
		{"everything under the root to the domain", "/*", "http://example.com/$1", true},

		{"the whole site to another name", "/", "http://example.org/", false},
		{"the whole site to a name that ends in the domain", "/", "http://notexample.com/", false},
		{"the whole site to a name that begins with the domain", "/", "http://example.com.example.org/", false},
		{"the whole site to a name under the domain that is no site", "/", "http://blog.example.com/", false},
		{"one path to the domain", "/shop", "http://example.com/", false},
		{"a star path to the domain", "/shop/*", "http://example.com/$1", false},
	}
	for _, test := range tests {
		if loops := RedirectLoops(test.path, test.destination, answeredNames); loops != test.loops {
			t.Errorf("%s: RedirectLoops(%q, %q) = %v, want %v", test.name, test.path, test.destination, loops, test.loops)
		}
	}
}
