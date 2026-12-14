package sites

import (
	"context"
	"errors"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/steps"
)

// Named returns the domains of an account that a request names, each once and as they stand
// now. A name that is no domain of that account refuses the whole request, before anything is
// changed, with the same answer whether or not another account has it.
func (service *Service) Named(ctx context.Context, owner accounts.Account, names []string) ([]Domain, error) {
	own, err := service.Of(ctx, owner.Username)
	if err != nil {
		return nil, err
	}
	var named []Domain
	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		position := slices.IndexFunc(own, func(domain Domain) bool { return domain.Name == name })
		if position < 0 {
			return nil, accounts.ErrNotAllowed
		}
		named = append(named, own[position])
	}
	return named, nil
}

// Suspend handles "Suspend / unsuspend" of Domain setup: names are the ticked rows, and each has
// its suspended mark turned around and its site written again. A suspended site answers 503 on
// every name and path; its files, pool and settings stay. Nothing changes when one name is
// refused. When the server does not take the change of one domain, that domain stays as it
// was, the ones before it stay changed and the ones after it are not touched; the same when
// the watcher, for which each domain is a job of its own, stops one.
func (service *Service) Suspend(ctx context.Context, owner accounts.Account, names []string, watcher steps.Watcher) error {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return err
	}
	defer end()

	ticked, err := service.Named(ctx, owner, names)
	if err != nil {
		return err
	}
	for _, domain := range ticked {
		if domain.NotFinished {
			return errNotFinished(domain.Name)
		}
	}
	for _, domain := range ticked {
		if err := service.turnSuspension(ctx, domain, watcher); err != nil {
			return err
		}
	}
	return nil
}

const nothingChanged = " Nothing was changed."

// turnSuspension is the way every change of a finished domain goes: the row is written, the
// site is written again and loaded, and when the server does not take it the row is undone.
// Once the site is loaded the change stays: the mail follows it in the same job, and the FTP
// server then follows as a job of its own, also when the mail did not.
func (service *Service) turnSuspension(ctx context.Context, domain Domain, watcher steps.Watcher) error {
	wasSuspended := domain.Suspended
	domain.Suspended = !wasSuspended
	if err := service.setSuspended(ctx, domain.Name, domain.Suspended); err != nil {
		return err
	}
	isLoaded, err := service.load(ctx, domain, watcher)
	var failed *FailedError
	if isLoaded {
		if errors.As(err, &failed) {
			failed.Reason = mailDidNotFollow
		}
		return errors.Join(err, service.followOnFTP(ctx, domain, watcher))
	}
	if errors.As(err, &failed) {
		failed.Reason += nothingChanged
	}
	return errors.Join(err, service.setSuspended(ctx, domain.Name, wasSuspended))
}

// load writes the site of a domain as it stands in domain, has the web server load it and then
// the mail follow it. isLoaded says whether the web server loaded it.
func (service *Service) load(ctx context.Context, domain Domain, watcher steps.Watcher) (isLoaded bool, err error) {
	writeSite, err := service.writeSite(ctx, domain)
	if err != nil {
		return false, err
	}
	reload := notingDone(service.reloadWebServer(), &isLoaded)
	err = run(ctx, watcher, domain.Name, nil, slices.Concat([]step{writeSite, reload}, mailSteps(service.mail.DomainChanged(domain)))...)
	return isLoaded, err
}
