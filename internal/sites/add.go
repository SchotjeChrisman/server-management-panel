package sites

import (
	"context"

	"serverpanel/internal/accounts"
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
	return service.checkRoomFor(ctx, owner, countedDomains)
}

// Add gives an account one more domain and makes it a site: its folders, its PHP pool and its
// web server configuration, loaded. Its PHP settings start as a copy of the defaults of PHP
// versions, without extra lines. The row is written first and marked not finished; the mark
// goes when the last step is done. When a step fails or the watcher stops the job, the domain
// stays not finished and can only be deleted; its site and pool are taken off the server again,
// and its folder stays, because it may hold files.
func (service *Service) Add(ctx context.Context, owner accounts.Account, name string, watcher steps.Watcher) error {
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
	domain := Domain{Name: name, Username: owner.Username, NotFinished: true, PHP: php}
	writeSite, err := service.writeSite(ctx, domain)
	if err != nil {
		return err
	}
	if err := service.insert(ctx, domain); err != nil {
		return err
	}
	finish := func(ctx context.Context) error { return service.setNotFinished(ctx, name, false) }
	return service.runOnNotFinished(ctx, watcher, domain, finish,
		service.makeFolders(domain), service.writePool(domain, nil), service.reloadPHP(), writeSite, service.reloadWebServer())
}
