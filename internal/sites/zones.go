package sites

import (
	"context"
	"errors"

	"serverpanel/internal/steps"
)

// This file holds what the domains ask of their zones on the name server. Package dns answers
// it; the program hands it over with UseZones, so that this package does not know dns.

// Zones changes the zone rows of a domain at each event of this package and says what the name
// server is to be asked then. A method answers with an *accounts.FieldError for a refusal, at
// the field of the form that asked, or with anything else for a failure of the panel.
type Zones interface {
	// DomainAdded gives a new domain, whose row is written, its zone. nameServerAddresses are
	// the two addresses a pair of name servers for the domain gets with it; nil: none.
	DomainAdded(ctx context.Context, domain Domain, nameServerAddresses []string) (ZoneChange, error)
	// DomainsRemoved takes the zones of domains that are about to be removed off the name
	// server. Their rows go with the domains' rows.
	DomainsRemoved(domains []Domain) ZoneChange
	// PointerAdded checks the zone the new pointer gets.
	PointerAdded(ctx context.Context, domain Domain, pointer string) (ZoneChange, error)
	// PointersRemoved is called once the pointers' rows are gone.
	PointersRemoved(domain Domain) ZoneChange
	SubdomainAdded(ctx context.Context, domain Domain, label string) (ZoneChange, error)
	SubdomainsRemoved(ctx context.Context, domain Domain, labels []string) (ZoneChange, error)
}

// ZoneChange is what an event did to the zone rows of a domain, and what the name server is to
// be asked for it.
type ZoneChange struct {
	// Steps read the rows when they run, so the same steps run again send the zones as the rows
	// stand by then.
	Steps []ZoneStep
	// PutBack puts the zone rows back as they were before the change; nil when none changed.
	PutBack func(ctx context.Context) error
	// Notice is a sentence for the page about what the zone kept that the change did not ask
	// for; empty when there is none.
	Notice string
	// After are the steps that come once the name server has loaded the zones, such as the mail
	// that follows the MX records. When one of them fails the change stays, and the page says so
	// with AfterFailed behind the reason. Only FollowZones runs them.
	After       []ZoneStep
	AfterFailed string
}

// ZoneStep is one operation of the root service for the zones.
type ZoneStep struct {
	steps.Step
	// RefusalMeans is the sentence the page shows when the root service refuses the step;
	// empty: the root service's own reason.
	RefusalMeans string
}

// UseZones hands over what keeps the zones. It is called once, before the first job.
func (service *Service) UseZones(zones Zones) {
	service.zones = zones
}

// jobSteps returns the steps of the change as steps of a job of this package.
func (change ZoneChange) jobSteps() []step {
	return zoneJobSteps(change.Steps)
}

func zoneJobSteps(zoneSteps []ZoneStep) []step {
	list := make([]step, len(zoneSteps))
	for position, zoneStep := range zoneSteps {
		list[position] = step{Step: zoneStep.Step, refusalMeans: zoneStep.RefusalMeans}
	}
	return list
}

// notingSteps returns the steps of the change as steps of a job that note in loaded how far they
// got: the first writes the zones, the last reloads the name server.
func (change ZoneChange) notingSteps(loaded *loadedParts) []step {
	list := change.jobSteps()
	if len(list) == 0 {
		return list
	}
	list[0] = notingDone(list[0], &loaded.zonesWritten)
	last := len(list) - 1
	list[last] = notingDone(list[last], &loaded.nameServer)
	return list
}

// putBack puts the zone rows back, when the change wrote any.
func (change ZoneChange) putBack(ctx context.Context) error {
	if change.PutBack == nil {
		return nil
	}
	return change.PutBack(ctx)
}

// sendAgainIfKept sends the zones once more, from the rows as they are after the put-back, when
// the name server or its files may hold the change of a job that ended with jobErr: the name
// server loaded it, or the job was stopped between writing the zones and the reload, whose test
// would have put them back. A named that starts, or the next change, would load them otherwise.
// Nobody watches this: a second Activity entry under the change's name would read as the change
// being done. Its failure goes to the server's log with the job's error.
func (change ZoneChange) sendAgainIfKept(ctx context.Context, loaded loadedParts, jobErr error) error {
	isStoppedAfterWriting := loaded.zonesWritten && errors.Is(jobErr, steps.ErrStopped)
	if !loaded.nameServer && !isStoppedAfterWriting {
		return nil
	}
	return run(ctx, nil, "", nil, change.jobSteps()...)
}

// RunAlone runs a job of another package under the one lock of the server: it waits for the
// job that runs as every job of this package does, and answers ErrBusy when the wait is over.
// The context job gets does not end with the browser's request.
func (service *Service) RunAlone(ctx context.Context, job func(ctx context.Context) error) error {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return err
	}
	defer end()
	return job(ctx)
}

// FollowZones has the name server follow a change of a domain's zone rows that is a job of its
// own, such as a record added on a zone page: ctx is that of a job RunAlone runs, and the
// watcher is told of the steps under the domain's name. When a step fails or is stopped before
// the name server has loaded the zones, the rows are put back, the zones sent again when they
// may hold the change, and the answer is a *FailedError that says nothing was changed, as for a
// change of a site. A step of After that fails leaves the change as it is.
func FollowZones(ctx context.Context, watcher steps.Watcher, domain Domain, change ZoneChange) error {
	var loaded loadedParts
	err := run(ctx, watcher, domain.Name, nil, append(change.notingSteps(&loaded), zoneJobSteps(change.After)...)...)
	if err == nil {
		return nil
	}
	var failed *FailedError
	if loaded.nameServer {
		if errors.As(err, &failed) {
			failed.Reason += change.AfterFailed
		}
		return err
	}
	if errors.As(err, &failed) {
		failed.Reason += nothingChanged
	}
	return errors.Join(err, change.putBack(ctx), change.sendAgainIfKept(ctx, loaded, err))
}
