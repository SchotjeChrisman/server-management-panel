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

// The row that sends the whole site from http to https is this path with this destination, both
// exactly, and is kept in the domain's own row. Neither text passes the rule of a path or of a
// destination, so either one beside anything else is refused there.
const (
	HTTPSRedirectPath        = "http://*"
	HTTPSRedirectDestination = "https://*"
)

// IsHTTPSRedirect says whether a redirect is the row that sends the whole site to https.
func IsHTTPSRedirect(redirect Redirect) bool {
	return redirect.Path == HTTPSRedirectPath && redirect.Destination == HTTPSRedirectDestination
}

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
		if IsHTTPSRedirect(redirect) {
			return service.httpsRedirectAddition(ctx, owner, domain, redirect.Code)
		}
		if err := service.checkNewRedirect(ctx, domain, redirect); err != nil {
			return siteChange{}, err
		}
		return siteChange{
			write: []statement{insertRedirect(domain.Name, redirect)},
			undo:  []statement{deleteRedirect(domain.Name, redirect.Path)},
		}, nil
	})
}

// httpsRedirectAddition is the change that gives a domain the row that sends its whole site to
// https. It is refused while the domain is not served on port 443, and while it serves the
// server's certificate, which is for another name: every visitor would land on a warning.
func (service *Service) httpsRedirectAddition(ctx context.Context, owner accounts.Account, domain Domain, code int) (siteChange, error) {
	if err := siterules.CheckRedirectCode(code); err != nil {
		return siteChange{}, refusedAt(FieldCode, err.Error())
	}
	if domain.HTTPSRedirect != 0 {
		return siteChange{}, refusedAt(FieldPath, pathHasRedirect)
	}
	if err := service.checkRoomForRedirect(ctx, domain); err != nil {
		return siteChange{}, err
	}
	if !owner.Limits.SSL {
		return siteChange{}, refusedAt(FieldPath, "This account has no SSL.")
	}
	if domain.Certificate != rootapi.CertificateOwn {
		return siteChange{}, refusedAt(FieldPath, "Choose a certificate for this domain first.")
	}
	return siteChange{
		write: []statement{setHTTPSRedirect(domain.Name, code)},
		undo:  []statement{setHTTPSRedirect(domain.Name, 0)},
	}, nil
}

const pathHasRedirect = "This path has a redirect already."

// checkRoomForRedirect refuses a redirect once the domain has as many as the cap allows, the row
// to https counted among them.
func (service *Service) checkRoomForRedirect(ctx context.Context, domain Domain) error {
	redirects, err := service.Redirects(ctx, domain.Name)
	if err != nil {
		return err
	}
	count := len(redirects)
	if domain.HTTPSRedirect != 0 {
		count++
	}
	if count >= siterules.MaxRedirects {
		return refusedAt(FieldPath, fmt.Sprintf("A domain has at most %d redirects.", siterules.MaxRedirects))
	}
	return nil
}

// checkNewRedirect says whether a domain can get this redirect: each value follows its rule,
// the path has no redirect yet, the cap leaves room, and a redirect of the whole site does not
// lead to a name the domain answers on itself.
func (service *Service) checkNewRedirect(ctx context.Context, domain Domain, redirect Redirect) error {
	if err := siterules.CheckRedirectPath(redirect.Path); err != nil {
		return refusedAt(FieldPath, err.Error())
	}
	if err := siterules.CheckRedirectDestination(redirect.Destination, redirect.Path); err != nil {
		return refusedAt(FieldDestination, err.Error())
	}
	if err := siterules.CheckRedirectCode(redirect.Code); err != nil {
		return refusedAt(FieldCode, err.Error())
	}
	redirects, err := service.Redirects(ctx, domain.Name)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(redirects, func(existing Redirect) bool { return existing.Path == redirect.Path }) {
		return refusedAt(FieldPath, pathHasRedirect)
	}
	if err := service.checkRoomForRedirect(ctx, domain); err != nil {
		return err
	}
	answered, err := service.answeredBy(ctx, domain.Name)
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

// DeleteRedirects handles "Delete selected" of Site redirection: paths are the ticked rows, the
// row to https among them by its path.
func (service *Service) DeleteRedirects(ctx context.Context, owner accounts.Account, domain string, paths []string, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		isHTTPSTicked := slices.Contains(paths, HTTPSRedirectPath)
		if isHTTPSTicked && domain.HTTPSRedirect == 0 {
			return siteChange{}, accounts.ErrNotAllowed
		}
		otherPaths := slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return path == HTTPSRedirectPath })
		change, _, err := removal(ctx, service.redirectRows(), domain.Name, otherPaths)
		if err != nil || !isHTTPSTicked {
			return change, err
		}
		change.write = append(change.write, setHTTPSRedirect(domain.Name, 0))
		change.undo = append(change.undo, setHTTPSRedirect(domain.Name, domain.HTTPSRedirect))
		return change, nil
	})
}
