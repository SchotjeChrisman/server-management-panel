package sites

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the subdomains of a domain. A subdomain is a site of its own on
// <label>.<domain>, served from the folder of that label in the domain's public_html.

func (service *Service) subdomainRows() rowKind[string] {
	return rowKind[string]{
		list:   service.Subdomains,
		name:   func(label string) string { return label },
		insert: insertSubdomain,
		remove: deleteSubdomain,
	}
}

// SubdomainName is the name the site of a subdomain answers on.
func SubdomainName(label, domain string) string {
	return siterules.SubdomainSiteName(label, domain)
}

// Subdomains lists the labels of a domain's subdomains by name.
func (service *Service) Subdomains(ctx context.Context, domain string) ([]string, error) {
	return read(ctx, service.database, scanText, "SELECT label FROM subdomains WHERE domain = ? ORDER BY label", domain)
}

// SubdomainCounts returns how many subdomains each domain of an account has. A domain without
// subdomains is not in it.
func (service *Service) SubdomainCounts(ctx context.Context, username string) (map[string]int, error) {
	const query = `SELECT subdomains.domain, COUNT(*) FROM subdomains
		JOIN domains ON domains.name = subdomains.domain WHERE domains.username = ? GROUP BY subdomains.domain`
	return service.counts(ctx, query, username)
}

// CreateSubdomain gives a finished domain of an account a subdomain: its folder is made as the
// account, where one that is there already is used, its zone gets the subdomain's record, and
// the site is written again and loaded. notice says when the zone kept a record it had under
// the label.
func (service *Service) CreateSubdomain(ctx context.Context, owner accounts.Account, domain, label string, watcher steps.Watcher) (notice string, err error) {
	return service.changeSiteWithNotice(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		if err := service.checkNewSubdomain(ctx, domain, label); err != nil {
			return siteChange{}, err
		}
		zones, err := service.zones.SubdomainAdded(ctx, domain, label)
		if err != nil {
			return siteChange{}, err
		}
		return siteChange{
			write:  []statement{insertSubdomain(domain.Name, label)},
			undo:   []statement{deleteSubdomain(domain.Name, label)},
			zones:  zones,
			before: []step{service.makeSubdomainFolder(domain, label)},
		}, nil
	})
}

// checkNewSubdomain says whether a domain can get a subdomain of this label: the label follows
// its rule, no site and not the panel answers on its name, no redirect of the domain leads the
// whole site there, and the cap and the limits leave room.
func (service *Service) checkNewSubdomain(ctx context.Context, domain Domain, label string) error {
	if err := siterules.CheckSubdomainLabel(label); err != nil {
		return refusedAt(FieldSubdomain, err.Error())
	}
	siteName := SubdomainName(label, domain.Name)
	if err := service.checkFree(ctx, FieldSubdomain, siteName); err != nil {
		return err
	}
	if err := service.checkNoRedirectLeadsTo(ctx, domain.Name, FieldSubdomain, siteName); err != nil {
		return err
	}
	labels, err := service.Subdomains(ctx, domain.Name)
	if err != nil {
		return err
	}
	if len(labels) >= siterules.MaxSubdomains {
		return refusedAt(FieldSubdomain, fmt.Sprintf("A domain has at most %d subdomains.", siterules.MaxSubdomains))
	}
	return service.checkRoomForOwner(ctx, domain, countedSubdomains)
}

// checkFree says whether a name is one that neither a site nor the panel answers on.
func (service *Service) checkFree(ctx context.Context, field, name string) error {
	hosted, err := service.hosted(ctx)
	if err != nil {
		return err
	}
	if hosted.answered[name] || service.isPanelName(name) {
		return refusedAt(field, "A site answers on "+name+" already.")
	}
	return nil
}

// checkRoomForOwner is checkRoomFor for the account of a domain as it stands now.
func (service *Service) checkRoomForOwner(ctx context.Context, domain Domain, what counted) error {
	owner, found, err := service.accounts.Account(ctx, domain.Username)
	if err != nil {
		return err
	}
	if !found {
		return accounts.ErrNotAllowed
	}
	return service.checkRoomFor(ctx, owner, what)
}

// DeleteSubdomains handles "Delete selected" of Subdomains: labels are the ticked rows. The
// subdomains leave the site and the zone. With removesContents their folders go too, with
// everything in them; without it a folder stays and is still reachable as a folder of the
// domain. notice says when the zone kept a record of a subdomain.
func (service *Service) DeleteSubdomains(ctx context.Context, owner accounts.Account, domain string, labels []string, removesContents bool, watcher steps.Watcher) (notice string, err error) {
	return service.changeSiteWithNotice(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		change, removed, err := removal(ctx, service.subdomainRows(), domain.Name, labels)
		if err != nil {
			return siteChange{}, err
		}
		if change.zones, err = service.zones.SubdomainsRemoved(ctx, domain, removed); err != nil {
			return siteChange{}, err
		}
		if !removesContents {
			return change, nil
		}
		for _, label := range removed {
			change.after = append(change.after, service.removeSubdomainFolder(domain, label))
		}
		change.afterFailed = " The subdomains are deleted, but not every folder is removed."
		return change, nil
	})
}

func subdomainFields(domain Domain, label string) rootapi.SubdomainFields {
	return rootapi.SubdomainFields{Username: domain.Username, Domain: domain.Name, Label: label}
}

func (service *Service) makeSubdomainFolder(domain Domain, label string) step {
	return operation("Create folder "+subdomainFolderOf(domain, label), func(ctx context.Context) ([]string, error) {
		return service.rootService.MakeSubdomainFolder(ctx, subdomainFields(domain, label))
	})
}

func (service *Service) removeSubdomainFolder(domain Domain, label string) step {
	return operation("Remove folder "+subdomainFolderOf(domain, label), func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveSubdomainFolder(ctx, subdomainFields(domain, label))
	})
}

// subdomainFolderOf is the folder of a subdomain's site, as a step names it.
func subdomainFolderOf(domain Domain, label string) string {
	return folderOf(domain) + "/public_html/" + label
}
