package dnsrules

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"serverpanel/internal/siterules"
)

const (
	maxPriority = 65535
	// The one character between an MX record's priority and its target.
	prioritySeparator = " "
	// The printable bytes of ASCII, the space included.
	firstTextByte = 0x20
	lastTextByte  = 0x7E
)

var (
	errNoIPv4        = errors.New("Give an IPv4 address such as 203.0.113.10, without leading zeros.")
	errNoIPv6        = errors.New("Give an IPv6 address in its short lower-case form, such as 2001:db8::1.")
	errNoTarget      = errors.New("Give the part before the domain, such as mail, or a full name with a period at the end, such as mail.example.net.")
	errNoMailServer  = fmt.Errorf("Give a priority from 0 to %d, one space and a mail server, such as 10 mail.example.com.", maxPriority)
	errNoText        = fmt.Errorf("Give 1 to %d characters of letters, digits, spaces and punctuation, without \" or \\.", MaxTextBytes)
	errPriorityNotMX = errors.New("Only an MX record has a priority.")
)

// ParseValue reads a typed value into what is kept and checks it by the rule of the type. A
// target (of CNAME and NS, and MX after its priority) is typed like a name: the part before the
// domain, or any full name with a period at the end. An MX value is a priority, one space and a
// target. Nothing is trimmed or lower-cased.
func ParseValue(recordType Type, typed, domain string) (value string, priority int, err error) {
	record := Record{Type: recordType, Value: typed}
	switch recordType {
	case CNAME, NS:
		record.Value = fullTarget(typed, domain)
	case MX:
		priorityText, typedTarget, hasSeparator := strings.Cut(typed, prioritySeparator)
		parsedPriority, isPriority := parsePriority(priorityText)
		if !hasSeparator || !isPriority {
			return "", 0, errNoMailServer
		}
		record.Priority = parsedPriority
		record.Value = fullTarget(typedTarget, domain)
	}
	if err := checkValue(record); err != nil {
		return "", 0, err
	}
	return record.Value, record.Priority, nil
}

// ShownValue returns a kept value as it is shown: a target with its period, an MX record with its
// priority in front.
func ShownValue(record Record) string {
	switch record.Type {
	case CNAME, NS:
		return ShownTarget(record.Value)
	case MX:
		return strconv.Itoa(record.Priority) + prioritySeparator + ShownTarget(record.Value)
	default:
		return record.Value
	}
}

// ShownTarget returns a kept target, such as the mail server of an MX record, as it is shown:
// with its period.
func ShownTarget(target string) string {
	return target + fullNameEnd
}

// checkValue is the rule of a kept value and priority for a record of the type.
func checkValue(record Record) error {
	if record.Type != MX && record.Priority != 0 {
		return errPriorityNotMX
	}
	switch record.Type {
	case A:
		if !isExactIPv4(record.Value) {
			return errNoIPv4
		}
	case AAAA:
		if !isExactIPv6(record.Value) {
			return errNoIPv6
		}
	case CNAME, NS:
		if !isTarget(record.Type, record.Value) {
			return errNoTarget
		}
	case MX:
		if record.Priority < 0 || record.Priority > maxPriority || !isTarget(MX, record.Value) {
			return errNoMailServer
		}
	case TXT:
		if !isText(record.Value) {
			return errNoText
		}
	default:
		return errNoType
	}
	return nil
}

// fullTarget turns a typed target into the full name without its period.
func fullTarget(typed, domain string) string {
	if fullName, isFullName := strings.CutSuffix(typed, fullNameEnd); isFullName {
		return fullName
	}
	return typed + "." + domain
}

// parsePriority reads ASCII digits without a leading zero, 0 to 65535.
func parsePriority(text string) (priority int, isPriority bool) {
	hasLeadingZero := len(text) > 1 && text[0] == '0'
	// ParseUint takes no sign, no space and no digits but 0 to 9.
	parsed, err := strconv.ParseUint(text, 10, 16)
	return int(parsed), err == nil && !hasLeadingZero
}

// isTarget is the panel's hostname rule, with one exception for a CNAME's target: every label but
// the last may be a service label (a CNAME may point at _dmarc.example.net). Each service label is
// stood in for by a plain label of its length, so the hostname rule judges the rest.
func isTarget(recordType Type, target string) bool {
	if recordType != CNAME {
		return siterules.IsHostname(target)
	}
	labels := strings.Split(target, ".")
	for position, label := range labels[:len(labels)-1] {
		if isServiceLabel(label) {
			labels[position] = strings.Repeat("a", len(label))
		}
	}
	return siterules.IsHostname(strings.Join(labels, "."))
}

// The one spelling netip.Addr.String writes is the only one taken, so an address has one form in
// the database, in a request and in a zone file.
func isExactIPv4(address string) bool {
	parsed, err := netip.ParseAddr(address)
	return err == nil && parsed.Is4() && parsed.String() == address
}

func isExactIPv6(address string) bool {
	parsed, err := netip.ParseAddr(address)
	return err == nil && parsed.Is6() && !parsed.Is4In6() && parsed.Zone() == "" && parsed.String() == address
}

// isText says whether a TXT value is 1 to 1000 printable ASCII bytes without `"` and `\`, so
// nothing in it ends the quotes it is written in or is read as zone-file syntax.
func isText(text string) bool {
	if text == "" || len(text) > MaxTextBytes {
		return false
	}
	for position := range len(text) {
		character := text[position]
		if character < firstTextByte || character > lastTextByte || character == '"' || character == '\\' {
			return false
		}
	}
	return true
}
