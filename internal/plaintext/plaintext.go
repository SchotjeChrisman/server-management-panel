// Package plaintext holds the one rule for every free text a person types into the panel:
// a subject, a message, a comment, a name. A text that passes is stored as it is and shown
// through html/template's escaping; it is never written out as HTML.
package plaintext

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Rule says what a text may be. Its lengths are counted in Unicode characters, after the line
// ends of a text of several lines were made line feeds.
type Rule struct {
	MinLength int
	MaxLength int
	// SeveralLines lets line feeds in. Without it the text is one line.
	SeveralLines bool
}

const (
	lineFeed       = "\n"
	browserLineEnd = "\r\n"
)

// MessageNotText is the refusal of bytes that are no UTF-8.
const MessageNotText = "This is not text the panel can store."

// Check returns the text as it is to be stored, or an error that is a sentence to show under the
// field. Nothing is trimmed. Browsers send CR LF for a line end; it is stored as a line feed.
func (rule Rule) Check(typed string) (stored string, err error) {
	if !utf8.ValidString(typed) {
		return "", errors.New(MessageNotText)
	}
	stored = typed
	if rule.SeveralLines {
		stored = strings.ReplaceAll(typed, browserLineEnd, lineFeed)
	}
	if strings.ContainsFunc(stored, rule.isRefusedCharacter) {
		return "", errors.New(rule.refusedCharacterMessage())
	}
	length := utf8.RuneCountInString(stored)
	if length > rule.MaxLength {
		return "", fmt.Errorf("Use at most %d characters.", rule.MaxLength)
	}
	if length < rule.MinLength {
		return "", errors.New("Fill this in.")
	}
	if length > 0 && isBlank(stored) {
		return "", errors.New("Type something other than spaces.")
	}
	return stored, nil
}

// isRefusedCharacter says whether a character is a control character the rule does not let in:
// U+0000 to U+001F and U+007F to U+009F, but for the line feed in a text of several lines.
// A carriage return that is left here stood alone, so it is refused like the others.
func (rule Rule) isRefusedCharacter(character rune) bool {
	if character == '\n' {
		return !rule.SeveralLines
	}
	return character <= 0x1F || (character >= 0x7F && character <= 0x9F)
}

func (rule Rule) refusedCharacterMessage() string {
	if rule.SeveralLines {
		return "Leave out tabs and other control characters."
	}
	return "Keep this on one line, without tabs or other control characters."
}

// isBlank says whether a text holds nothing to read: spaces only, or in a text of several lines
// spaces and line feeds only.
func isBlank(text string) bool {
	return strings.Trim(text, " "+lineFeed) == ""
}
