package monitorrules

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// Rule: an address is http:// or https://, a host by the host rule, an optional port of 1 to
// 65535, and a path that is empty or "/" and visible ASCII without "#" and "\", at most 2000
// bytes, in all at most 2048 bytes; it is stored in its parts and put together again unchanged.
func TestParseAddress(t *testing.T) {
	longestPath := "/" + strings.Repeat("a", maxPathBytes-1)
	taken := map[string]Address{
		"https://shop.example.org/checkout":     {Scheme: "https", Host: "shop.example.org", Path: "/checkout"},
		"http://shop.example.org":               {Scheme: "http", Host: "shop.example.org"},
		"https://shop.example.org/":             {Scheme: "https", Host: "shop.example.org", Path: "/"},
		"https://shop.example.org:8443/a?b=c&d": {Scheme: "https", Host: "shop.example.org", Port: 8443, Path: "/a?b=c&d"},
		"http://api.example.net:1/%20x":         {Scheme: "http", Host: "api.example.net", Port: 1, Path: "/%20x"},
		"http://x.example:65535/@evil.example":  {Scheme: "http", Host: "x.example", Port: 65535, Path: "/@evil.example"},
		"https://x.example" + longestPath:       {Scheme: "https", Host: "x.example", Path: longestPath},
	}
	for typed, want := range taken {
		got, err := ParseAddress(typed, ownNames)
		if err != nil || got != want {
			t.Errorf("ParseAddress(%q) = %+v, %v; want %+v", typed, got, err, want)
			continue
		}
		if got.String() != typed {
			t.Errorf("ParseAddress(%q) put together is %q", typed, got.String())
		}
		parsed, err := url.Parse(typed)
		wantPort := ""
		if want.Port != 0 {
			wantPort = strconv.Itoa(want.Port)
		}
		if err != nil || parsed.User != nil || parsed.Hostname() != want.Host || parsed.Port() != wantPort {
			t.Errorf("net/url reads %q otherwise: %+v, %v", typed, parsed, err)
		}
	}
	refused := map[string]string{
		"a user name":                   "https://x@shop.example.org/",
		"a name before an address":      "https://shop.example.org@127.0.0.1/",
		"a backslash before an at":      `https://shop.example.org\@evil.example/`,
		"an IPv6 address":               "https://[::1]/",
		"an IPv4 address":               "https://127.0.0.1/",
		"an address as one number":      "https://2130706433/",
		"localhost":                     "http://localhost/",
		"port 0":                        "https://shop.example.org:0/",
		"port 65536":                    "https://shop.example.org:65536/",
		"two ports":                     "https://shop.example.org:80:81/",
		"a port with a letter":          "https://shop.example.org:08080x/",
		"a port with a leading zero":    "https://shop.example.org:08080/",
		"an empty port":                 "https://shop.example.org:/",
		"capitals in the scheme":        "HTTPS://shop.example.org/",
		"no scheme":                     "//shop.example.org/",
		"one slash":                     "https:/shop.example.org",
		"another scheme":                "ftp://shop.example.org/",
		"a query without a path":        "https://shop.example.org?x",
		"a fragment":                    "https://shop.example.org/a#b",
		"a backslash in the path":       `https://shop.example.org/a\b`,
		"a space in the path":           "https://shop.example.org/a b",
		"a tab":                         "https://shop.example.org/a\tb",
		"a newline":                     "https://shop.example.org/a\nb",
		"a second request line":         "https://shop.example.org/a HTTP/1.1\r\nHost: x\r\n\r\nGET /b",
		"a byte outside ASCII":          "https://shop.example.org/é",
		"a percent net/url cannot read": "https://shop.example.org/%zz",
		"a path of 2001 bytes":          "https://x.example" + longestPath + "a",
		"2049 bytes":                    "https://x.example/" + strings.Repeat("a", 2049-len("https://x.example/")),
		"a host with a percent":         "https://shop%2eexample.org/",
		"a host with an underscore":     "https://shop_x.example.org/",
		"a host with a dot at its end":  "https://shop.example.org./",
		"nothing":                       "",
		"the scheme alone":              "https://",
	}
	for what, typed := range refused {
		if got, err := ParseAddress(typed, ownNames); err == nil {
			t.Errorf("%s: ParseAddress(%q) = %+v, want it refused", what, typed, got)
		}
	}
	if _, err := ParseAddress("https://old-panel.example.com/x", ownNames); !errors.Is(err, errOwnName) {
		t.Errorf("the panel's previous name: %v, want the own name refused", err)
	}
}

// Rule: before a run, an address net/url reads with another host or port, or with a user name,
// is not asked.
func TestIsReadAlikeByURLParser(t *testing.T) {
	if !(Address{Scheme: "https", Host: "shop.example.org", Port: 8443, Path: "/a"}).IsReadAlikeByURLParser() {
		t.Error("a stored address is not read alike")
	}
	otherwise := []Address{
		{Scheme: "https", Host: "x@shop.example.org"},
		{Scheme: "https", Host: "shop.example.org", Path: "@evil.example"},
		{Scheme: "https", Host: "shop.example.org", Path: ":81/"},
		{Scheme: "https", Host: "shop.example.org", Path: "/%zz"},
	}
	for _, address := range otherwise {
		if address.IsReadAlikeByURLParser() {
			t.Errorf("%+v is read alike, want it not asked", address)
		}
	}
}
