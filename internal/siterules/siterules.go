// Package siterules holds every rule on the names, paths and values of a site: what a domain, an
// address, a redirect, a mime type, a protected folder, a PHP setting and an error page may be.
// The web part checks what a person typed with these functions, and the root service checks every
// field of a request with the same ones again before it touches the system. All of them are pure,
// and the package uses nothing else of the panel.
//
// A value that passes its rule is written into a configuration file as it is, so none of these
// rules lets in a double quote, a backslash, a line break or "${". The two values that reach no
// configuration file, a directory password and an error page's text, are the only ones with a
// wider rule. An error is a sentence to show at the field.
package siterules

// The most a domain can have of each, beside the limits of its account's package.
const (
	MaxSubdomains       = 100
	MaxPointers         = 50
	MaxRedirects        = 50
	MaxMimeTypes        = 30
	MaxProtectedFolders = 30
	// MaxDirectoryUsers is the most users one protected folder can have.
	MaxDirectoryUsers = 50
	// MaxExtensions is the most extensions one mime type or one handler can have.
	MaxExtensions    = 10
	MaxExtraSettings = 20
)

// Repeated returns the first value that stands in the list a second time. A list of names that
// must each occur once (the names a site answers on, the extensions of a domain, the paths of
// its redirects) breaks that rule when isRepeated is true.
func Repeated(values []string) (value string, isRepeated bool) {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if seen[value] {
			return value, true
		}
		seen[value] = true
	}
	return "", false
}
