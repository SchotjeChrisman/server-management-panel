package monitorrules

import (
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/carerules"
)

const (
	maxAddressBytes  = 2048
	maxPathBytes     = 2000
	schemeSeparator  = "://"
	portSeparator    = ":"
	pathStart        = "/"
	refusedInPath    = `#\`
	firstVisibleByte = '!'
	lastVisibleByte  = '~'
)

// Schemes are the schemes a Web page check's address may begin with, in small letters.
var Schemes = []string{"http", "https"}

var errNoAddress = errors.New("Give an address such as https://shop.example.org/checkout: http:// or https://, " +
	"a hostname and not an IP address, an optional port, then a path without spaces, # or \\.")

// Address is what a Web page check asks, stored in its parts. Port is 0 when the address names
// none.
type Address struct {
	Scheme string
	Host   string
	Port   int
	Path   string
}

// String puts the address together as it is shown and asked: <scheme>://<host>[:<port>]<path>.
func (address Address) String() string {
	text := address.Scheme + schemeSeparator + address.Host
	if address.Port != 0 {
		text += portSeparator + strconv.Itoa(address.Port)
	}
	return text + address.Path
}

// ParseAddress takes a typed address apart without a URL library: at most 2048 bytes; "http://"
// or "https://" in small letters; up to the first "/" or the end the host by CheckHost and, after
// a ":", a port of 1 to 65535; then the path, empty or "/" and visible ASCII without "#" and "\",
// at most 2000 bytes. The host rule has letters, digits, "-" and "." alone, so a user name, an
// address in brackets, a "%", a "?" and a space cannot stand before the path. An address net/url
// would read otherwise is refused as well.
func ParseAddress(typed string, ownNames []string) (Address, error) {
	if len(typed) > maxAddressBytes {
		return Address{}, errNoAddress
	}
	scheme, rest, hasScheme := strings.Cut(typed, schemeSeparator)
	if !hasScheme || !slices.Contains(Schemes, scheme) {
		return Address{}, errNoAddress
	}
	hostAndPort, path := rest, ""
	if slash := strings.Index(rest, pathStart); slash >= 0 {
		hostAndPort, path = rest[:slash], rest[slash:]
	}
	host, portText, hasPort := strings.Cut(hostAndPort, portSeparator)
	if err := CheckHost(host, ownNames); err != nil {
		if errors.Is(err, errOwnName) {
			return Address{}, err
		}
		return Address{}, errNoAddress
	}
	address := Address{Scheme: scheme, Host: host, Path: path}
	if hasPort {
		port, isPort := carerules.ParsePort(portText)
		if !isPort {
			return Address{}, errNoAddress
		}
		address.Port = port
	}
	if !isPath(path) || !address.IsReadAlikeByURLParser() {
		return Address{}, errNoAddress
	}
	return address, nil
}

// IsReadAlikeByURLParser says whether net/url reads the put-together address with the same
// scheme, host and port and without a user name. A run checks it again before it connects, so
// that the address net/http dials is the one this package took apart.
func (address Address) IsReadAlikeByURLParser() bool {
	parsed, err := url.Parse(address.String())
	if err != nil {
		return false
	}
	port := ""
	if address.Port != 0 {
		port = strconv.Itoa(address.Port)
	}
	return parsed.Scheme == address.Scheme && parsed.User == nil && parsed.Hostname() == address.Host && parsed.Port() == port
}

// isPath says whether a path is empty, or "/" and visible ASCII without "#" and "\", at most
// 2000 bytes in all. A space, a line end and a second request line therefore never get in.
func isPath(path string) bool {
	if path == "" {
		return true
	}
	if !strings.HasPrefix(path, pathStart) || len(path) > maxPathBytes || strings.ContainsAny(path, refusedInPath) {
		return false
	}
	for index := range len(path) {
		if path[index] < firstVisibleByte || path[index] > lastVisibleByte {
			return false
		}
	}
	return true
}
