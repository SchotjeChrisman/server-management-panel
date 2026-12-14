// Package publicaddress holds the fixed lists of addresses that are not on the public internet
// and the one test of an address against them. Everything the panel dials at an address that a
// name of somebody's choosing gave (the webhook, the panel's releases, and the heartbeat and site
// checks of monitoring) is tested with it on the address actually dialled. It uses nothing of the
// panel.
package publicaddress

import (
	"net/netip"
	"slices"
)

// The lists are fixed here and not taken from netip's Is... methods, which let 100.64.0.0/10,
// 198.18.0.0/15, 240.0.0.0/4, 64:ff9b::/96 and 2002::/16 through.
var (
	// refusedIPv4 is what is not public among IPv4 addresses: this network, private and shared
	// address space, loopback, link-local, the protocol and documentation blocks, 6to4 relays,
	// benchmarking, multicast and everything above it.
	refusedIPv4 = prefixes(
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3",
	)
	// publicIPv6 is the only part of IPv6 that holds public addresses. Staying inside it shuts
	// out ::/96, 64:ff9b::/96, 64:ff9b:1::/48, 100::/64, fc00::/7, fe80::/10, fec0::/10 and ff00::/8.
	publicIPv6 = netip.MustParsePrefix("2000::/3")
	// refusedIPv6 is what is not public inside publicIPv6: the protocol block with Teredo,
	// documentation, and 6to4, which carries an IPv4 address of anybody's choosing.
	refusedIPv6 = prefixes("2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20")
)

func prefixes(texts ...string) []netip.Prefix {
	parsed := make([]netip.Prefix, len(texts))
	for position, text := range texts {
		parsed[position] = netip.MustParsePrefix(text)
	}
	return parsed
}

// IsPublicAddress says whether an address is one on the public internet, so that a name that
// points inward, at first or later, reaches nothing on the server, its network or its
// overlay network. An IPv4 address written as IPv6 is judged as the IPv4 address it is.
func IsPublicAddress(address netip.Addr) bool {
	address = address.Unmap()
	if address.Is4() {
		return !isIn(refusedIPv4, address)
	}
	return publicIPv6.Contains(address) && !isIn(refusedIPv6, address)
}

func isIn(list []netip.Prefix, address netip.Addr) bool {
	return slices.ContainsFunc(list, func(prefix netip.Prefix) bool { return prefix.Contains(address) })
}
