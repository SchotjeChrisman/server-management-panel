// Package releaserules holds the rules of the panel's releases that both programs check, each on
// its own: what a version and a tag are and how versions are ordered, which release a channel
// takes, whether a release may be offered or installed over the build that runs, the sums file
// and its signature, and what a release's tarball may hold.
//
// It uses nothing of the panel, and nothing outside the standard library.
package releaserules

import (
	"strconv"
	"strings"
)

// DevVersion is the version of a build made by hand; it is no release's.
const DevVersion = "dev"

// RollingTag is the tag of the one rolling release.
const RollingTag = "rolling"

const (
	rollingPrefix      = "rolling-"
	rollingStampDigits = 14
	rollingCommitHex   = 7
	maxNumberDigits    = 9
	maxBuiltDigits     = 11
)

// The stages of a numbered version, in their order.
const (
	stageAlpha = iota
	stageBeta
	stageNone
)

// Version is a release's version as its rule reads it.
type Version struct {
	Text string
	// IsRolling: a build of main, which has no place in the order of numbered versions.
	IsRolling bool
	major     int
	minor     int
	stage     int
	number    int
}

// ParseVersion reads a version by its rule: "X.Y.0", "X.Y.0-alpha.N", "X.Y.0-beta.N", or
// "rolling-" with 14 digits, "-" and 7 lowercase hexadecimal digits. "dev" is none of them.
func ParseVersion(text string) (Version, bool) {
	if rolling, isRolling := strings.CutPrefix(text, rollingPrefix); isRolling {
		stamp, commit, hasDash := strings.Cut(rolling, "-")
		isRollingVersion := hasDash && len(stamp) == rollingStampDigits && isDigits(stamp) &&
			len(commit) == rollingCommitHex && isLowerHex(commit)
		return Version{Text: text, IsRolling: true}, isRollingVersion
	}
	release, prerelease, hasStage := strings.Cut(text, "-")
	parts := strings.Split(release, ".")
	if len(parts) != 3 || parts[2] != "0" {
		return Version{}, false
	}
	major, isMajor := wholeNumber(parts[0], 0)
	minor, isMinor := wholeNumber(parts[1], 0)
	if !isMajor || !isMinor {
		return Version{}, false
	}
	version := Version{Text: text, major: major, minor: minor, stage: stageNone}
	if !hasStage {
		return version, true
	}
	stageName, numberText, hasNumber := strings.Cut(prerelease, ".")
	number, isNumber := wholeNumber(numberText, 1)
	switch {
	case !hasNumber || !isNumber:
		return Version{}, false
	case stageName == "alpha":
		version.stage = stageAlpha
	case stageName == "beta":
		version.stage = stageBeta
	default:
		return Version{}, false
	}
	version.number = number
	return version, true
}

// IsVersion says whether a text is a version by the rule of ParseVersion.
func IsVersion(text string) bool {
	_, isVersion := ParseVersion(text)
	return isVersion
}

// IsStable says whether a version is a numbered one without alpha or beta.
func (version Version) IsStable() bool {
	return !version.IsRolling && version.stage == stageNone
}

// Before says whether a numbered version comes before another: by X, then Y, then the stage
// (alpha before beta before none), then N. A rolling version comes before nothing.
func (version Version) Before(other Version) bool {
	if version.IsRolling || other.IsRolling {
		return false
	}
	for _, pair := range [][2]int{{version.major, other.major}, {version.minor, other.minor}, {version.stage, other.stage}, {version.number, other.number}} {
		if pair[0] != pair[1] {
			return pair[0] < pair[1]
		}
	}
	return false
}

// Tag is the tag a release of this version has: "v" and a numbered version, or "rolling".
func (version Version) Tag() string {
	if version.IsRolling {
		return RollingTag
	}
	return "v" + version.Text
}

// TarballName is the name of a release's tarball.
func TarballName(version string) string {
	return TopFolder(version) + ".tar.gz"
}

// TopFolder is the one folder a release's tarball holds everything under.
func TopFolder(version string) string {
	return "server-panel-" + version + "-linux-amd64"
}

// ParseBuilt reads a build moment: the Unix seconds of a commit, 1 to 11 digits without a
// leading zero.
func ParseBuilt(text string) (int64, bool) {
	if len(text) > maxBuiltDigits || !isDigits(text) || (len(text) > 1 && text[0] == '0') || text == "0" {
		return 0, false
	}
	built, err := strconv.ParseInt(text, 10, 64)
	return built, err == nil
}

// wholeNumber reads 1 to 9 digits without a leading zero, the lowest value allowed lowest.
func wholeNumber(text string, lowest int) (int, bool) {
	if len(text) > maxNumberDigits || !isDigits(text) || (len(text) > 1 && text[0] == '0') {
		return 0, false
	}
	number, err := strconv.Atoi(text)
	return number, err == nil && number >= lowest
}

func isDigits(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range []byte(text) {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func isLowerHex(text string) bool {
	for _, character := range []byte(text) {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}
