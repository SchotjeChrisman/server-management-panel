package sites

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the pointers of a domain: second names for it.

// Pointer is a second name of a domain, kept as the root service is told of it. As an alias
// the domain's site answers on the name and on "www." plus it; otherwise the two names answer
// with a permanent redirect to the domain.
type Pointer = rootapi.Pointer

func (service *Service) pointerRows() rowKind[Pointer] {
	return rowKind[Pointer]{
		list:   service.Pointers,
		name:   func(pointer Pointer) string { return pointer.Name },
		insert: insertPointer,
		remove: deletePointer,
	}
}

// Pointers lists the pointers of a domain by name.
func (service *Service) Pointers(ctx context.Context, domain string) ([]Pointer, error) {
	return read(ctx, service.database, scanPointer, "SELECT name, alias FROM pointers WHERE domain = ? ORDER BY name", domain)
}

// PointerCounts returns how many pointers each domain of an account has. A domain without
// pointers is not in it.
func (service *Service) PointerCounts(ctx context.Context, username string) (map[string]int, error) {
	const query = `SELECT pointers.domain, COUNT(*) FROM pointers
		JOIN domains ON domains.name = pointers.domain WHERE domains.username = ? GROUP BY pointers.domain`
	return service.counts(ctx, query, username)
}

// AddPointer gives a finished domain of an account a pointer, which gets a zone with the
// domain's records, and has the site written again and loaded, and then the domain's mail, which
// the pointer shares.
func (service *Service) AddPointer(ctx context.Context, owner accounts.Account, domain string, pointer Pointer, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		if err := service.checkNewPointer(ctx, domain, pointer.Name); err != nil {
			return siteChange{}, err
		}
		zones, err := service.zones.PointerAdded(ctx, domain, pointer.Name)
		if err != nil {
			return siteChange{}, err
		}
		return siteChange{
			write:       []statement{insertPointer(domain.Name, pointer)},
			undo:        []statement{deletePointer(domain.Name, pointer.Name)},
			zones:       zones,
			after:       mailSteps(service.mail.DomainChanged(domain)),
			afterFailed: " The pointer is added all the same.",
		}, nil
	})
}

// checkNewPointer says whether a domain can get a pointer of this name: the checks of a new
// domain, with the cap and the limits of pointers, and no redirect of the domain may lead the
// whole site to the name.
func (service *Service) checkNewPointer(ctx context.Context, domain Domain, name string) error {
	hosted, err := service.hosted(ctx)
	if err != nil {
		return err
	}
	if err := checkName(name, domain.Username, FieldPointer, hosted, service.settings.Current().Hostnames()); err != nil {
		return err
	}
	owner, found, err := service.accounts.Account(ctx, domain.Username)
	if err != nil {
		return err
	}
	if !found {
		return accounts.ErrNotAllowed
	}
	if err := service.checkNotAboveServerNames(owner, name, FieldPointer); err != nil {
		return err
	}
	if err := service.checkNoRedirectLeadsTo(ctx, domain.Name, FieldPointer, siterules.AnsweredNames(name, nil, nil)...); err != nil {
		return err
	}
	pointers, err := service.Pointers(ctx, domain.Name)
	if err != nil {
		return err
	}
	if len(pointers) >= siterules.MaxPointers {
		return refusedAt(FieldPointer, fmt.Sprintf("A domain has at most %d pointers.", siterules.MaxPointers))
	}
	return service.checkRoomForOwner(ctx, domain, countedPointers)
}

// DeletePointers handles "Delete selected" of Domain pointers: names are the ticked rows. Their
// zones go with them, and the domain's mail is written again without them.
func (service *Service) DeletePointers(ctx context.Context, owner accounts.Account, domain string, names []string, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		change, _, err := removal(ctx, service.pointerRows(), domain.Name, names)
		if err != nil {
			return siteChange{}, err
		}
		change.zones = service.zones.PointersRemoved(domain)
		change.after = mailSteps(service.mail.DomainChanged(domain))
		change.afterFailed = " The pointers are deleted all the same."
		return change, nil
	})
}
