package filerules

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// MaxEditorBytes is the largest file the editor opens and saves.
const MaxEditorBytes = 1048576

var (
	errEditorTextTooLarge = errors.New("The text is larger than 1 MB. Nothing was saved.")
	errNotEditorText      = errors.New("This is not text the editor can save.")
)

// CheckEditorText is the rule of what the editor takes, a file read and a text to be saved alike:
// at most 1048576 bytes of valid UTF-8 without a zero byte. A text to be saved is checked after
// its line ends were made line feeds.
func CheckEditorText(text string) error {
	if len(text) > MaxEditorBytes {
		return errEditorTextTooLarge
	}
	if !utf8.ValidString(text) || strings.Contains(text, "\x00") {
		return errNotEditorText
	}
	return nil
}
