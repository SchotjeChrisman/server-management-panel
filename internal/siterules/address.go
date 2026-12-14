package siterules

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"net/netip"
)

const (
	minNetmaskBits = 8
	maxNetmaskBits = 32
)

var (
	errNoAddress       = errors.New("Give an IPv4 address such as 203.0.113.10, without leading zeros.")
	errUnusableAddress = errors.New("No site can answer on this address.")
	errNoNetmask       = fmt.Errorf("Give a netmask such as 255.255.255.0, from %d to %d bits.", minNetmaskBits, maxNetmaskBits)

	broadcastAddress = netip.AddrFrom4([4]byte{255, 255, 255, 255})
)

// CheckAddress is the rule of an address a site answers on: IPv4 in dotted form exactly as
// netip.Addr.String writes it, and not unspecified, loopback, link-local, multicast or
// 255.255.255.255. IPv6 is left out.
func CheckAddress(address string) error {
	parsed, isDotted := parseDotted(address)
	if !isDotted {
		return errNoAddress
	}
	if parsed.IsUnspecified() || parsed.IsLoopback() || parsed.IsLinkLocalUnicast() || parsed.IsMulticast() || parsed == broadcastAddress {
		return errUnusableAddress
	}
	return nil
}

// ParseNetmask reads a netmask in dotted form, 8 to 32 one-bits followed by zero-bits only, and
// returns the number of one-bits.
func ParseNetmask(netmask string) (oneBits int, err error) {
	parsed, isDotted := parseDotted(netmask)
	if !isDotted {
		return 0, errNoNetmask
	}
	fourBytes := parsed.As4()
	mask := binary.BigEndian.Uint32(fourBytes[:])
	oneBits = bits.LeadingZeros32(^mask)
	hasGap := mask<<oneBits != 0
	if hasGap || oneBits < minNetmaskBits {
		return 0, errNoNetmask
	}
	return oneBits, nil
}

// parseDotted reads four numbers joined by dots, written the one way netip.Addr.String writes
// them, so an address has one spelling in the database, in a request and in a file.
func parseDotted(text string) (parsed netip.Addr, isDotted bool) {
	parsed, err := netip.ParseAddr(text)
	if err != nil || !parsed.Is4() || parsed.String() != text {
		return netip.Addr{}, false
	}
	return parsed, true
}
