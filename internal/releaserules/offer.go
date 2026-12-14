package releaserules

import "errors"

// Build is what a build of the panel carries, or what a release's sums file says of its build.
type Build struct {
	Version string
	// Built is the build moment in Unix seconds; 0 for a build made by hand.
	Built int64
	// Deploy is the deploy number.
	Deploy int
}

// Decision is whether a release a channel took is offered against the build that runs.
type Decision int

const (
	Offered Decision = iota
	// UpToDate: the release is the version that runs.
	UpToDate
	// NewerThanChannel: what runs comes after the release, by its numbered version or by its
	// build moment.
	NewerThanChannel
	// NeedsInstallSteps: the release has a higher deploy number, so it needs its install steps
	// run by hand.
	NeedsInstallSteps
	// BuiltByHand: what runs is version dev, which is never updated from releases.
	BuiltByHand
)

// The reasons a release is not installed, each the end of a sentence "The release 0.11.0 was not
// installed: ...".
var (
	ErrNotNewer     = errors.New("it is not newer than the version running here")
	ErrInstallSteps = errors.New("it needs its install steps run by hand")
)

// Decide says whether the release is offered against the running build. A release is never
// offered over a newer version, and Rolling, which has no order of versions, goes only forward in
// build moments.
func Decide(running, release Build) Decision {
	switch {
	case running.Version == DevVersion:
		return BuiltByHand
	case release.Version == running.Version:
		return UpToDate
	case isBefore(release, running):
		return NewerThanChannel
	case release.Deploy > running.Deploy:
		return NeedsInstallSteps
	}
	return Offered
}

// MayInstall says why the release may not be installed over the running build, or nil when it
// may: as Decide, whatever the kinds of the two versions.
func MayInstall(running, release Build) error {
	switch Decide(running, release) {
	case Offered:
		return nil
	case NeedsInstallSteps:
		return ErrInstallSteps
	}
	return ErrNotNewer
}

// isBefore says whether the release comes before the running build: both numbered and the
// release's version first in the order, or built before it.
func isBefore(release, running Build) bool {
	releaseVersion, isReleaseVersion := ParseVersion(release.Version)
	runningVersion, isRunningVersion := ParseVersion(running.Version)
	if isReleaseVersion && isRunningVersion && releaseVersion.Before(runningVersion) {
		return true
	}
	return release.Built < running.Built
}
