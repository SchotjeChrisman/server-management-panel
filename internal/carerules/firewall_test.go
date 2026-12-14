package carerules

import (
	"slices"
	"strings"
	"testing"
)

// Rule: a port is 1 to 65535 without sign, space or leading zero.
func TestParsePort(t *testing.T) {
	for text, want := range map[string]int{"1": 1, "22": 22, "65535": 65535} {
		if got, isPort := ParsePort(text); !isPort || got != want {
			t.Errorf("ParsePort(%q) = %d, %v; want %d", text, got, isPort, want)
		}
	}
	for _, text := range []string{"", "0", "65536", "080", "+80", "-80", " 80", "80 ", "8 0", "99999", "100000", "1e3", "٨٠"} {
		if _, isPort := ParsePort(text); isPort {
			t.Errorf("ParsePort(%q) taken, want it refused", text)
		}
	}
}

// Rule: a rule's ports are 1 to 15 items joined by "," or ", ", each a port or "a-b" with a below
// b; they are stored joined by ", ".
func TestParsePorts(t *testing.T) {
	taken := map[string]string{
		"22":                           "22",
		"80,443":                       "80, 443",
		"80, 443":                      "80, 443",
		"21, 49152-65534":              "21, 49152-65534",
		"21, 25, 587, 143, 993":        "21, 25, 587, 143, 993",
		"80, 70-90":                    "80, 70-90",
		"1-65535":                      "1-65535",
		strings.Repeat("1,", 14) + "1": strings.Repeat("1, ", 14) + "1",
	}
	for text, want := range taken {
		items, err := ParsePorts(text)
		if err != nil || PortsText(items) != want {
			t.Errorf("ParsePorts(%q) = %v, %v; want %q", text, items, err, want)
		}
	}
	refused := map[string]string{
		"nothing":                "",
		"port 0":                 "0",
		"port 65536":             "65536",
		"a leading zero":         "080",
		"a range of one port":    "80-80",
		"a range backwards":      "90-80",
		"16 items":               strings.Repeat("1, ", 15) + "1",
		"a semicolon":            "80;drop",
		"a rule after a ;":       "80; flush ruleset",
		"a line feed":            "80\n443",
		"a line feed at the end": "80\n",
		"two spaces":             "80,  443",
		"a space before a comma": "80 ,443",
		"a space in front":       " 80",
		"an empty item":          "80,,443",
		"a comma at the end":     "80,",
		"three ports in a range": "1-2-3",
		"an open range":          "80-",
		"braces":                 "{ 80 }",
		"a word":                 "http",
	}
	for what, text := range refused {
		if _, err := ParsePorts(text); err == nil {
			t.Errorf("%s (%q): taken, want it refused", what, text)
		}
	}
}

// Rule: a protocol is tcp, udp or both.
func TestIsProtocol(t *testing.T) {
	for _, text := range []string{ProtocolTCP, ProtocolUDP, ProtocolBoth} {
		if !IsProtocol(text) {
			t.Errorf("IsProtocol(%q) = false", text)
		}
	}
	for _, text := range []string{"", "TCP", "any", "tcp ", "icmp", "tcp,udp"} {
		if IsProtocol(text) {
			t.Errorf("IsProtocol(%q) = true", text)
		}
	}
}

// Rule: a source is empty or an IPv4 prefix of 8 to 32 bits with the host bits zero, as
// netip.Prefix.String writes it; an address without a slash is its /32 and shown without it.
func TestParseSource(t *testing.T) {
	taken := map[string]string{
		"":               "",
		"10.0.0.0/24":    "10.0.0.0/24",
		"10.0.0.0/8":     "10.0.0.0/8",
		"203.0.113.5":    "203.0.113.5/32",
		"203.0.113.5/32": "203.0.113.5/32",
	}
	for typed, want := range taken {
		if got, err := ParseSource(typed); err != nil || got != want {
			t.Errorf("ParseSource(%q) = %q, %v; want %q", typed, got, err, want)
		}
		if !IsSource(want) {
			t.Errorf("IsSource(%q) = false", want)
		}
	}
	refused := map[string]string{
		"host bits set":          "10.0.0.1/24",
		"7 bits":                 "10.0.0.0/7",
		"no bits":                "0.0.0.0/0",
		"an IPv6 prefix":         "2001:db8::/64",
		"an IPv6 address":        "2001:db8::1",
		"a mapped address":       "::ffff:10.0.0.1",
		"a leading zero":         "010.0.0.0/8",
		"a leading zero in bits": "10.0.0.0/08",
		"33 bits":                "10.0.0.0/33",
		"a space":                " 10.0.0.0/24",
		"a line feed":            "10.0.0.0/24\n",
		"a zone":                 "10.0.0.1%eth0",
		"a name":                 "example.com",
		"a rule behind it":       "10.0.0.0/24 accept",
		"an empty prefix":        "/24",
		"an empty mask":          "10.0.0.0/",
	}
	for what, typed := range refused {
		if _, err := ParseSource(typed); err == nil {
			t.Errorf("%s (%q): taken, want it refused", what, typed)
		}
	}
	if IsSource("203.0.113.5") {
		t.Error("IsSource takes an address without its /32, which the root service gets only with it")
	}
	if got := ShownSource("203.0.113.5/32"); got != "203.0.113.5" {
		t.Errorf("ShownSource(/32) = %q", got)
	}
	if got := ShownSource("10.0.0.0/24"); got != "10.0.0.0/24" {
		t.Errorf("ShownSource(/24) = %q", got)
	}
}

// Rule: a note is 0 to 100 characters on one line.
func TestCheckNote(t *testing.T) {
	for _, note := range []string{"", "SSH", strings.Repeat("é", MaxNoteCharacters)} {
		if err := CheckNote(note); err != nil {
			t.Errorf("CheckNote(%q) = %v", note, err)
		}
	}
	for _, note := range []string{"a\x00b", "a\tb", "a\nb", "a\rb", "a\x7fb", strings.Repeat("a", MaxNoteCharacters+1), "\xff"} {
		if err := CheckNote(note); err == nil {
			t.Errorf("CheckNote(%q) taken", note)
		}
	}
}

// Rule: the firewall holds at most 100 rules, each in its stored form, and no two with the same
// ports, protocol and source.
func TestCheckFirewallRules(t *testing.T) {
	web := FirewallRule{Ports: "80, 443", Protocol: ProtocolTCP}
	rules := []FirewallRule{
		{Ports: "22", Protocol: ProtocolTCP},
		web,
		{Ports: "80, 443", Protocol: ProtocolUDP},
		{Ports: "80, 443", Protocol: ProtocolTCP, Source: "10.0.0.0/24"},
		{Ports: "53", Protocol: ProtocolBoth, Source: "203.0.113.5/32"},
	}
	if err := CheckFirewallRules(rules); err != nil {
		t.Fatalf("CheckFirewallRules(valid) = %v", err)
	}
	if err := CheckFirewallRules(append(slices.Clone(rules), web)); err != ErrRuleTwice {
		t.Errorf("a rule twice: got %v, want %v", err, ErrRuleTwice)
	}
	full := make([]FirewallRule, 0, MaxFirewallRules+1)
	for port := 1; port <= MaxFirewallRules; port++ {
		full = append(full, FirewallRule{Ports: PortsText([]PortItem{{First: port, Last: port}}), Protocol: ProtocolTCP})
	}
	if err := CheckFirewallRules(full); err != nil {
		t.Errorf("100 rules: %v", err)
	}
	full = append(full, FirewallRule{Ports: "999", Protocol: ProtocolTCP})
	if err := CheckFirewallRules(full); err != ErrTooManyRules {
		t.Errorf("101 rules: got %v, want %v", err, ErrTooManyRules)
	}
	notStored := map[string]FirewallRule{
		"ports without the space":  {Ports: "80,443", Protocol: ProtocolTCP},
		"ports with a ;":           {Ports: "80; flush ruleset", Protocol: ProtocolTCP},
		"no ports":                 {Protocol: ProtocolTCP},
		"no protocol":              {Ports: "80"},
		"a protocol in capitals":   {Ports: "80", Protocol: "TCP"},
		"a source without its /32": {Ports: "80", Protocol: ProtocolTCP, Source: "203.0.113.5"},
		"a source with host bits":  {Ports: "80", Protocol: ProtocolTCP, Source: "10.0.0.1/24"},
		"an IPv6 source":           {Ports: "80", Protocol: ProtocolTCP, Source: "2001:db8::/64"},
		"a source with a rule":     {Ports: "80", Protocol: ProtocolTCP, Source: "10.0.0.0/24 accept"},
	}
	for what, rule := range notStored {
		if err := CheckFirewallRules([]FirewallRule{rule}); err == nil {
			t.Errorf("%s: taken, want it refused", what)
		}
	}
}
