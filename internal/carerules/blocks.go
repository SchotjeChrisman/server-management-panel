package carerules

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

const (
	MaxBlockedAddresses = 1000
	// AutomaticBlockSeconds is how long a block made after failed sign-ins lasts, and
	// MaxBlockSeconds the longest block, the longest a block by hand can be.
	AutomaticBlockSeconds = 3600
	MaxBlockSeconds       = 2592000

	// ipv6BlockBits is the part of an IPv6 address a block holds: a single line has a /64 or
	// more, so one IPv6 address would cost an attacker nothing.
	ipv6BlockBits   = 64
	ipv6BlockSuffix = "/64"
)

// HandBlockSeconds are the lengths an admin chooses from: an hour, a day, a week, 30 days.
var HandBlockSeconds = []int{3600, 86400, 604800, MaxBlockSeconds}

var (
	ErrBlockTwice     = errors.New("This address is blocked already.")
	ErrTooManyBlocks  = fmt.Errorf("At most %d addresses are blocked at one moment.", MaxBlockedAddresses)
	errNoAddress      = errors.New("Give one IPv4 or IPv6 address, such as 203.0.113.200. An IPv6 address blocks its /64.")
	errAddressKind    = errors.New("This address cannot be blocked: it is unspecified, loopback, link-local or multicast.")
	errNoBlockSeconds = fmt.Errorf("A block lasts 1 to %d seconds.", MaxBlockSeconds)
)

// AddressKey is what failed sign-ins of an address are counted under and what a block of it
// holds: an IPv4 address as itself, unmapped from IPv4-mapped IPv6, and an IPv6 address as the
// first address of its /64, without its zone.
func AddressKey(address netip.Addr) netip.Addr {
	address = address.Unmap().WithZone("")
	if address.Is4() {
		return address
	}
	return netip.PrefixFrom(address, ipv6BlockBits).Masked().Addr()
}

// ParseBlockedAddress reads an address, as an admin typed it or as a request came from it, and
// returns the block that holds it as it is stored and sent: the address of AddressKey as
// netip.Addr.String writes it. Refused: an address with a zone, and one that is, or whose /64 is,
// unspecified, loopback, link-local or multicast.
func ParseBlockedAddress(typed string) (string, error) {
	address, err := netip.ParseAddr(typed)
	if err != nil || address.Zone() != "" {
		return "", errNoAddress
	}
	address = address.Unmap()
	key := AddressKey(address)
	if cannotBeBlocked(address) || cannotBeBlocked(key) {
		return "", errAddressKind
	}
	return key.String(), nil
}

func cannotBeBlocked(address netip.Addr) bool {
	return address.IsUnspecified() || address.IsLoopback() || address.IsLinkLocalUnicast() ||
		address.IsLinkLocalMulticast() || address.IsMulticast()
}

// IsBlockedAddress says whether a text is a block in the form ParseBlockedAddress returns, so an
// IPv6 one has its last 64 bits zero.
func IsBlockedAddress(text string) bool {
	stored, err := ParseBlockedAddress(text)
	return err == nil && stored == text
}

// BlockHolds says whether a stored block holds the address: the address itself for IPv4, its /64
// for IPv6.
func BlockHolds(block string, address netip.Addr) bool {
	blocked, err := netip.ParseAddr(block)
	return err == nil && blocked == AddressKey(address)
}

// ShownBlockedAddress is a stored block as the pages show it: an IPv6 one with "/64" behind it.
func ShownBlockedAddress(block string) string {
	if strings.Contains(block, ":") {
		return block + ipv6BlockSuffix
	}
	return block
}

// IsHandBlockSeconds says whether a length is one an admin can choose.
func IsHandBlockSeconds(seconds int) bool {
	return slices.Contains(HandBlockSeconds, seconds)
}

// Block is an address in the firewall's sets with the seconds it has left there.
type Block struct {
	Address string
	Seconds int
}

// CheckBlocks checks the blocks of a firewall file: each address in its stored form with 1 to
// 2592000 seconds, at most 1000 of them, and no address twice.
func CheckBlocks(blocks []Block) error {
	if len(blocks) > MaxBlockedAddresses {
		return ErrTooManyBlocks
	}
	for index, block := range blocks {
		if !IsBlockedAddress(block.Address) {
			return errNoAddress
		}
		if block.Seconds < 1 || block.Seconds > MaxBlockSeconds {
			return errNoBlockSeconds
		}
		if slices.ContainsFunc(blocks[:index], func(earlier Block) bool { return earlier.Address == block.Address }) {
			return ErrBlockTwice
		}
	}
	return nil
}
