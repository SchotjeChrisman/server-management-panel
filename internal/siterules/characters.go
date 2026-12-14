package siterules

import (
	"strconv"
	"strings"
)

const (
	lowerCaseLetters = "abcdefghijklmnopqrstuvwxyz"
	upperCaseLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	letters          = lowerCaseLetters + upperCaseLetters
	digits           = "0123456789"
)

// hasOnly says whether every character of the text is one of the allowed ones. A byte that is no
// UTF-8 is none of them.
func hasOnly(text, allowed string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool {
		return !strings.ContainsRune(allowed, character)
	})
}

// isControlCharacter follows the panel's text rule: U+0000 to U+001F and U+007F to U+009F.
func isControlCharacter(character rune) bool {
	return character <= 0x1F || (character >= 0x7F && character <= 0x9F)
}

// wholeNumber reads a number the way the panel's number fields do: ASCII digits only, without
// sign, space or leading zero, and at most 2147483647.
func wholeNumber(text string) (number int, isNumber bool) {
	hasLeadingZero := len(text) > 1 && text[0] == '0'
	// ParseUint takes no sign, no space and no digits but 0 to 9.
	parsed, err := strconv.ParseUint(text, 10, 31)
	return int(parsed), err == nil && !hasLeadingZero
}
