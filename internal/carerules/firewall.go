package carerules

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/plaintext"
)

const (
	MaxPort = 65535
	// MaxPortItems is how many ports or ranges one rule holds at most.
	MaxPortItems = 15
	// MaxFirewallRules is how many rules the firewall holds at most, the panel's own port and the
	// default rule not counted.
	MaxFirewallRules  = 100
	MaxNoteCharacters = 100

	maxPortDigits = 5
	// portsJoiner is how the ports of a rule are stored and shown; "," alone is taken as typed.
	portsJoiner      = ", "
	rangeSeparator   = "-"
	minSourceBits    = 8
	maxSourceBits    = 32
	singleHostSuffix = "/32"
)

// The protocols a rule allows: "both" is TCP and UDP.
const (
	ProtocolTCP  = "tcp"
	ProtocolUDP  = "udp"
	ProtocolBoth = "both"
)

var (
	ErrRuleTwice    = errors.New("A rule with these ports, protocol and source is there already.")
	ErrTooManyRules = fmt.Errorf("The firewall holds at most %d rules.", MaxFirewallRules)
	errNoPorts      = fmt.Errorf("Give 1 to %d ports or ranges separated by commas, such as 80, 443 or 49152-65534. A port is 1 to %d.", MaxPortItems, MaxPort)
	errNoSource     = errors.New("Give one IPv4 address, or a range such as 10.0.0.0/24 with 8 to 32 bits and the bits behind them zero. Leave it empty for anywhere.")
	ErrNoProtocol   = errors.New("Choose TCP, UDP or both.")
	noteRule        = plaintext.Rule{MaxLength: MaxNoteCharacters}
)

// PortItem is one port (First and Last the same) or a range of ports, First below Last.
type PortItem struct {
	First, Last int
}

func (item PortItem) String() string {
	if item.First == item.Last {
		return strconv.Itoa(item.First)
	}
	return strconv.Itoa(item.First) + rangeSeparator + strconv.Itoa(item.Last)
}

// ParsePort reads a port: a whole number from 1 to 65535 without sign, space or leading zero.
func ParsePort(text string) (int, bool) {
	if text == "" || len(text) > maxPortDigits || !hasOnly(text, digits) || text[0] == '0' {
		return 0, false
	}
	port, _ := strconv.Atoi(text)
	return port, port <= MaxPort
}

// ParsePorts reads a rule's ports: 1 to 15 items joined by "," or by ", ", each a port or two
// ports "a-b" with a below b.
func ParsePorts(text string) ([]PortItem, error) {
	parts := strings.Split(text, ",")
	if len(parts) > MaxPortItems {
		return nil, errNoPorts
	}
	items := make([]PortItem, 0, len(parts))
	for index, part := range parts {
		if index > 0 {
			part = strings.TrimPrefix(part, " ")
		}
		item, isItem := parsePortItem(part)
		if !isItem {
			return nil, errNoPorts
		}
		items = append(items, item)
	}
	return items, nil
}

func parsePortItem(text string) (PortItem, bool) {
	firstText, lastText, isRange := strings.Cut(text, rangeSeparator)
	first, isPort := ParsePort(firstText)
	if !isPort {
		return PortItem{}, false
	}
	if !isRange {
		return PortItem{First: first, Last: first}, true
	}
	last, isPort := ParsePort(lastText)
	return PortItem{First: first, Last: last}, isPort && first < last
}

// PortsText writes a rule's ports as they are stored, sent and shown: the items joined by ", ".
func PortsText(items []PortItem) string {
	texts := make([]string, len(items))
	for index, item := range items {
		texts[index] = item.String()
	}
	return strings.Join(texts, portsJoiner)
}

// IsProtocol says whether a text is one of the three protocols.
func IsProtocol(text string) bool {
	return text == ProtocolTCP || text == ProtocolUDP || text == ProtocolBoth
}

// ParseSource reads a rule's source as an admin typed it and returns it as it is stored and sent:
// empty for anywhere, otherwise an IPv4 prefix of 8 to 32 bits with its host bits zero, exactly as
// netip.Prefix.String writes it. An address typed without a slash is its /32.
func ParseSource(typed string) (string, error) {
	if typed == "" {
		return "", nil
	}
	text := typed
	if !strings.Contains(text, "/") {
		text += singleHostSuffix
	}
	prefix, err := netip.ParsePrefix(text)
	if err != nil || !prefix.Addr().Is4() || prefix.Bits() < minSourceBits || prefix.Bits() > maxSourceBits {
		return "", errNoSource
	}
	if prefix.Masked() != prefix || prefix.String() != text {
		return "", errNoSource
	}
	return text, nil
}

// IsSource says whether a text is a source in the form ParseSource returns.
func IsSource(text string) bool {
	stored, err := ParseSource(text)
	return err == nil && stored == text
}

// ShownSource is a stored source as the pages show it: a /32 without its suffix.
func ShownSource(source string) string {
	return strings.TrimSuffix(source, singleHostSuffix)
}

// CheckNote is the rule of a rule's note: 0 to 100 characters on one line. The note stays in the
// panel's database and is never written into the firewall file.
func CheckNote(note string) error {
	_, err := noteRule.Check(note)
	return err
}

// FirewallRule is a stored rule as the firewall file is written from it. Each field is in the
// form its parser returns.
type FirewallRule struct {
	Ports    string
	Protocol string
	Source   string
}

// CheckFirewallRules checks a whole set of rules: each field in its stored form, at most 100
// rules, and no two with the same ports, protocol and source.
func CheckFirewallRules(rules []FirewallRule) error {
	if len(rules) > MaxFirewallRules {
		return ErrTooManyRules
	}
	for index, rule := range rules {
		if err := checkStoredRule(rule); err != nil {
			return err
		}
		if slices.Contains(rules[:index], rule) {
			return ErrRuleTwice
		}
	}
	return nil
}

func checkStoredRule(rule FirewallRule) error {
	items, err := ParsePorts(rule.Ports)
	if err != nil || PortsText(items) != rule.Ports {
		return errNoPorts
	}
	if !IsProtocol(rule.Protocol) {
		return ErrNoProtocol
	}
	if !IsSource(rule.Source) {
		return errNoSource
	}
	return nil
}
