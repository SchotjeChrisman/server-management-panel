package settings

import (
	"errors"
	"strings"
)

const (
	maxHostnameBytes = 253
	maxLabelBytes    = 63
	minLabels        = 2
)

var errNoHostname = errors.New("Give a full name such as panel.example.com: two or more parts joined by dots, each of lower-case letters, digits and hyphens.")

// CheckHostname says whether a name is a hostname by the panel's rule: 1 to 253 bytes in two or
// more labels joined by dots, each label 1 to 63 of a-z, 0-9 and "-" without a "-" at either end,
// a letter in the last label (so it is no IP address), and no dot at the end.
// Upper case is refused, not lower-cased for the person. The error is a sentence to show.
func CheckHostname(name string) error {
	if name == "" || len(name) > maxHostnameBytes {
		return errNoHostname
	}
	labels := strings.Split(name, ".")
	if len(labels) < minLabels {
		return errNoHostname
	}
	for _, label := range labels {
		if !isLabel(label) {
			return errNoHostname
		}
	}
	lastLabel := labels[len(labels)-1]
	if !strings.ContainsFunc(lastLabel, isLowerCaseLetter) {
		return errNoHostname
	}
	return nil
}

func isLabel(label string) bool {
	if label == "" || len(label) > maxLabelBytes {
		return false
	}
	if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
		return false
	}
	return !strings.ContainsFunc(label, func(character rune) bool {
		return !isLowerCaseLetter(character) && !isDigit(character) && character != '-'
	})
}

func isLowerCaseLetter(character rune) bool {
	return character >= 'a' && character <= 'z'
}

func isDigit(character rune) bool {
	return character >= '0' && character <= '9'
}

// NameAsked returns the name a Host header asks for: without its port, its ASCII letters in lower
// case. Other letters stay as they are: no hostname holds one, so such a name is nobody's.
func NameAsked(host string) string {
	name := host
	// An IPv6 address in brackets holds colons of its own; a port follows the bracket.
	if colon := strings.LastIndexByte(host, ':'); colon >= 0 && !strings.HasSuffix(host, "]") {
		name = host[:colon]
	}
	return strings.Map(func(character rune) rune {
		if character >= 'A' && character <= 'Z' {
			return character + ('a' - 'A')
		}
		return character
	}, name)
}
