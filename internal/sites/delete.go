package sites

import (
	"context"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/steps"
)

// Delete handles "Delete" of Domain setup: names are the ticked rows. Each domain loses its FTP
// accounts, its mail, its web server configuration and its PHP pool, both services are reloaded, its zones
// leave the name server, its folder goes with everything in it, then its certificates and keys, and then its row. Nothing is deleted when one
// name is refused. Every step can be repeated, so a delete that failed halfway is asked again
// from the list, where the domain stands as not finished. Each domain is a job of its own for the watcher; when one
// fails or is stopped, the domains after it are not touched.
func (service *Service) Delete(ctx context.Context, owner accounts.Account, names []string, watcher steps.Watcher) error {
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
		if err := service.deleteOne(ctx, domain, watcher); err != nil {
			return err
		}
	}
	return nil
}

// deleteOne marks the domain not finished first, so that a delete that stops halfway leaves a
// domain that says so, is not served and can only be deleted again.
func (service *Service) deleteOne(ctx context.Context, domain Domain, watcher steps.Watcher) error {
	removingFTP, err := service.ftp.DomainRemoving(ctx, domain)
	if err != nil {
		return err
	}
	if err := service.setNotFinished(ctx, domain.Name, true); err != nil {
		return err
	}
	finish := func(ctx context.Context) error { return service.remove(ctx, domain.Name) }
	list := slices.Concat(ftpSteps(removingFTP), mailSteps(service.mail.DomainRemoving(domain)),
		[]step{service.removeSite(domain), service.reloadPHP(), service.reloadWebServer()},
		service.zones.DomainsRemoved([]Domain{domain}).jobSteps(), []step{service.removeFolders(domain), service.removeCertificates(domain)})
	return service.runOnNotFinished(ctx, watcher, domain, finish, list...)
}
