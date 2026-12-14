package carerules

import (
	"fmt"
	"net/netip"
	"testing"
)

// Rule: a blocked address is an IPv4 address as netip.Addr.String writes it after Unmap, or the
// first address of the /64 that holds an IPv6 one; never with a zone, never unspecified,
// loopback, link-local or multicast.
func TestParseBlockedAddress(t *testing.T) {
	taken := map[string]string{
		"203.0.113.200":                    "203.0.113.200",
		"::ffff:203.0.113.200":             "203.0.113.200",
		"2001:db8:1:2::abcd":               "2001:db8:1:2::",
		"2001:db8:1:2:ffff:ffff:ffff:ffff": "2001:db8:1:2::",
		"2001:DB8:1:2::1":                  "2001:db8:1:2::",
		"2001:db8:1:2::":                   "2001:db8:1:2::",
	}
	for typed, want := range taken {
		got, err := ParseBlockedAddress(typed)
		if err != nil || got != want {
			t.Errorf("ParseBlockedAddress(%q) = %q, %v; want %q", typed, got, err, want)
		}
		if !IsBlockedAddress(want) {
			t.Errorf("IsBlockedAddress(%q) = false", want)
		}
	}
	refused := map[string]string{
		"a zone":                     "fe80::1%eth0",
		"a zone on a global address": "2001:db8::1%eth0",
		"IPv4 loopback":              "127.0.0.1",
		"IPv4 loopback, mapped":      "::ffff:127.0.0.1",
		"IPv6 loopback":              "::1",
		"unspecified":                "0.0.0.0",
		"IPv6 unspecified":           "::",
		"a /64 that is unspecified":  "::5",
		"IPv4 link-local":            "169.254.1.1",
		"IPv6 link-local":            "fe80::1",
		"IPv4 multicast":             "224.0.0.1",
		"IPv6 multicast":             "ff02::1",
		"a prefix":                   "203.0.113.0/24",
		"a /64 typed":                "2001:db8:1:2::/64",
		"a leading zero":             "203.0.113.020",
		"a space":                    "203.0.113.200 ",
		"a line feed":                "203.0.113.200\n",
		"a set element behind it":    "203.0.113.200, 10.0.0.1",
		"nothing":                    "",
		"a name":                     "example.com",
	}
	for what, typed := range refused {
		if _, err := ParseBlockedAddress(typed); err == nil {
			t.Errorf("%s (%q): taken, want it refused", what, typed)
		}
	}
	for _, text := range []string{"::ffff:203.0.113.200", "2001:db8:1:2::abcd", "2001:DB8:1:2::"} {
		if IsBlockedAddress(text) {
			t.Errorf("IsBlockedAddress(%q) = true, want only the stored form taken", text)
		}
	}
}

// Rule: a block holds its IPv4 address, or every address of its /64; so a block that holds the
// server's own address or the requester's is found before it is made.
func TestBlockHolds(t *testing.T) {
	serverAddress := netip.MustParseAddr("2001:db8:1:2::abcd")
	block, err := ParseBlockedAddress("2001:db8:1:2::5")
	if err != nil {
		t.Fatal(err)
	}
	if !BlockHolds(block, serverAddress) {
		t.Errorf("the block %q does not hold the server's own %v in its /64", block, serverAddress)
	}
	if BlockHolds(block, netip.MustParseAddr("2001:db8:1:3::5")) {
		t.Error("the block holds an address of the next /64")
	}
	if !BlockHolds("203.0.113.200", netip.MustParseAddr("::ffff:203.0.113.200")) {
		t.Error("an IPv4 block does not hold its address mapped into IPv6")
	}
	if BlockHolds("203.0.113.200", netip.MustParseAddr("203.0.113.201")) {
		t.Error("an IPv4 block holds its neighbour")
	}
	if BlockHolds("not an address", serverAddress) {
		t.Error("a broken block holds an address")
	}
	if got := AddressKey(netip.MustParseAddr("fe80::1:2%eth0")); got != netip.MustParseAddr("fe80::") {
		t.Errorf("AddressKey drops neither zone nor host bits: %v", got)
	}
	if got := ShownBlockedAddress("2001:db8:1:2::"); got != "2001:db8:1:2::/64" {
		t.Errorf("ShownBlockedAddress(IPv6) = %q", got)
	}
	if got := ShownBlockedAddress("203.0.113.200"); got != "203.0.113.200" {
		t.Errorf("ShownBlockedAddress(IPv4) = %q", got)
	}
}

// Rule: a block by hand lasts an hour, a day, a week or 30 days.
func TestIsHandBlockSeconds(t *testing.T) {
	for _, seconds := range []int{3600, 86400, 604800, 2592000} {
		if !IsHandBlockSeconds(seconds) {
			t.Errorf("IsHandBlockSeconds(%d) = false", seconds)
		}
	}
	for _, seconds := range []int{0, 1, 3599, 2592001, -3600} {
		if IsHandBlockSeconds(seconds) {
			t.Errorf("IsHandBlockSeconds(%d) = true", seconds)
		}
	}
}

// Rule: at most 1000 blocks, each a stored address with 1 to 2592000 seconds, none twice.
func TestCheckBlocks(t *testing.T) {
	blocks := []Block{{Address: "203.0.113.200", Seconds: 1}, {Address: "2001:db8:1:2::", Seconds: MaxBlockSeconds}}
	if err := CheckBlocks(blocks); err != nil {
		t.Fatalf("CheckBlocks(valid) = %v", err)
	}
	refused := map[string][]Block{
		"0 seconds":            {{Address: "203.0.113.200", Seconds: 0}},
		"one second too many":  {{Address: "203.0.113.200", Seconds: MaxBlockSeconds + 1}},
		"an IPv6 address":      {{Address: "2001:db8:1:2::1", Seconds: 60}},
		"a mapped address":     {{Address: "::ffff:203.0.113.200", Seconds: 60}},
		"loopback":             {{Address: "127.0.0.1", Seconds: 60}},
		"an element behind it": {{Address: "203.0.113.200 timeout 1s, 10.0.0.1", Seconds: 60}},
		"an address twice":     {{Address: "203.0.113.200", Seconds: 60}, {Address: "203.0.113.200", Seconds: 70}},
	}
	for what, blocks := range refused {
		if err := CheckBlocks(blocks); err == nil {
			t.Errorf("%s: taken, want it refused", what)
		}
	}
	full := make([]Block, 0, MaxBlockedAddresses+1)
	for number := range MaxBlockedAddresses {
		full = append(full, Block{Address: fmt.Sprintf("198.51.%d.%d", number/250, number%250+1), Seconds: 60})
	}
	if err := CheckBlocks(full); err != nil {
		t.Errorf("1000 blocks: %v", err)
	}
	full = append(full, Block{Address: "203.0.113.1", Seconds: 60})
	if err := CheckBlocks(full); err != ErrTooManyBlocks {
		t.Errorf("1001 blocks: got %v, want %v", err, ErrTooManyBlocks)
	}
}
