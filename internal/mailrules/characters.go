package mailrules

import (
	"strconv"
	"strings"
)

// hasOnly says whether every character of the text is one of the allowed ones. A byte that is no
// UTF-8 is none of them.
func hasOnly(text, allowed string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool {
		return !strings.ContainsRune(allowed, character)
	})
}

// lowerASCII makes A to Z small and leaves every other byte as it is. strings.ToLower would also
// turn signs such as the Kelvin sign U+212A into a rule's letters, so a typed value outside the
// rule could pass it.
func lowerASCII(text string) string {
	lowered := []byte(text)
	for index, character := range lowered {
		if character >= 'A' && character <= 'Z' {
			lowered[index] = character + ('a' - 'A')
		}
	}
	return string(lowered)
}

// wholeNumber reads a number the way the panel's number fields do: ASCII digits only, without
// sign, space or leading zero, and at most 2147483647.
func wholeNumber(text string) (number int, isNumber bool) {
	hasLeadingZero := len(text) > 1 && text[0] == '0'
	// ParseUint takes no sign, no space and no digits but 0 to 9.
	parsed, err := strconv.ParseUint(text, 10, 31)
	return int(parsed), err == nil && !hasLeadingZero
}
