package monitorrules

import (
	"errors"
	"strings"
	"testing"
)

var ownNames = []string{"panel.example.com", "old-panel.example.com"}

// Rule: a check's host is a hostname by the panel's rule, never an IP address, never the panel's
// own name or its previous one.
func TestCheckHost(t *testing.T) {
	for _, host := range []string{"shop.example.org", "mail.example.com", "a-1.b2.example"} {
		if err := CheckHost(host, ownNames); err != nil {
			t.Errorf("CheckHost(%q) = %v, want it taken", host, err)
		}
	}
	refused := []string{
		"127.0.0.1", "[::1]", "::1", "localhost", "2130706433", "0x7f.1", "10.0.0.5", "169.254.169.254",
		"under_score.example", "trailing.dot.example.", "Shop.example.org", "-x.example", "x..example", "",
		"shop.example.org:80", "x@shop.example.org", strings.Repeat("a", 64) + ".example",
	}
	for _, host := range refused {
		if err := CheckHost(host, ownNames); err == nil {
			t.Errorf("CheckHost(%q) taken, want it refused", host)
		}
	}
	for _, host := range ownNames {
		if err := CheckHost(host, ownNames); !errors.Is(err, errOwnName) {
			t.Errorf("CheckHost(%q) = %v, want the own name refused", host, err)
		}
	}
}

// Rule: the numbers of a check's form each have their range or their list.
func TestCheckNumbers(t *testing.T) {
	type parser func(string) (int, error)
	tests := map[string]struct {
		parse   parser
		taken   map[string]int
		refused []string
	}{
		"expected status": {ParseExpectedStatus,
			map[string]int{"100": 100, "200": 200, "599": 599},
			[]string{"99", "600", "", "2OO", "0200", "-200", "200.0"}},
		"give up after": {ParseTimeoutSeconds,
			map[string]int{"1": 1, "10": 10, "30": 30},
			[]string{"0", "31", "", "1.5", " 10"}},
		"every": {ParseEverySeconds,
			map[string]int{"60": 60, "300": 300, "900": 900, "3600": 3600},
			[]string{"0", "30", "59", "61", "120", "600", "1800", "7200", "86400", ""}},
		"count it as down after": {ParseFailuresForDown,
			map[string]int{"1": 1, "2": 2, "3": 3, "5": 5},
			[]string{"0", "4", "6", "10", ""}},
		"port": {ParseCheckPort,
			map[string]int{"1": 1, "25": 25, "65535": 65535},
			[]string{"0", "65536", "080", "", "25 "}},
	}
	for field, test := range tests {
		for typed, want := range test.taken {
			if got, err := test.parse(typed); err != nil || got != want {
				t.Errorf("%s %q = %d, %v; want %d", field, typed, got, err, want)
			}
		}
		for _, typed := range test.refused {
			if got, err := test.parse(typed); err == nil {
				t.Errorf("%s %q = %d, want it refused", field, typed, got)
			}
		}
	}
}

// Rule: a DNS record check asks for A, AAAA, CNAME, MX, NS or TXT.
func TestCheckRecordType(t *testing.T) {
	for _, recordType := range RecordTypes {
		if err := CheckRecordType(recordType); err != nil {
			t.Errorf("CheckRecordType(%q) = %v", recordType, err)
		}
	}
	for _, recordType := range []string{"", "a", "SOA", "PTR", "ANY", "A "} {
		if err := CheckRecordType(recordType); err == nil {
			t.Errorf("CheckRecordType(%q) taken, want it refused", recordType)
		}
	}
}

// Rule: "Page must contain" is 0 to 200 bytes of one line and "Expected" 0 to 255.
func TestCheckTexts(t *testing.T) {
	tests := map[string]struct {
		check    func(string) (string, error)
		maxBytes int
	}{
		"page must contain": {CheckPageText, 200},
		"expected":          {CheckExpectedAnswer, 255},
	}
	for field, test := range tests {
		for _, typed := range []string{"", "Thank you", strings.Repeat("a", test.maxBytes), strings.Repeat("é", test.maxBytes/2)} {
			if got, err := test.check(typed); err != nil || got != typed {
				t.Errorf("%s %q = %q, %v; want it kept", field, typed, got, err)
			}
		}
		refused := []string{strings.Repeat("a", test.maxBytes+1), strings.Repeat("é", test.maxBytes/2+1), "two\nlines", "a\r\nb"}
		for _, typed := range refused {
			if _, err := test.check(typed); err == nil {
				t.Errorf("%s %q taken, want it refused", field, typed)
			}
		}
	}
}

// Rule: a check's kind is web, port, ping or dns.
func TestKindIsKnown(t *testing.T) {
	for _, kind := range []Kind{"web", "port", "ping", "dns"} {
		if !kind.IsKnown() {
			t.Errorf("%q is not known", kind)
		}
	}
	for _, kind := range []Kind{"", "Web", "http", "icmp"} {
		if kind.IsKnown() {
			t.Errorf("%q is known", kind)
		}
	}
}
