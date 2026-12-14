package notify

import (
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/settings"
)

const (
	maxAddressBytes = 2048
	addressScheme   = "https://"
	maxPort         = 65535
)

var (
	errNoWebhookAddress = errors.New("Give an address such as https://ntfy.example.net/server-panel: https, a hostname and not an IP address, and no user name, space or # in it.")
	errOwnName          = errors.New("This is the panel's own name. Give the address of the service that takes the notifications.")
)

// CheckWebhookAddress says whether a text is an address the webhook may send to: ASCII of at most
// 2048 bytes, "https://", a hostname by the panel's hostname rule that is none of ownNames, an
// optional port from 1 to 65535, and an optional path and query without spaces or control
// characters. It holds no user name or password, no fragment and no IP address. The error is a
// sentence to show.
//
// Where the name points is not looked at here: that is checked whenever a connection is made.
func CheckWebhookAddress(address string, ownNames []string) error {
	if len(address) > maxAddressBytes || strings.ContainsFunc(address, isNotVisibleASCII) || strings.Contains(address, "#") {
		return errNoWebhookAddress
	}
	afterScheme, hasScheme := strings.CutPrefix(address, addressScheme)
	if !hasScheme {
		return errNoWebhookAddress
	}
	hostAndPort := afterScheme
	if pathStart := strings.IndexAny(afterScheme, "/?"); pathStart >= 0 {
		hostAndPort = afterScheme[:pathStart]
	}
	host, port, hasPort := strings.Cut(hostAndPort, ":")
	// The hostname rule takes letters, digits, hyphens and dots only, so no "@" of a user name
	// and no bracket of an IPv6 address gets past it.
	if settings.CheckHostname(host) != nil || (hasPort && !isPort(port)) {
		return errNoWebhookAddress
	}
	if slices.Contains(ownNames, host) {
		return errOwnName
	}
	// What is left is the path and query; net/http must be able to read them when it sends.
	if _, err := url.Parse(address); err != nil {
		return errNoWebhookAddress
	}
	return nil
}

// isNotVisibleASCII says whether a character is a space, a control character or outside ASCII.
func isNotVisibleASCII(character rune) bool {
	return character <= ' ' || character >= 0x7F
}

// isPort says whether a text is a port from 1 to 65535, in digits without a leading zero.
func isPort(text string) bool {
	if strings.HasPrefix(text, "0") {
		return false
	}
	// ParseUint takes no sign, no space and no digits but 0 to 9.
	port, err := strconv.ParseUint(text, 10, 16)
	return err == nil && port >= 1 && port <= maxPort
}
