package siterules

import (
	"slices"
	"strings"
	"testing"
)

// A domain of exactly 80 bytes: 63, a dot, 12, a dot and "com". With one byte more in its second
// label it is still a hostname.
var (
	domain80 = strings.Repeat("a", 63) + "." + strings.Repeat("b", 12) + ".com"
	domain81 = strings.Repeat("a", 63) + "." + strings.Repeat("b", 13) + ".com"
)

func TestCheckDomain(t *testing.T) {
	if len(domain80) != 80 || len(domain81) != 81 || !isHostname(domain81) {
		t.Fatalf("the long domains of this test have %d and %d bytes, want 80 and a hostname of 81", len(domain80), len(domain81))
	}
	taken := []string{
		"example.com",
		"a.b",
		"shop.example.co.uk",
		"web-01.example.net",
		"xn--bcher-kva.example",
		"1.2.3.x4",
		"wwww.example.com",
		"www2.example.com",
		"my-www.example.com",
		"example.www.com",
		domain80,
	}
	refused := []string{
		"",
		"localhost",
		"www",
		"www.example.com",
		"www.a.b",
		domain81,
		"Example.com",
		"example.COM",
		"example.com.",
		".example.com",
		"example..com",
		"-a.example.com",
		"a-.example.com",
		"a_b.example.com",
		strings.Repeat("a", 64) + ".com",
		"1.2.3.4",
		"example.123",
		"*.example.com",
		"example.com/x",
		"example.com:80",
		"http://example.com",
		"../example.com",
		"a/../b.com",
		"exa mple.com",
		" example.com",
		"example.com ",
		"example.com\n",
		"example.com\r\nServerAlias other.org",
		"example.com\x00",
		`exam"ple.com`,
		`exa\mple.com`,
		"${APACHE_RUN_USER}.example.com",
		"%{file:/etc/passwd}.com",
		"$2.example.com",
		"exämple.com",
		"example.com\xff",
	}
	checkEach(t, "CheckDomain", CheckDomain, taken, refused)
}

func TestCheckSubdomainLabel(t *testing.T) {
	taken := []string{"shop", "a", "0", "a-b", "www2", "wwww", "xn--9ca", strings.Repeat("a", 63)}
	refused := []string{
		"",
		"www",
		"-a",
		"a-",
		"-",
		"a.b",
		".",
		"..",
		"Shop",
		"a_b",
		"a b",
		"a/b",
		"*",
		strings.Repeat("a", 64),
		"shop\n",
		"shop\x00",
		`sh"op`,
		`sh\op`,
		"${APACHE_RUN_USER}",
		"%{file:/etc/passwd}",
		"$2",
		"shöp",
	}
	checkEach(t, "CheckSubdomainLabel", CheckSubdomainLabel, taken, refused)
}

func TestLongestSubdomainSiteNameIsAHostname(t *testing.T) {
	siteName := SubdomainSiteName(strings.Repeat("s", 63), domain80)
	if want := strings.Repeat("s", 63) + "." + domain80; siteName != want {
		t.Errorf("SubdomainSiteName = %q, want %q", siteName, want)
	}
	if len(siteName) > maxHostnameBytes || !isHostname(siteName) {
		t.Errorf("the site name of the longest label under the longest domain, %d bytes, is no hostname", len(siteName))
	}
}

func TestAnsweredNames(t *testing.T) {
	tests := []struct {
		name            string
		pointers        []string
		subdomainLabels []string
		want            []string
	}{
		{"a domain alone", nil, nil, []string{"example.com", "www.example.com"}},
		{
			"pointers and subdomains",
			[]string{"example.net", "other.org"},
			[]string{"shop", "blog"},
			[]string{
				"example.com", "www.example.com",
				"example.net", "www.example.net",
				"other.org", "www.other.org",
				"shop.example.com", "blog.example.com",
			},
		},
		{
			"a pointer that is a subdomain's site name stands twice",
			[]string{"shop.example.com"},
			[]string{"shop"},
			[]string{"example.com", "www.example.com", "shop.example.com", "www.shop.example.com", "shop.example.com"},
		},
	}
	for _, test := range tests {
		got := AnsweredNames("example.com", test.pointers, test.subdomainLabels)
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: AnsweredNames = %q, want %q", test.name, got, test.want)
		}
	}
}
