package monitorrules

import (
	"errors"
	"fmt"
	"slices"

	"serverpanel/internal/carerules"
	"serverpanel/internal/plaintext"
	"serverpanel/internal/siterules"
)

// Kind is what a check asks. A user's check is always a Web page.
type Kind string

const (
	KindWeb  Kind = "web"
	KindPort Kind = "port"
	KindPing Kind = "ping"
	KindDNS  Kind = "dns"
)

// Kinds are the kinds in the order the form offers them.
var Kinds = []Kind{KindWeb, KindPort, KindPing, KindDNS}

// IsKnown says whether a kind is one of Kinds.
func (kind Kind) IsKnown() bool {
	return slices.Contains(Kinds, kind)
}

// What a new check's form opens with.
const (
	DefaultExpectedStatus  = 200
	DefaultTimeoutSeconds  = 10
	DefaultEverySeconds    = 60
	DefaultFailuresForDown = 2
)

// The offered choices of a check's form.
var (
	EverySeconds    = []int{60, 300, 900, 3600}
	FailuresForDown = []int{1, 2, 3, 5}
	RecordTypes     = []string{"A", "AAAA", "CNAME", "MX", "NS", "TXT"}
)

const (
	minExpectedStatus      = 100
	maxExpectedStatus      = 599
	minTimeoutSeconds      = 1
	maxTimeoutSeconds      = 30
	maxPageTextBytes       = 200
	maxExpectedAnswerBytes = 255
)

var (
	errNoHost = errors.New("Give a hostname such as shop.example.org: two or more parts joined by dots, " +
		"each of lower-case letters, digits and hyphens, and not an IP address.")
	errOwnName          = errors.New("This is the panel's own name. A check asks another host.")
	errNoExpectedStatus = fmt.Errorf("Give a status from %d to %d.", minExpectedStatus, maxExpectedStatus)
	errNoTimeout        = fmt.Errorf("Give a number of seconds from %d to %d.", minTimeoutSeconds, maxTimeoutSeconds)
	errNoPort           = errors.New("Give a port from 1 to 65535.")
)

// pageTextRule and expectedAnswerRule are the one-line rule; their lengths in bytes are checked
// besides.
var (
	pageTextRule       = plaintext.Rule{MaxLength: maxPageTextBytes}
	expectedAnswerRule = plaintext.Rule{MaxLength: maxExpectedAnswerBytes}
)

// CheckHost is the rule of a check's host: a hostname by the panel's rule, so never an IP
// address, and none of ownNames, the panel's own hostname and its previous one.
func CheckHost(host string, ownNames []string) error {
	if !siterules.IsHostname(host) {
		return errNoHost
	}
	if slices.Contains(ownNames, host) {
		return errOwnName
	}
	return nil
}

// ParseCheckPort reads a Port check's port: 1 to 65535 without sign, space or leading zero.
func ParseCheckPort(typed string) (int, error) {
	port, isPort := carerules.ParsePort(typed)
	if !isPort {
		return 0, errNoPort
	}
	return port, nil
}

// ParseExpectedStatus reads a Web page check's expected status: 100 to 599.
func ParseExpectedStatus(typed string) (int, error) {
	return parseInRange(typed, minExpectedStatus, maxExpectedStatus, errNoExpectedStatus)
}

// ParseTimeoutSeconds reads "Give up after": 1 to 30 seconds.
func ParseTimeoutSeconds(typed string) (int, error) {
	return parseInRange(typed, minTimeoutSeconds, maxTimeoutSeconds, errNoTimeout)
}

// ParseEverySeconds reads "Every": one of EverySeconds.
func ParseEverySeconds(chosen string) (int, error) {
	return parseOffered(chosen, EverySeconds)
}

// ParseFailuresForDown reads "Count it as down after": one of FailuresForDown.
func ParseFailuresForDown(chosen string) (int, error) {
	return parseOffered(chosen, FailuresForDown)
}

// CheckRecordType is the rule of a DNS record check's type: one of RecordTypes.
func CheckRecordType(chosen string) error {
	if !slices.Contains(RecordTypes, chosen) {
		return errNotOffered
	}
	return nil
}

// CheckPageText returns "Page must contain" as it is to be stored: 0 to 200 bytes of one line.
func CheckPageText(typed string) (string, error) {
	return checkTextBytes(pageTextRule, typed)
}

// CheckExpectedAnswer returns a DNS record check's "Expected" as it is to be stored: 0 to 255
// bytes of one line.
func CheckExpectedAnswer(typed string) (string, error) {
	return checkTextBytes(expectedAnswerRule, typed)
}

// checkTextBytes is the one-line rule, whose MaxLength counts characters, with that length in
// bytes as well.
func checkTextBytes(rule plaintext.Rule, typed string) (string, error) {
	stored, err := rule.Check(typed)
	if err != nil {
		return "", err
	}
	if len(stored) > rule.MaxLength {
		return "", fmt.Errorf("Use at most %d bytes; a character outside ASCII takes more than one.", rule.MaxLength)
	}
	return stored, nil
}
