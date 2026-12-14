package sites

import (
	"context"
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the redirects of a domain: a path of its site that sends the visitor on to
// another address.

// Redirect is a redirect of a domain, kept as the root service is told of it. Code is 301 for
// a permanent one and 302 for a temporary one.
type Redirect = rootapi.Redirect

func (service *Service) redirectRows() rowKind[Redirect] {
	return rowKind[Redirect]{
		list:   service.Redirects,
		name:   func(redirect Redirect) string { return redirect.Path },
		insert: insertRedirect,
		remove: deleteRedirect,
	}
}

// Redirects lists the redirects of a domain by path.
func (service *Service) Redirects(ctx context.Context, domain string) ([]Redirect, error) {
	const query = "SELECT path, destination, code FROM redirects WHERE domain = ? ORDER BY path"
	return read(ctx, service.database, scanRedirect, query, domain)
}

// AddRedirect gives a finished domain of an account a redirect and has the site written again
// and loaded.
func (service *Service) AddRedirect(ctx context.Context, owner accounts.Account, domain string, redirect Redirect, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		if err := service.checkNewRedirect(ctx, domain.Name, redirect); err != nil {
			return siteChange{}, err
		}
		return siteChange{
			write: []statement{insertRedirect(domain.Name, redirect)},
			undo:  []statement{deleteRedirect(domain.Name, redirect.Path)},
		}, nil
	})
}

// checkNewRedirect says whether a domain can get this redirect: each value follows its rule,
// the path has no redirect yet, the cap leaves room, and a redirect of the whole site does not
// lead to a name the domain answers on itself.
func (service *Service) checkNewRedirect(ctx context.Context, domain string, redirect Redirect) error {
	if err := siterules.CheckRedirectPath(redirect.Path); err != nil {
		return refusedAt(FieldPath, err.Error())
	}
	if err := siterules.CheckRedirectDestination(redirect.Destination, redirect.Path); err != nil {
		return refusedAt(FieldDestination, err.Error())
	}
	if err := siterules.CheckRedirectCode(redirect.Code); err != nil {
		return refusedAt(FieldCode, err.Error())
	}
	redirects, err := service.Redirects(ctx, domain)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(redirects, func(existing Redirect) bool { return existing.Path == redirect.Path }) {
		return refusedAt(FieldPath, "This path has a redirect already.")
	}
	if len(redirects) >= siterules.MaxRedirects {
		return refusedAt(FieldPath, fmt.Sprintf("A domain has at most %d redirects.", siterules.MaxRedirects))
	}
	answered, err := service.answeredBy(ctx, domain)
	if err != nil {
		return err
	}
	if siterules.RedirectLoops(redirect.Path, redirect.Destination, answered) {
		return refusedAt(FieldDestination, "This redirect would send the whole site to itself and never end.")
	}
	return nil
}

// answeredBy returns every name the site file of a domain answers on.
func (service *Service) answeredBy(ctx context.Context, domain string) ([]string, error) {
	pointers, err := service.Pointers(ctx, domain)
	if err != nil {
		return nil, err
	}
	labels, err := service.Subdomains(ctx, domain)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(pointers))
	for position, pointer := range pointers {
		names[position] = pointer.Name
	}
	return siterules.AnsweredNames(domain, names, labels), nil
}

// checkNoRedirectLeadsTo refuses new names of a domain's site, a pointer or a subdomain, when
// a redirect of the whole site leads to one of them: the root service takes no site whose
// redirect leads to a name of its own.
func (service *Service) checkNoRedirectLeadsTo(ctx context.Context, domain, field string, names ...string) error {
	redirects, err := service.Redirects(ctx, domain)
	if err != nil {
		return err
	}
	for _, redirect := range redirects {
		if siterules.RedirectLoops(redirect.Path, redirect.Destination, names) {
			return refusedAt(field, "A redirect sends the whole site of this domain to this name. Delete that redirect first.")
		}
	}
	return nil
}

// DeleteRedirects handles "Delete selected" of Site redirection: paths are the ticked rows.
func (service *Service) DeleteRedirects(ctx context.Context, owner accounts.Account, domain string, paths []string, watcher steps.Watcher) error {
	return deleteRows(ctx, service, owner, domain, service.redirectRows(), paths, watcher)
}
