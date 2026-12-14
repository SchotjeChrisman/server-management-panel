package logparse

import (
	"strings"
)

// WaitingUpdate is an Inst line of apt-get --simulate: the package, the version installed (empty
// for a package that would be new), the version available, and whether one of its suites is a
// security one.
type WaitingUpdate struct {
	Package    string
	Installed  string
	Available  string
	IsSecurity bool
}

const (
	instPrefix     = "Inst "
	securitySuffix = "-security"
	suiteSeparator = ", "

	minPackageBytes      = 2
	maxPackageBytes      = 100
	maxArchitectureBytes = 20
	maxVersionBytes      = 100

	lowerCaseLetters       = "abcdefghijklmnopqrstuvwxyz"
	letters                = lowerCaseLetters + "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	packageCharacters      = lowerCaseLetters + digits + "+-."
	architectureCharacters = lowerCaseLetters + digits
	versionCharacters      = letters + digits + ".+~:-"
)

// ParseInstLine reads a line Inst <package> [<installed>] (<available> <suite>[, <suite>...]
// [<architecture>]), the part [<installed>] missing for a new package. apt puts " [...]" behind
// it, the packages still broken at that point, when there are any; that list is taken and not
// read. A package is 2 to 100 of a-z, 0-9, "+", "-" and "." beginning with a letter or digit,
// optionally ":" and an architecture; a version 1 to 100 of letters, digits and ".+~:-".
func ParseInstLine(line string) (WaitingUpdate, bool) {
	if isTooLong(line) {
		return WaitingUpdate{}, false
	}
	rest, isInst := strings.CutPrefix(line, instPrefix)
	packageName, rest, hasRest := strings.Cut(rest, " ")
	if !isInst || !hasRest || !IsPackage(packageName) {
		return WaitingUpdate{}, false
	}
	installed := ""
	if bracketed, isUpgrade := strings.CutPrefix(rest, "["); isUpgrade {
		var isClosed bool
		installed, rest, isClosed = strings.Cut(bracketed, "] ")
		if !isClosed || !isVersion(installed) {
			return WaitingUpdate{}, false
		}
	}
	candidate, isOpened := strings.CutPrefix(rest, "(")
	candidate, broken, isClosed := strings.Cut(candidate, ")")
	if !isOpened || !isClosed || !isBrokenList(broken) {
		return WaitingUpdate{}, false
	}
	available, suites, isCandidate := parseCandidate(candidate)
	if !isCandidate {
		return WaitingUpdate{}, false
	}
	isSecurity := false
	for _, suite := range suites {
		isSecurity = isSecurity || strings.HasSuffix(suite, securitySuffix)
	}
	return WaitingUpdate{Package: packageName, Installed: installed, Available: available, IsSecurity: isSecurity}, true
}

// parseCandidate reads <available> <suite>[, <suite>...] [<architecture>].
func parseCandidate(candidate string) (available string, suites []string, isCandidate bool) {
	available, rest, hasRest := strings.Cut(candidate, " ")
	if !hasRest || !isVersion(available) {
		return "", nil, false
	}
	suitesText, architecture, hasArchitecture := cutLast(rest, " [")
	architecture, isClosed := strings.CutSuffix(architecture, "]")
	if !hasArchitecture || !isClosed || !isArchitecture(architecture) {
		return "", nil, false
	}
	suites = strings.Split(suitesText, suiteSeparator)
	for _, suite := range suites {
		if suite == "" || strings.ContainsAny(suite, " ,") {
			return "", nil, false
		}
	}
	return available, suites, true
}

// isBrokenList says whether what follows the closing parenthesis is nothing or " [" and package
// names, each followed by a space, then "]".
func isBrokenList(text string) bool {
	if text == "" {
		return true
	}
	names, isList := strings.CutPrefix(text, " [")
	names, isClosed := strings.CutSuffix(names, "]")
	if !isList || !isClosed {
		return false
	}
	for _, name := range splitAtSpaces(names) {
		if !IsPackage(name) {
			return false
		}
	}
	return true
}

// IsPackage says whether a text is a package name by the rule of ParseInstLine. It also decides
// which names of /run/reboot-required.pkgs a page may show.
func IsPackage(text string) bool {
	name, architecture, hasArchitecture := strings.Cut(text, ":")
	if hasArchitecture && !isArchitecture(architecture) {
		return false
	}
	if len(name) < minPackageBytes || len(name) > maxPackageBytes || !hasOnly(name, packageCharacters) {
		return false
	}
	return strings.ContainsRune(lowerCaseLetters+digits, rune(name[0]))
}

func isArchitecture(text string) bool {
	return text != "" && len(text) <= maxArchitectureBytes && hasOnly(text, architectureCharacters)
}

func isVersion(text string) bool {
	return text != "" && len(text) <= maxVersionBytes && hasOnly(text, versionCharacters)
}

// cutLast cuts a text around the last separator in it.
func cutLast(text, separator string) (before, after string, found bool) {
	index := strings.LastIndex(text, separator)
	if index < 0 {
		return text, "", false
	}
	return text[:index], text[index+len(separator):], true
}
