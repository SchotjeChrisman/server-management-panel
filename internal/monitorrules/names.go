package monitorrules

import (
	"strings"

	"serverpanel/internal/plaintext"
)

// nameRule is milestone 2's rule for a one-line text, for a check's name and a rule's name.
var nameRule = plaintext.Rule{MinLength: 1, MaxLength: 64}

// CheckName returns a check's name or an alert rule's name as it is to be stored.
func CheckName(typed string) (string, error) {
	return nameRule.Check(typed)
}

// messageIDParts are the lengths of the three parts of a message's number as Exim 4.99 writes
// it: 1xbrX5-0000000010w-0Xh5.
var messageIDParts = []int{6, 11, 4}

const (
	messageIDCharacters = digits + upperCaseLetters + lowerCaseLetters
	messageIDSeparator  = "-"
)

// IsMessageID says whether a text is the number of a message in Exim's queue: 6, 11 and 4
// characters of 0-9, A-Z and a-z joined by "-". It is used as a file name and a unit's instance,
// so nothing else passes.
func IsMessageID(text string) bool {
	parts := strings.Split(text, messageIDSeparator)
	if len(parts) != len(messageIDParts) {
		return false
	}
	for index, part := range parts {
		if len(part) != messageIDParts[index] || !hasOnly(part, messageIDCharacters) {
			return false
		}
	}
	return true
}

const (
	maxSignInNameBytes   = 64
	signInNameCharacters = lowerCaseLetters + digits + "._-@"
)

// IsKeptSignInName says whether a name typed at a failed sign-in may be kept ("Tried as"): 1 to
// 64 bytes of a-z, 0-9, ".", "_", "-" and "@". Whether it is a name of this server is asked
// besides.
func IsKeptSignInName(name string) bool {
	return name != "" && len(name) <= maxSignInNameBytes && hasOnly(name, signInNameCharacters)
}
