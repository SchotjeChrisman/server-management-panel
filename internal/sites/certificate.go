package sites

import (
	"context"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds what the certificates ask of the domains. Package certificates keeps the pairs
// and their rows; this package keeps which pair a domain's site names, and writes the site.

// Finished returns a finished domain of an account as it stands now. A domain that is not the
// account's is not allowed, and one that is not finished is refused for the page.
func (service *Service) Finished(ctx context.Context, owner accounts.Account, name string) (Domain, error) {
	return service.finished(ctx, owner, name)
}

// NamesOf returns the names the domain's site answers on: the domain and its "www." name, each
// pointer with its "www." name, and each subdomain.
func (service *Service) NamesOf(ctx context.Context, domain Domain) ([]string, error) {
	pointers, err := service.Pointers(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	labels, err := service.Subdomains(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	pointerNames := make([]string, len(pointers))
	for position, pointer := range pointers {
		pointerNames[position] = pointer.Name
	}
	return siterules.AnsweredNames(domain.Name, pointerNames, labels), nil
}

// ChangePair runs the job of a change of the pair a domain serves, inside a job RunAlone runs:
// first the steps before, which store or remove a pair; then, when the site is to name the other
// pair or sends names to https, the site written for certificate (rootapi.CertificateServer or
// rootapi.CertificateOwn), since the names the new pair covers decide which names go there; then
// the reload; then the steps after. The domain's row names the other pair from the moment the web
// server has loaded the site, so it says at every moment what the loaded site names. A step
// before that the root service refuses keeps its own reason, which the caller sorts.
func (service *Service) ChangePair(ctx context.Context, watcher steps.Watcher, domain Domain, certificate string, before, after []steps.Step) error {
	list := withRefusal(before, "")
	reload := service.reloadWebServer()
	isOtherPair := certificate != domain.Certificate
	if isOtherPair || domain.HTTPSRedirect != 0 {
		served := domain
		served.Certificate = certificate
		writeSite, err := service.writeSite(ctx, served)
		if err != nil {
			return err
		}
		list = append(list, writeSite)
	}
	if isOtherPair {
		reload = settingCertificate(reload, func(ctx context.Context) error { return service.setCertificate(ctx, domain.Name, certificate) })
	}
	list = append(list, reload)
	return run(ctx, watcher, domain.Name, nil, append(list, withRefusal(after, "")...)...)
}

// ServeOwnPairAfter runs a job whose steps before store a domain's own pair without holding the
// server, such as a request to Let's Encrypt, which can take minutes: they run first, and only
// then does the job wait for the server as every job does. The domain's site, as it stands at
// that moment, is then written to name its own pair and the web server reloaded; the domain's row
// names its own pair once the web server has loaded the site. The watcher sees one job.
func (service *Service) ServeOwnPairAfter(ctx context.Context, watcher steps.Watcher, owner accounts.Account, name string, before []steps.Step) error {
	var end func()
	defer func() {
		if end != nil {
			end()
		}
	}()
	write := operation("Write web server configuration of "+name, func(ctx context.Context) ([]string, error) {
		held, release, err := service.begin(ctx)
		if err != nil {
			return nil, err
		}
		end = release
		domain, err := service.finished(held, owner, name)
		if err != nil {
			return nil, err
		}
		domain.Certificate = rootapi.CertificateOwn
		fields, err := service.siteFields(held, domain)
		if err != nil {
			return nil, err
		}
		return service.rootService.WriteSite(held, fields)
	})
	reload := settingCertificate(service.reloadWebServer(), func(ctx context.Context) error {
		return service.setCertificate(ctx, name, rootapi.CertificateOwn)
	})
	return run(ctx, watcher, name, nil, append(withRefusal(before, ""), write, reload)...)
}

// settingCertificate returns the reload that also writes the pair the site names once the web
// server has loaded it. The step fails when that cannot be written.
func settingCertificate(reload step, set func(ctx context.Context) error) step {
	load := reload.Run
	reload.Run = func(ctx context.Context) ([]string, error) {
		output, err := load(ctx)
		if err != nil {
			return output, err
		}
		return output, set(ctx)
	}
	return reload
}

// HTTPSOwner returns an account whose sites are served on port 443 and not as suspended: it has
// the SSL limit and is not kept out of the panel. isServed is false for any other account.
func (service *Service) HTTPSOwner(ctx context.Context, username string) (owner accounts.Account, isServed bool, err error) {
	owner, found, err := service.accounts.Account(ctx, username)
	if err != nil || !found || !owner.Limits.SSL {
		return accounts.Account{}, false, err
	}
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return accounts.Account{}, false, err
	}
	return owner, !accounts.KeptOut(owner, creator), nil
}

// ForgetOwnPair has the domain's row name the server's pair, for a domain whose own pair is gone
// from the store. Call it before the sites are brought in step, which writes the site from it.
func (service *Service) ForgetOwnPair(ctx context.Context, name string) error {
	return service.setCertificate(ctx, name, rootapi.CertificateServer)
}

// removeCertificates is the last step of deleting a domain: what the root service keeps of it in
// the store goes, its waiting request included.
func (service *Service) removeCertificates(domain Domain) step {
	fields := rootapi.RemoveCertificateFields{Username: domain.Username, Domain: domain.Name, WithRequest: true}
	return operation("Remove certificates of "+domain.Name, func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveCertificate(ctx, fields)
	})
}
