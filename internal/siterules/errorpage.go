package siterules

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxErrorPageBytes is the most an error page's text can have; the root service reads no more of a file.
const MaxErrorPageBytes = 16384

var (
	errNoErrorPageCode   = errors.New("An error page is for 401, 403, 404 or 500.")
	errErrorPageEmpty    = errors.New("Fill this in.")
	errErrorPageLong     = fmt.Errorf("Use at most %d bytes.", MaxErrorPageBytes)
	errErrorPageNotText  = errors.New("This is not text the panel can store.")
	errErrorPageControls = errors.New("Leave out control characters other than line breaks and tabs.")
)

// ErrorPageCodes returns the codes an account can make a page of its own for, in the order the
// page lists them.
func ErrorPageCodes() []int {
	return []int{401, 403, 404, 500}
}

// CheckErrorPageCode is the rule of the code an error page is for.
func CheckErrorPageCode(code int) error {
	if !slices.Contains(ErrorPageCodes(), code) {
		return errNoErrorPageCode
	}
	return nil
}

// ErrorPageTextFromForm returns an error page's text as it is stored: a browser sends CR LF for
// a line end, and a line feed is kept. The stored text passes CheckErrorPageText.
func ErrorPageTextFromForm(typed string) (text string, err error) {
	text = strings.ReplaceAll(typed, "\r\n", "\n")
	if err := CheckErrorPageText(text); err != nil {
		return "", err
	}
	return text, nil
}

// CheckErrorPageText is the rule of an error page's text: 1 to 16384 bytes of valid UTF-8
// without control characters other than line feed and tab. The text becomes a file of the
// account's own and reaches no configuration file, so quotes and markup are let in. A carriage
// return is refused like any control character: one that is left stood alone.
func CheckErrorPageText(text string) error {
	if text == "" {
		return errErrorPageEmpty
	}
	if len(text) > MaxErrorPageBytes {
		return errErrorPageLong
	}
	if !utf8.ValidString(text) {
		return errErrorPageNotText
	}
	isRefused := func(character rune) bool {
		return isControlCharacter(character) && character != '\n' && character != '\t'
	}
	if strings.ContainsFunc(text, isRefused) {
		return errErrorPageControls
	}
	return nil
}
