package dns

import (
	"context"

	"serverpanel/internal/steps"
)

// BringInStep is for the start of the panel, after sites has brought the web server in step:
// every finished domain without a zone gets its default records, the zones of every finished
// domain are sent again and the name server reloads once. A zone that was not changed is written
// as it was, so on a server that is in step nothing changes. It is one job for the watcher.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		domains, err := service.sites.All(ctx)
		if err != nil {
			return err
		}
		var list []steps.Step
		for _, domain := range domains {
			if domain.NotFinished {
				continue
			}
			if _, err := service.zoneOf(ctx, domain); err != nil {
				return err
			}
			list = append(list, service.sendZones(domain).Step)
		}
		list = append(list, service.reloadNameServer().Step)
		return steps.Run(ctx, watcher, "", list, nil)
	})
}
