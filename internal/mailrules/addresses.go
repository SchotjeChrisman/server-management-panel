package mailrules

import (
	"errors"
	"fmt"
	"strings"

	"serverpanel/internal/siterules"
)

const (
	maxLocalPartBytes = 64
	maxAddressBytes   = 254
	// A local part is narrower than milestone 1's e-mail rule: every sign it leaves out means
	// something in the files Exim reads.
	localPartFirstCharacters = letters + digits
	localPartCharacters      = localPartFirstCharacters + "._+-="
	addressSplitter          = "@"
	addressSeparator         = ","

	// MaxDestinationAddresses is the most addresses one forwarder sends to.
	MaxDestinationAddresses = 10
	// DestinationFail returns a message to its sender; DestinationBlackhole throws it away. Each
	// stands alone as a forwarder's destination, and DestinationBlackhole is also the catch-all's
	// "Ignore".
	DestinationFail      = ":fail:"
	DestinationBlackhole = ":blackhole:"
)

var (
	errNoAddress     = errors.New("Give an address such as name@example.com, whose part before @ holds only letters, digits and . _ + - =.")
	errNoDestination = fmt.Errorf("Give :fail:, :blackhole: or 1 to %d addresses such as name@example.com, with commas between them and no spaces.", MaxDestinationAddresses)
	errNoCatchAll    = errors.New("Choose Fail, Ignore or an address such as name@example.com.")
)

// CheckOutsideAddress is the rule of an address the server sends to: a forwarder's destination, a
// catch-all address, a CC, a blocked address and the receiver of mail the panel sends. A local
// part of 1 to 64 of A-Z, a-z, 0-9, ".", "_", "+", "-" and "=", beginning with a letter or digit,
// not ending in a period and without two periods in a row; "@"; a hostname by the panel's
// hostname rule; at most 254 bytes in all.
func CheckOutsideAddress(address string) error {
	local, host, hasSplitter := strings.Cut(address, addressSplitter)
	if !hasSplitter || len(address) > maxAddressBytes || !isLocalPart(local) || !siterules.IsHostname(host) {
		return errNoAddress
	}
	return nil
}

func isLocalPart(local string) bool {
	if local == "" || len(local) > maxLocalPartBytes || !hasOnly(local, localPartCharacters) {
		return false
	}
	if !strings.ContainsRune(localPartFirstCharacters, rune(local[0])) {
		return false
	}
	return !strings.HasSuffix(local, ".") && !strings.Contains(local, twoPeriods)
}

// TypedOutsideAddress makes the capitals of a typed address's hostname small and checks it by the
// outside address rule. The local part stays as typed.
func TypedOutsideAddress(typed string) (string, error) {
	address := lowerHostname(typed)
	if err := CheckOutsideAddress(address); err != nil {
		return "", err
	}
	return address, nil
}

// lowerHostname makes the capitals after the first "@" small.
func lowerHostname(address string) string {
	local, host, hasSplitter := strings.Cut(address, addressSplitter)
	if !hasSplitter {
		return address
	}
	return local + addressSplitter + lowerASCII(host)
}

// CheckDestination is the rule of a forwarder's destination: DestinationFail alone,
// DestinationBlackhole alone, or 1 to 10 outside addresses with commas between them and no
// spaces, none twice.
func CheckDestination(destination string) error {
	if destination == DestinationFail || destination == DestinationBlackhole {
		return nil
	}
	addresses := strings.Split(destination, addressSeparator)
	if len(addresses) > MaxDestinationAddresses {
		return errNoDestination
	}
	for _, address := range addresses {
		if CheckOutsideAddress(address) != nil {
			return errNoDestination
		}
	}
	if address, isRepeated := siterules.Repeated(addresses); isRepeated {
		return fmt.Errorf("%s is named twice.", address)
	}
	return nil
}

// TypedDestination makes the capitals of each typed address's hostname small and checks the
// destination by its rule.
func TypedDestination(typed string) (string, error) {
	addresses := strings.Split(typed, addressSeparator)
	for index, address := range addresses {
		addresses[index] = lowerHostname(address)
	}
	destination := strings.Join(addresses, addressSeparator)
	if err := CheckDestination(destination); err != nil {
		return "", err
	}
	return destination, nil
}

// CheckCatchAll is the rule of a domain's catch-all as the root service gets it: empty for
// "Fail", DestinationBlackhole for "Ignore", or an outside address.
func CheckCatchAll(catchAll string) error {
	if catchAll == "" || catchAll == DestinationBlackhole {
		return nil
	}
	if CheckOutsideAddress(catchAll) != nil {
		return errNoCatchAll
	}
	return nil
}
