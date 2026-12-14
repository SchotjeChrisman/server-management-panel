package ips

import (
	"context"
	"strings"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// writeDefaultSites has the root service write the default sites for the list as it is now, one
// for all addresses and one per address, and load them: they answer 404 for a name no site has,
// so such a name never shows some account's site. It is one job for the watcher, about the
// addresses that changed.
//
// The root service goes on once it has read a request, so neither request ends with the
// browser's; the client bounds the wait for each answer. What the root service says beside its
// answer can name files and lines of any account's site: it is part of the error, which goes to
// the server's log, and of what the watcher is told, and never of a page.
func (service *Service) writeDefaultSites(ctx context.Context, watcher steps.Watcher, changed []Address) error {
	addresses, err := service.Addresses(ctx)
	if err != nil {
		return err
	}
	write := func(ctx context.Context) ([]string, error) {
		return service.webServer.WriteDefaultSites(ctx, rootapi.DefaultSitesFields{Addresses: addresses})
	}
	job := []steps.Step{
		{Phrase: "Write default sites", Run: write},
		{Phrase: "Reload web server", Run: service.webServer.ReloadWebServer},
	}
	return steps.Run(context.WithoutCancel(ctx), watcher, namesOf(changed), job, nil)
}

// namesOf lists addresses as a watcher is told of them: "203.0.113.11, 203.0.113.12".
func namesOf(addresses []Address) string {
	names := make([]string, len(addresses))
	for position, address := range addresses {
		names[position] = address.Address
	}
	return strings.Join(names, ", ")
}
