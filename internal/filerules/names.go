package filerules

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// maxFileNameBytes is what ext4, XFS and Btrfs take for one name.
	maxFileNameBytes = 255
	maxPathNames     = 32
	maxPathBytes     = 2048
	pathSeparator    = "/"
)

var (
	errNoFileName    = fmt.Errorf("A name has 1 to %d bytes, a letter with an accent counting for two, and holds no / and no tabs or other control characters. A dot alone or two dots are no name.", maxFileNameBytes)
	errNoPath        = errors.New("This is no folder or file the file manager can open.")
	errNoTicked      = errors.New("Tick at least one row.")
	errTooManyTicked = fmt.Errorf("Tick at most %d rows at a time.", MaxTickedNames)
	errTickedTwice   = errors.New("A row is named twice.")
)

// CheckFileName is the rule of one name in a folder, one that exists and one that is typed alike.
func CheckFileName(name string) error {
	if !IsFileName(name) {
		return errNoFileName
	}
	return nil
}

// IsFileName says whether a name is 1 to 255 bytes of valid UTF-8 without "/" and without
// control characters, and is neither "." nor "..". Spaces, quotes and a leading "-" are let in.
func IsFileName(name string) bool {
	if name == "" || len(name) > maxFileNameBytes || name == "." || name == ".." {
		return false
	}
	if !utf8.ValidString(name) || strings.Contains(name, pathSeparator) {
		return false
	}
	return !strings.ContainsFunc(name, isControlCharacter)
}

// CheckPath is the rule of a path counted from the home folder: 0 to 32 file names joined by
// single "/", at most 2048 bytes. No names, the empty path, is the home folder itself.
func CheckPath(path string) error {
	if path == "" {
		return nil
	}
	if len(path) > maxPathBytes {
		return errNoPath
	}
	names := strings.Split(path, pathSeparator)
	if len(names) > maxPathNames {
		return errNoPath
	}
	for _, name := range names {
		if !IsFileName(name) {
			return errNoPath
		}
	}
	return nil
}

// CheckTickedNames is the rule of the rows one request works on: 1 to 100 file names, none of
// them twice.
func CheckTickedNames(names []string) error {
	if len(names) == 0 {
		return errNoTicked
	}
	if len(names) > MaxTickedNames {
		return errTooManyTicked
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if err := CheckFileName(name); err != nil {
			return err
		}
		if seen[name] {
			return errTickedTwice
		}
		seen[name] = true
	}
	return nil
}

// isControlCharacter follows the panel's text rule: U+0000 to U+001F and U+007F to U+009F.
func isControlCharacter(character rune) bool {
	return character <= 0x1F || (character >= 0x7F && character <= 0x9F)
}
