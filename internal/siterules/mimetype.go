package siterules

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	maxMimeNameBytes  = 64
	maxExtensionBytes = 16

	mimeNameCharacters = lowerCaseLetters + digits + ".+-"
)

var (
	mimeKinds = []string{"application", "audio", "font", "image", "message", "model", "multipart", "text", "video"}
	// Apache has internal types that do something instead of naming a kind of file, such as
	// application/x-httpd-cgi, which runs the file. All of them begin with one of these.
	internalMimeNamePrefixes = []string{"x-httpd", "x-server-parsed", "x-type-map"}

	errNoMimeType       = errors.New("Give a type such as application/pdf: one of " + strings.Join(mimeKinds, ", ") + ", a slash, and a name of lower-case letters, digits, . + and - that begins with a letter or digit.")
	errInternalMimeType = errors.New("The web server keeps the types whose name begins with " + strings.Join(internalMimeNamePrefixes, ", ") + " for itself.")
	errNoExtension      = fmt.Errorf("An extension is 1 to %d lower-case letters and digits, typed without the period.", maxExtensionBytes)
	errExtensionCount   = fmt.Errorf("Give 1 to %d extensions, separated by single spaces.", MaxExtensions)
	errExtensionTwice   = errors.New("Give each extension once.")
)

// CheckMimeType is the rule of a mime type: "<kind>/<name>" with a kind from the fixed list and a
// name of 1 to 64 of a-z, 0-9, ".", "+" and "-" that begins with a letter or digit and with none
// of Apache's internal prefixes.
func CheckMimeType(mimeType string) error {
	kind, name, hasSlash := strings.Cut(mimeType, "/")
	if !hasSlash || !slices.Contains(mimeKinds, kind) || !isMimeName(name) {
		return errNoMimeType
	}
	isInternal := slices.ContainsFunc(internalMimeNamePrefixes, func(prefix string) bool {
		return strings.HasPrefix(name, prefix)
	})
	if isInternal {
		return errInternalMimeType
	}
	return nil
}

func isMimeName(name string) bool {
	if name == "" || len(name) > maxMimeNameBytes || !hasOnly(name, mimeNameCharacters) {
		return false
	}
	return strings.ContainsRune(lowerCaseLetters+digits, rune(name[0]))
}

// ParseExtensions reads the extensions of one mime type or handler as typed into the form:
// separated by single spaces, each without its period.
func ParseExtensions(typed string) ([]string, error) {
	if typed == "" {
		return nil, errExtensionCount
	}
	extensions := strings.Split(typed, " ")
	if err := CheckExtensions(extensions); err != nil {
		return nil, err
	}
	return extensions, nil
}

// CheckExtensions is the rule of the extensions of one mime type or handler: 1 to 10 of them,
// each 1 to 16 of a-z and 0-9, none twice. That an extension occurs once in the whole domain is
// for the caller, which has the other rows.
func CheckExtensions(extensions []string) error {
	if len(extensions) == 0 || len(extensions) > MaxExtensions {
		return errExtensionCount
	}
	if slices.ContainsFunc(extensions, isNoExtension) {
		return errNoExtension
	}
	if _, isRepeated := Repeated(extensions); isRepeated {
		return errExtensionTwice
	}
	return nil
}

func isNoExtension(extension string) bool {
	return extension == "" || len(extension) > maxExtensionBytes || !hasOnly(extension, lowerCaseLetters+digits)
}
