package siterules

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	maxRedirectPathBytes        = 200
	minRedirectDestinationBytes = 12
	maxRedirectDestinationBytes = 500
	maxPort                     = 65535

	wholeSitePath = "/"
	// A path that ends in starSuffix takes everything under it.
	starSuffix = "/*"
	// starCapture in a destination is what stood in place of the star.
	starCapture = "$1"

	redirectSegmentCharacters = letters + digits + "-._~"
	// What may follow the hostname and port of a destination. "$" is not among them: Apache puts
	// a variable of its own in place of "${...}" even inside quotes, so starCapture is the one
	// place a "$" may stand, and it is looked at by itself.
	destinationTailCharacters = letters + digits + "-._~/?&=+:@,;%#"
	hexDigits                 = digits + "abcdefABCDEF"
)

var (
	redirectCodes       = []int{301, 302}
	destinationSchemes  = []string{"http://", "https://"}
	errNoRedirectPath   = errors.New("Give a path such as /shop or /blog/*: it begins with /, has letters, digits, - . _ and ~ between single slashes, and does not end in a slash.")
	errRedirectPathLong = fmt.Errorf("Use at most %d characters.", maxRedirectPathBytes)
	errNoDestination    = fmt.Errorf("Give an address such as https://example.com/page, of %d to %d characters: http:// or https://, a hostname in lower case, and after it nothing but letters, digits and - . _ ~ / ? & = + : @ , ; %% #.", minRedirectDestinationBytes, maxRedirectDestinationBytes)
	errPercent          = errors.New("A % in the destination is followed by two of 0-9 and A-F, as in %20.")
	errDollar           = errors.New("$1 may stand in the destination once, and only when the path ends in /*. Leave out any other $.")
	errNoRedirectCode   = errors.New("Choose 301 or 302.")
)

// CheckRedirectPath is the rule of the path a redirect answers for: 1 to 200 bytes, "/" alone, or
// "/" and segments of A-Z, a-z, 0-9, "-", ".", "_" and "~" joined by single "/", no segment "."
// or "..", no "/" at the end; and it may end in "/*".
func CheckRedirectPath(path string) error {
	if len(path) > maxRedirectPathBytes {
		return errRedirectPathLong
	}
	if takesWholeSite(path) {
		return nil
	}
	plainPath, _ := SplitRedirectPath(path)
	segments, beginsWithSlash := strings.CutPrefix(plainPath, "/")
	if !beginsWithSlash || slices.ContainsFunc(strings.Split(segments, "/"), isNoRedirectSegment) {
		return errNoRedirectPath
	}
	return nil
}

// SplitRedirectPath takes the "/*" off the end of a redirect's path and says whether it was
// there. Of "/*" itself nothing is left.
func SplitRedirectPath(path string) (plainPath string, hasStar bool) {
	return strings.CutSuffix(path, starSuffix)
}

// takesWholeSite says whether a redirect's path takes every address of its domain.
func takesWholeSite(path string) bool {
	return path == wholeSitePath || path == starSuffix
}

func isNoRedirectSegment(segment string) bool {
	return segment == "" || segment == "." || segment == ".." || !hasOnly(segment, redirectSegmentCharacters)
}

// CheckRedirectDestination is the rule of where a redirect sends its visitors: 12 to 500 bytes,
// "http://" or "https://", a hostname, optionally ":" and a port from 1 to 65535, then optionally
// "/" or "?" and characters from A-Z, a-z, 0-9 and "-._~/?&=+:@,;%#". A "%" is followed by two
// hex digits. "$1" may occur once, and only when the path ends in "/*"; no other "$".
// path is the path of the same redirect.
func CheckRedirectDestination(destination, path string) error {
	if len(destination) < minRedirectDestinationBytes || len(destination) > maxRedirectDestinationBytes {
		return errNoDestination
	}
	parts, hasScheme := splitDestination(destination)
	if !hasScheme || !IsHostname(parts.hostname) || (parts.hasPort && !isPort(parts.port)) {
		return errNoDestination
	}
	_, pathHasStar := SplitRedirectPath(path)
	return checkDestinationTail(parts.tail, pathHasStar)
}

// CheckRedirectCode is the rule of a redirect's kind: 301 or 302.
func CheckRedirectCode(code int) error {
	if !slices.Contains(redirectCodes, code) {
		return errNoRedirectCode
	}
	return nil
}

// RedirectLoops says whether a redirect would never end: its path takes every address of the
// domain ("/" or "/*") and its destination's hostname is one of the names the domain answers
// on. It is asked about a path and a destination that passed their rules.
func RedirectLoops(path, destination string, answeredNames []string) bool {
	parts, _ := splitDestination(destination)
	return takesWholeSite(path) && slices.Contains(answeredNames, parts.hostname)
}

// destinationParts is a redirect's destination taken apart, each part as typed and unchecked.
type destinationParts struct {
	hostname string
	port     string
	hasPort  bool
	// tail is everything from the first "/" or "?" after the scheme on.
	tail string
}

func splitDestination(destination string) (parts destinationParts, hasScheme bool) {
	for _, scheme := range destinationSchemes {
		afterScheme, hasThisScheme := strings.CutPrefix(destination, scheme)
		if !hasThisScheme {
			continue
		}
		authority := afterScheme
		if tailStart := strings.IndexAny(afterScheme, "/?"); tailStart >= 0 {
			authority, parts.tail = afterScheme[:tailStart], afterScheme[tailStart:]
		}
		parts.hostname, parts.port, parts.hasPort = strings.Cut(authority, ":")
		return parts, true
	}
	return destinationParts{}, false
}

func isPort(text string) bool {
	port, isNumber := wholeNumber(text)
	return isNumber && port >= 1 && port <= maxPort
}

func checkDestinationTail(tail string, pathHasStar bool) error {
	beforeCapture, afterCapture, hasCapture := strings.Cut(tail, starCapture)
	withoutCapture := beforeCapture + afterCapture
	if strings.Contains(withoutCapture, "$") || (hasCapture && !pathHasStar) {
		return errDollar
	}
	if !hasOnly(withoutCapture, destinationTailCharacters) {
		return errNoDestination
	}
	// Asked of the tail as typed: with the capture taken out, "%4$11" would read "%41".
	if !hasWholePercentEscapes(tail) {
		return errPercent
	}
	return nil
}

// hasWholePercentEscapes says whether every "%" is followed by two hex digits.
func hasWholePercentEscapes(text string) bool {
	for start := range len(text) {
		if text[start] != '%' {
			continue
		}
		escape := text[start+1:]
		if len(escape) < 2 || !hasOnly(escape[:2], hexDigits) {
			return false
		}
	}
	return true
}
