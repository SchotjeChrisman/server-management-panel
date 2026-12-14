package releaserules

import "strings"

// The release channels an admin chooses from on Administrator settings.
const (
	Stable  = "stable"
	Testing = "testing"
	Rolling = "rolling"
)

// Channels are the channels in the order the choice shows them.
var Channels = []string{Stable, Testing, Rolling}

// The names of a release's two small files.
const (
	SumsName      = "SHA256SUMS"
	SignatureName = "SHA256SUMS.sig"
)

// Release is one release of the list GitHub Releases answers with, as far as a check reads it.
type Release struct {
	Tag     string
	IsDraft bool
	Assets  []Asset
}

// Asset is one file of a release.
type Asset struct {
	ID   int64
	Name string
	Size int64
}

// Taken is the release a channel takes, with its three files.
type Taken struct {
	Version   Version
	Sums      Asset
	Signature Asset
	Tarball   Asset
}

// Choose returns the release the channel takes, if the list has one. Drafts, releases whose tag
// is not a tag, releases that lack one of their three files and a tag given twice are dropped
// first. Stable takes the newest release tagged vX.Y.0, Testing the newest numbered one, Rolling
// the release tagged "rolling". GitHub's pre-release mark is not read: the tag decides.
func Choose(channel string, releases []Release) (Taken, bool) {
	var newest Taken
	isFound := false
	for _, taken := range usableReleases(releases) {
		switch {
		case channel == Rolling && taken.Version.IsRolling:
			return taken, true
		case taken.Version.IsRolling:
		case channel == Stable && !taken.Version.IsStable():
		case channel != Stable && channel != Testing:
		case !isFound || newest.Version.Before(taken.Version):
			newest, isFound = taken, true
		}
	}
	return newest, isFound
}

// usableReleases returns the releases a channel may take, each with its three files.
func usableReleases(releases []Release) []Taken {
	tagCounts := map[string]int{}
	for _, release := range releases {
		tagCounts[release.Tag]++
	}
	var usable []Taken
	for _, release := range releases {
		if release.IsDraft || tagCounts[release.Tag] > 1 {
			continue
		}
		if taken, isUsable := takenOf(release); isUsable {
			usable = append(usable, taken)
		}
	}
	return usable
}

// takenOf reads a release's version from its tag, or for "rolling" from the one tarball whose
// name holds a rolling version, and finds its three files.
func takenOf(release Release) (Taken, bool) {
	var taken Taken
	if release.Tag == RollingTag {
		var rollingTarballs []Asset
		for _, asset := range release.Assets {
			if version, isVersion := versionOfTarball(asset.Name); isVersion && version.IsRolling {
				rollingTarballs = append(rollingTarballs, asset)
				taken.Version = version
			}
		}
		if len(rollingTarballs) != 1 {
			return Taken{}, false
		}
	} else {
		numbered, isTag := strings.CutPrefix(release.Tag, "v")
		version, isVersion := ParseVersion(numbered)
		if !isTag || !isVersion || version.IsRolling {
			return Taken{}, false
		}
		taken.Version = version
	}
	sums, hasSums := assetNamed(release.Assets, SumsName)
	signature, hasSignature := assetNamed(release.Assets, SignatureName)
	tarball, hasTarball := assetNamed(release.Assets, TarballName(taken.Version.Text))
	if !hasSums || !hasSignature || !hasTarball {
		return Taken{}, false
	}
	taken.Sums, taken.Signature, taken.Tarball = sums, signature, tarball
	return taken, true
}

func versionOfTarball(name string) (Version, bool) {
	inner, hasPrefix := strings.CutPrefix(name, "server-panel-")
	text, hasSuffix := strings.CutSuffix(inner, "-linux-amd64.tar.gz")
	if !hasPrefix || !hasSuffix {
		return Version{}, false
	}
	return ParseVersion(text)
}

func assetNamed(assets []Asset, name string) (Asset, bool) {
	var found Asset
	count := 0
	for _, asset := range assets {
		if asset.Name == name {
			found = asset
			count++
		}
	}
	return found, count == 1
}
