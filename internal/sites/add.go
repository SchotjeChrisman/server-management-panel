package sites

import (
	"context"
	"errors"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// CheckFirst says whether an account that is about to be created can get this domain as its
// first: the name and the limits are checked as Add checks them, and nothing is written. owner
// is the account as it will be: its username, role, creator and limits.
func (service *Service) CheckFirst(ctx context.Context, owner accounts.Account, name string) error {
	return service.checkNew(ctx, owner, name)
}

// checkNew says whether an account can get one more domain of this name.
func (service *Service) checkNew(ctx context.Context, owner accounts.Account, name string) error {
	hosted, err := service.hosted(ctx)
	if err != nil {
		return err
	}
	if err := checkName(name, owner.Username, FieldDomain, hosted, service.settings.Current().Hostnames()); err != nil {
		return err
	}
	if err := service.checkNotAboveServerNames(owner, name, FieldDomain); err != nil {
		return err
	}
	return service.checkRoomFor(ctx, owner, countedDomains)
}

// Add gives an account one more domain and makes it a site: its folders, its PHP pool and its
// web server configuration, loaded, its zone on the name server, and its mail, where the
// account's own mailbox takes mail for it. Its PHP settings start as a copy of the defaults of PHP
// versions, without extra lines. The row is written first and marked not finished; the mark
// goes when the last step is done. When a step fails or the watcher stops the job, the domain
// stays not finished and can only be deleted; its site and pool are taken off the server again,
// and its folder stays, because it may hold files.
func (service *Service) Add(ctx context.Context, owner accounts.Account, name string, watcher steps.Watcher) error {
	return service.AddWithNameServers(ctx, owner, name, nil, watcher)
}

// AddWithNameServers is Add for the first domain of a new reseller whose package gives it name
// servers of its own: the domain's zone gets a pair on the two addresses, stored with the
// zone's rows. A domain that is refused, or never gets its row, leaves no pair behind.
func (service *Service) AddWithNameServers(ctx context.Context, owner accounts.Account, name string, nameServerAddresses []string, watcher steps.Watcher) error {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return err
	}
	defer end()

	// The account as it is now: the caller read it before the wait.
	owner, found, err := service.accounts.Account(ctx, owner.Username)
	if err != nil {
		return err
	}
	if !found {
		return accounts.ErrNotAllowed
	}
	if err := service.checkNew(ctx, owner, name); err != nil {
		return err
	}
	_, hasAddress, err := service.addresses.AddressOf(ctx, owner)
	if err != nil {
		return err
	}
	if !hasAddress {
		return refusedName("This account has no IP address yet, so it cannot have a domain.")
	}

	php, err := phpOfNewDomain(service.settings.Current())
	if err != nil {
		return err
	}
	domain := Domain{Name: name, Username: owner.Username, NotFinished: true, PHP: php, Certificate: rootapi.CertificateServer}
	writeSite, err := service.writeSite(ctx, domain)
	if err != nil {
		return err
	}
	if err := service.insert(ctx, domain); err != nil {
		return err
	}
	zones, err := service.zones.DomainAdded(ctx, domain, nameServerAddresses)
	if err != nil {
		return errors.Join(err, service.remove(ctx, name))
	}
	finish := func(ctx context.Context) error { return service.setNotFinished(ctx, name, false) }
	// The zone is loaded right after it is written, so that no zone file waits untested while
	// the other steps run.
	list := slices.Concat([]step{service.makeFolders(domain)}, zones.jobSteps(),
		[]step{service.writePool(domain, nil), service.reloadPHP(), writeSite, service.reloadWebServer()},
		mailSteps(service.mail.DomainChanged(domain)))
	return service.runOnNotFinished(ctx, watcher, domain, finish, list...)
}
