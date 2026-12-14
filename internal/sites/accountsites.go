package sites

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
)

// This file holds the two things the account service has done for an account. The account
// service does not know this package: the program hands it these two methods.

// RemoveSitesOf takes every domain of an account off the server before the account is deleted:
// the mail leaves the mail servers, the web server configuration, the PHP pools, the root
// service's records and the logs go, both services are reloaded, the zones leave the name
// server, the certificates and keys go, and then the rows. The folders go with the home folder, which the account's system
// user takes along.
func (service *Service) RemoveSitesOf(ctx context.Context, username string) error {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return err
	}
	defer end()

	domains, err := service.Of(ctx, username)
	if err != nil || len(domains) == 0 {
		return err
	}
	var list []step
	for _, domain := range domains {
		list = append(list, mailSteps(service.mail.DomainRemoving(domain))...)
	}
	for _, domain := range domains {
		list = append(list, service.removeSite(domain))
	}
	list = append(list, service.reloadPHP(), service.reloadWebServer())
	list = append(list, service.zones.DomainsRemoved(domains).jobSteps()...)
	for _, domain := range domains {
		list = append(list, service.removeCertificates(domain))
	}
	finish := func(ctx context.Context) error { return service.removeAllOf(ctx, username) }
	return run(ctx, nil, "", finish, list...)
}

// WriteSitesOf writes the sites of an account again after it was suspended or unsuspended or
// its limits changed, and those of the users that are kept out with it, and has the web server
// load them.
func (service *Service) WriteSitesOf(ctx context.Context, username string) error {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return err
	}
	defer end()

	account, found, err := service.accounts.Account(ctx, username)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("there is no account %s whose sites could be written", username)
	}
	users, err := service.accounts.UsersOf(ctx, username)
	if err != nil {
		return err
	}
	var list []step
	for _, owner := range append([]accounts.Account{account}, users...) {
		written, err := service.writeSitesOf(ctx, owner.Username)
		if err != nil {
			return err
		}
		list = append(list, written...)
	}
	if len(list) == 0 {
		return nil
	}
	return run(ctx, nil, "", nil, append(list, service.reloadWebServer())...)
}

// writeSitesOf returns the steps that write the site of every finished domain of one account.
func (service *Service) writeSitesOf(ctx context.Context, username string) ([]step, error) {
	domains, err := service.Of(ctx, username)
	if err != nil {
		return nil, err
	}
	var list []step
	for _, domain := range domains {
		if domain.NotFinished {
			continue
		}
		writeSite, err := service.writeSite(ctx, domain)
		if err != nil {
			return nil, err
		}
		list = append(list, writeSite)
	}
	return list, nil
}
