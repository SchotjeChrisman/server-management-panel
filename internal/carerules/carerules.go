// Package carerules holds the rules of server care and usage that both programs use: how a size
// and a length of time are written, a firewall rule's ports, protocol, source and note, a blocked
// address and how long a block lasts, an SSH public key and its name, and the fixed lists of the
// services and logs the panel shows. The web part checks what a person typed with these
// functions, and the root service checks every field of a request with the same ones again before
// it writes a firewall file or a key file. All of them are pure, and the package uses nothing of
// the panel but the text rule of plaintext. An error is a sentence to show at the field.
//
// A value that passes its rule is written into a file by the root service only as the number, the
// address or the bytes it was parsed into, never as the typed text.
package carerules

import "strings"

const (
	// FailureWindowSeconds is the time within which Administrator settings' number of failed
	// sign-ins from one address on one service blocks the address.
	FailureWindowSeconds = 600
	// MaxSignInFailures is the most rows of failed sign-ins kept; one more makes the oldest go.
	MaxSignInFailures = 100000
	// SignInFailuresKeptDays and BandwidthDaysKeptDays are how long those rows are kept.
	SignInFailuresKeptDays = 30
	BandwidthDaysKeptDays  = 400
)

// WarningMarks are the per cents of an account's bandwidth limit and of its disk space limit at
// which the account is warned.
var WarningMarks = []int{75, 100}

const (
	digits           = "0123456789"
	lowerCaseLetters = "abcdefghijklmnopqrstuvwxyz"
	upperCaseLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	base64Characters = lowerCaseLetters + upperCaseLetters + digits + "+/="
)

func hasOnly(text, allowed string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool { return !strings.ContainsRune(allowed, character) })
}
