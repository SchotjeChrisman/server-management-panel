package sites

import (
	"context"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// BringInStep is for the start of the panel: it sends the root service the default sites, the
// PHP pool and the site of every finished domain and the log rotation again, and has both
// services reload once. The root service leaves a file alone that already holds what is asked,
// so on a server that is in step nothing changes. It is one job for the watcher.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return err
	}
	defer end()

	addresses, err := service.addresses.Addresses(ctx)
	if err != nil {
		return err
	}
	domains, err := service.all(ctx)
	if err != nil {
		return err
	}
	list := []step{service.writeDefaultSites(addresses)}
	for _, domain := range domains {
		if domain.NotFinished {
			continue
		}
		writeSite, err := service.writeSite(ctx, domain)
		if err != nil {
			return err
		}
		extra, err := service.phpExtra(ctx, domain.Name)
		if err != nil {
			return err
		}
		list = append(list, service.writePool(domain, extra), writeSite)
	}
	list = append(list, service.writeLogRotation(), service.reloadPHP(), service.reloadWebServer())
	return run(ctx, watcher, "", nil, list...)
}

func (service *Service) writeDefaultSites(addresses []string) step {
	return operation("Write default sites", func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteDefaultSites(ctx, rootapi.DefaultSitesFields{Addresses: addresses})
	})
}
