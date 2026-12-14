package dnsrules

import (
	"strings"
	"testing"
)

// zoneFileFragments are what no name, target or address may hold, wherever it stands: a space, a
// tab or a line break ends a field or a line of the zone file, ";" starts a comment, "(" and ")"
// join lines, a quote or a backslash is read as quoting, "$" starts a directive such as $INCLUDE
// or $GENERATE and "@" stands for the zone's name.
var zoneFileFragments = []string{
	" ", "\t", "\n", "\r", "\r\n", "\x00", ";", "(", ")", `"`, `\`, "$", "@",
	"$INCLUDE /etc/passwd", "$GENERATE 1-9 x$ A 1.2.3.4", "/", "\xff", "ä",
}

// textFragments are what no TXT value may hold: a quote or a backslash would end or escape the
// quotes it is written in, and anything outside 0x20 to 0x7E is no printable ASCII.
var textFragments = []string{`"`, `\`, "\n", "\r", "\t", "\x00", "\x1f", "\x7f", "\x80", "\xff", "ä"}

// withFragmentAtEveryPlace returns the value with the fragment put in before each of its bytes
// and after the last.
func withFragmentAtEveryPlace(value, fragment string) []string {
	var values []string
	for place := 0; place <= len(value); place++ {
		values = append(values, value[:place]+fragment+value[place:])
	}
	return values
}

func TestNoRuleTakesAZoneFileFragment(t *testing.T) {
	rules := []struct {
		name  string
		check func(typed string) error
		// valid is a typed value the rule takes, with every kind of character the rule lets in.
		valid string
	}{
		{"ParseName of A", nameRule(A), "*.web-01.shop"},
		{"ParseName of A, a full name", nameRule(A), "web-01.example.com."},
		{"ParseName of AAAA", nameRule(AAAA), "*.web-01"},
		{"ParseName of MX", nameRule(MX), "web-01.shop"},
		{"ParseName of NS", nameRule(NS), "example.com."},
		{"ParseName of CNAME", nameRule(CNAME), "*._acme-challenge.web-01"},
		{"ParseName of TXT", nameRule(TXT), "*._domainkey.web-01.example.com."},
		{"ParseValue of A", valueRule(A), "203.0.113.10"},
		{"ParseValue of AAAA", valueRule(AAAA), "2001:db8::a1"},
		{"ParseValue of CNAME", valueRule(CNAME), "_dmarc.web-01.example.net."},
		{"ParseValue of CNAME, a part", valueRule(CNAME), "_dmarc.web-01"},
		{"ParseValue of NS", valueRule(NS), "ns-1.example.net."},
		{"ParseValue of MX", valueRule(MX), "10 mail-1.example.net."},
		{"ParseValue of MX, a part", valueRule(MX), "10 mail-1"},
	}
	for _, rule := range rules {
		if err := rule.check(rule.valid); err != nil {
			t.Errorf("%s(%q) = %v, want it taken before anything is put into it", rule.name, rule.valid, err)
			continue
		}
		for _, fragment := range zoneFileFragments {
			for _, typed := range withFragmentAtEveryPlace(rule.valid, fragment) {
				if err := rule.check(typed); err == nil {
					t.Errorf("%s(%q) was taken, want it refused", rule.name, typed)
				}
			}
		}
	}
}

func TestNoTextTakesAQuotingFragment(t *testing.T) {
	check := valueRule(TXT)
	if err := check(zoneFileSyntaxText); err != nil {
		t.Fatalf("ParseValue of TXT(%q) = %v, want it taken before anything is put into it", zoneFileSyntaxText, err)
	}
	for _, fragment := range textFragments {
		for _, typed := range withFragmentAtEveryPlace(zoneFileSyntaxText, fragment) {
			if err := check(typed); err == nil {
				t.Errorf("ParseValue of TXT(%q) was taken, want it refused", typed)
			}
		}
	}
}

// What a rule takes is kept and written as it is, so it holds only the characters the package
// promises: for a name or a target lower-case letters, digits, "-", "_", "*" and dots.
func TestKeptNamesAndTargetsHoldOnlyLabelCharacters(t *testing.T) {
	const labelCharacters = "abcdefghijklmnopqrstuvwxyz0123456789-_*."
	typedValues := []string{
		"*._acme-challenge.web-01", "_dmarc.example.com.", "a.b.c.example.com.", "mail", "example.com.",
		"ns1.example.net", "_x._y.example.net.",
	}
	isOnlyLabelCharacters := func(kept string) bool {
		return !strings.ContainsFunc(kept, func(character rune) bool { return !strings.ContainsRune(labelCharacters, character) })
	}
	for _, recordType := range Types {
		for _, typed := range typedValues {
			if name, err := ParseName(recordType, typed, domain); err == nil && !isOnlyLabelCharacters(name) {
				t.Errorf("ParseName(%s, %q) kept %q", recordType, typed, name)
			}
			if recordType != CNAME && recordType != NS {
				continue
			}
			if target, _, err := ParseValue(recordType, typed, domain); err == nil && !isOnlyLabelCharacters(target) {
				t.Errorf("ParseValue(%s, %q) kept %q", recordType, typed, target)
			}
		}
	}
}

func nameRule(recordType Type) func(string) error {
	return func(typed string) error {
		_, err := ParseName(recordType, typed, domain)
		return err
	}
}

func valueRule(recordType Type) func(string) error {
	return func(typed string) error {
		_, _, err := ParseValue(recordType, typed, domain)
		return err
	}
}
