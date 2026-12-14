package panelupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"serverpanel/internal/releaserules"
)

// A check reads the list of releases, takes the release of the chosen channel, fetches its sums
// file and signature, checks them, and says whether the release is offered against this
// panel-web. A check writes no Activity entry: its outcome stands on 024 until panel-web
// restarts, and a failed one in the server's log too.

// Kind is what a check found.
type Kind int

const (
	// NotChecked: no check of the chosen channel ran since panel-web started.
	NotChecked Kind = iota
	UpToDate
	// Available: the release is offered, and Update panel installs it.
	Available
	// NewerThanChannel: this panel runs a version after the channel's newest.
	NewerThanChannel
	// NeedsInstallSteps: the release has a higher deploy number.
	NeedsInstallSteps
	// BuiltByHand: this panel is version dev, never updated from releases.
	BuiltByHand
	// NoRelease: the channel has no release yet.
	NoRelease
	// Unreachable: GitHub Releases did not answer as it should; Reason says how.
	Unreachable
	// Refused: the release's sums file did not pass its checks; Reason says which.
	Refused
)

// ByPanel is who an automatic check is by.
const ByPanel = "the panel"

// checkBrake is how long a check's outcome is shown again in place of a new check.
const checkBrake = 60 * time.Second

// Outcome is what a check found, when and by whom.
type Outcome struct {
	Kind    Kind
	Channel string
	Moment  time.Time
	// By is the admin who pressed Check now, or ByPanel.
	By string
	// Release is the release the channel took and Build what its sums file says, when the check
	// got that far.
	Release releaserules.Taken
	Build   releaserules.Build
	// Reason is the sentence of Unreachable and Refused.
	Reason string
}

// IsOffered says whether Update panel installs the release the check found.
func (outcome Outcome) IsOffered() bool {
	return outcome.Kind == Available
}

// LastCheck returns the outcome of the last check of the channel chosen now.
func (service *Service) LastCheck() Outcome {
	service.lock.Lock()
	defer service.lock.Unlock()
	if service.last.Channel != service.reach.Channel() {
		return Outcome{}
	}
	return service.last
}

// ForgetCheck forgets the outcome of the last check, as a change of the channel does.
func (service *Service) ForgetCheck() {
	service.lock.Lock()
	defer service.lock.Unlock()
	service.last = Outcome{}
}

// Check asks GitHub Releases for the release of the chosen channel, by an admin or ByPanel. Within
// a minute of the last check of the same channel it returns that one's outcome again. It is
// refused with ErrNoKey or ErrNoRepository, before anything is fetched.
func (service *Service) Check(ctx context.Context, by string) (Outcome, error) {
	if err := service.CheckReach(); err != nil {
		return Outcome{}, err
	}
	service.checkLock.Lock()
	defer service.checkLock.Unlock()
	if last := service.LastCheck(); last.Kind != NotChecked && service.now().Sub(last.Moment) < checkBrake {
		return last, nil
	}
	channel := service.reach.Channel()
	outcome := service.checkChannel(ctx, channel)
	outcome.Channel, outcome.Moment, outcome.By = channel, service.now(), by
	if outcome.Kind == Unreachable || outcome.Kind == Refused {
		log.Printf("the check for panel updates of %s failed: %s", channel, outcome.Reason)
	}
	service.lock.Lock()
	service.last = outcome
	service.lock.Unlock()
	if outcome.Kind == NeedsInstallSteps {
		if err := service.tellOfInstallSteps(ctx, outcome); err != nil {
			log.Printf("the admins were not told that %s needs its install steps: %v", outcome.Release.Version.Text, err)
		}
	}
	return outcome, nil
}

// checkChannel finds the outcome of a check: the release the channel takes, checked, and what
// it is against this panel-web.
func (service *Service) checkChannel(ctx context.Context, channel string) Outcome {
	if service.reach.Own.Version == releaserules.DevVersion {
		return Outcome{Kind: BuiltByHand}
	}
	releases, err := service.listReleases(ctx)
	if err != nil {
		return Outcome{Kind: Unreachable, Reason: err.Error()}
	}
	taken, isTaken := releaserules.Choose(channel, releases)
	if !isTaken {
		return Outcome{Kind: NoRelease}
	}
	outcome := Outcome{Release: taken}
	sums, err := service.fetchSums(ctx, taken)
	var reach *ReachError
	switch {
	case errors.As(err, &reach):
		outcome.Kind, outcome.Reason = Unreachable, err.Error()
		return outcome
	case err != nil:
		outcome.Kind, outcome.Reason = Refused, releaserules.NotOffered(taken.Version.Text, err)
		return outcome
	}
	outcome.Build = sums.Build
	switch releaserules.Decide(service.reach.Own, sums.Build) {
	case releaserules.UpToDate:
		outcome.Kind = UpToDate
	case releaserules.NewerThanChannel:
		outcome.Kind = NewerThanChannel
	case releaserules.NeedsInstallSteps:
		outcome.Kind = NeedsInstallSteps
	case releaserules.BuiltByHand:
		outcome.Kind = BuiltByHand
	default:
		outcome.Kind = Available
	}
	return outcome
}

// fetchSums fetches the sums file and its signature of the release taken and checks them with
// the release key.
func (service *Service) fetchSums(ctx context.Context, taken releaserules.Taken) (releaserules.Sums, error) {
	var sums, signature bytes.Buffer
	if err := service.fetchAsset(ctx, taken.Sums, releaserules.MaxSumsBytes, smallFileWait, &sums); err != nil {
		return releaserules.Sums{}, err
	}
	if err := service.fetchAsset(ctx, taken.Signature, releaserules.SignatureBytes, smallFileWait, &signature); err != nil {
		return releaserules.Sums{}, err
	}
	return releaserules.CheckSums(service.reach.Source.Key, sums.Bytes(), signature.Bytes(), taken.Version.Text)
}

// InstallStepsSentence says a release needs its install steps run by hand.
func InstallStepsSentence(version string) string {
	return version + " needs its install steps run by hand: read its README."
}

// tellOfInstallSteps sends every admin one message about a release that needs its install steps,
// while the panel updates automatically, once per release.
func (service *Service) tellOfInstallSteps(ctx context.Context, outcome Outcome) error {
	if !service.reach.IsAutomatic() {
		return nil
	}
	looks, err := service.readLooks(ctx)
	if err != nil {
		return err
	}
	version := outcome.Release.Version.Text
	if looks.lastTold == version {
		return nil
	}
	text := fmt.Sprintf("%s %s", InstallStepsSentence(version), service.ReleaseAddress(outcome.Release.Version))
	if err := service.reach.TellAdmins(ctx, version+" needs its install steps run by hand", text); err != nil {
		return err
	}
	looks.lastTold = version
	return service.writeLooks(ctx, looks)
}
