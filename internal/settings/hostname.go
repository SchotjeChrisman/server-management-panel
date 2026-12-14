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
