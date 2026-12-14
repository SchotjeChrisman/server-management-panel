package siterules

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxFolderPathSegments = 8
	maxFolderPathBytes    = 255
	maxFolderNameBytes    = 64
	maxPromptBytes        = 64
	maxDirectoryUserBytes = 32
	minPasswordBytes      = 8
	// htpasswd's bcrypt hashes 72 bytes of a password and no more, so a longer one is not taken:
	// none is cut short unnoticed.
	maxPasswordBytes = 72

	folderNameCharacters    = letters + digits + "._-"
	promptCharacters        = letters + digits + " .,'-_!?()"
	directoryUserCharacters = letters + digits + "._-"
)

var (
	errNoFolderPath    = fmt.Errorf("Give a folder inside public_html such as members/area: at most %d names joined by single slashes, each of 1 to %d letters, digits, . _ and -.", maxFolderPathSegments, maxFolderNameBytes)
	errFolderPathLong  = fmt.Errorf("Use at most %d characters.", maxFolderPathBytes)
	errNoPrompt        = fmt.Errorf("Use 1 to %d letters, digits, spaces and . , ' - _ ! ? ( ).", maxPromptBytes)
	errBlankPrompt     = errors.New("Type something other than spaces.")
	errNoDirectoryUser = fmt.Errorf("Give 1 to %d letters, digits, . _ and -, beginning with a letter or digit.", maxDirectoryUserBytes)
	errPasswordLength  = fmt.Errorf("A password has %d to %d bytes; a letter with an accent counts for two.", minPasswordBytes, maxPasswordBytes)
	errPasswordNotText = errors.New("A password is text on one line, without tabs or other control characters.")
)

// CheckFolderPath is the rule of a protected folder's path under its domain's public_html: 0 to 8
// segments joined by "/", at most 255 bytes. No segments, the empty path, is public_html itself.
func CheckFolderPath(path string) error {
	if path == "" {
		return nil
	}
	if len(path) > maxFolderPathBytes {
		return errFolderPathLong
	}
	segments := strings.Split(path, "/")
	if len(segments) > maxFolderPathSegments {
		return errNoFolderPath
	}
	for _, segment := range segments {
		if !IsFolderName(segment) {
			return errNoFolderPath
		}
	}
	return nil
}

// IsFolderName says whether a name can be one segment of a protected folder's path: 1 to 64 of
// A-Z, a-z, 0-9, ".", "_" and "-", not "." and not "..".
func IsFolderName(name string) bool {
	if name == "" || len(name) > maxFolderNameBytes || name == "." || name == ".." {
		return false
	}
	return hasOnly(name, folderNameCharacters)
}

// CheckPrompt is the rule of what the browser shows above the password box: 1 to 64 characters
// from A-Z, a-z, 0-9, space and ".,'-_!?()", not spaces only.
func CheckPrompt(prompt string) error {
	if prompt == "" || len(prompt) > maxPromptBytes || !hasOnly(prompt, promptCharacters) {
		return errNoPrompt
	}
	if strings.Trim(prompt, " ") == "" {
		return errBlankPrompt
	}
	return nil
}

// CheckDirectoryUser is the rule of a user name of a protected folder: 1 to 32 of A-Z, a-z, 0-9,
// ".", "_" and "-", beginning with a letter or digit. So it holds no ":", which parts name and
// hash in the password file, and cannot be read as an option of htpasswd.
func CheckDirectoryUser(name string) error {
	if name == "" || len(name) > maxDirectoryUserBytes || !hasOnly(name, directoryUserCharacters) {
		return errNoDirectoryUser
	}
	if !strings.ContainsRune(letters+digits, rune(name[0])) {
		return errNoDirectoryUser
	}
	return nil
}

// CheckDirectoryPassword is the rule of a protected folder's password: 8 to 72 bytes of valid
// UTF-8 without control characters. It reaches htpasswd on one line of its standard input and no
// file, so quotes and backslashes are let in; a line break would end it early.
func CheckDirectoryPassword(password string) error {
	if len(password) < minPasswordBytes || len(password) > maxPasswordBytes {
		return errPasswordLength
	}
	if !utf8.ValidString(password) || strings.ContainsFunc(password, isControlCharacter) {
		return errPasswordNotText
	}
	return nil
}
