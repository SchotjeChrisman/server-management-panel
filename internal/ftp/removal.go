package ftp

import (
	"context"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what goes when a domain or an account is deleted. The lines go first and the
// rows once the root service has removed them, so the two stay one for one when a delete stops
// halfway. When the domain had anonymous FTP the FTP server is written without it at once.

// DomainRemoving is for sites, inside the delete of a domain that is marked not finished: it
// returns the steps that remove the domain's FTP accounts, the anonymous one included, and then,
// when the domain had anonymous FTP, write the FTP server, which leaves a domain that is not
// finished out. They run first, while the domain's record is still there for the root service
// to check. The row of the anonymous FTP goes with the domain's row.
func (service *Service) DomainRemoving(ctx context.Context, domain sites.Domain) ([]steps.Step, error) {
	setting, err := service.anonymousOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	list := []steps.Step{service.removeAllOfDomain(domain)}
	if setting.isOn {
		list = append(list, service.writeServer())
	}
	return list, nil
}

func (service *Service) removeAllOfDomain(domain sites.Domain) steps.Step {
	fields := rootapi.DomainFields{Username: domain.Username, Domain: domain.Name}
	return steps.Step{Phrase: "Remove FTP accounts of " + domain.Name, Run: func(ctx context.Context) ([]string, error) {
		output, err := service.rootService.RemoveAllFTP(ctx, fields)
		if err != nil {
			return output, err
		}
		return output, service.removeRowsOfDomain(ctx, domain.Name)
	}}
}

// RemoveAllOf takes every FTP account of an account off the server before the account is
// deleted, as one job nobody watches: every line of the account goes, then the rows of its
// domains, and when one of its domains had anonymous FTP the FTP server is written without it.
// The root service refuses to delete a system user while a line of it is left, since a new
// account of that name would otherwise be opened with the old password.
func (service *Service) RemoveAllOf(ctx context.Context, username string) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		hasAnonymous, err := service.hasAnonymous(ctx, username)
		if err != nil {
			return err
		}
		list := []steps.Step{service.removeAllOfAccount(username)}
		if hasAnonymous {
			list = append(list, service.writeServer())
		}
		return sites.RunSteps(ctx, nil, "", list...)
	})
}

func (service *Service) removeAllOfAccount(username string) steps.Step {
	fields := rootapi.DomainFields{Username: username}
	return steps.Step{Phrase: "Remove FTP accounts of " + username, Run: func(ctx context.Context) ([]string, error) {
		output, err := service.rootService.RemoveAllFTP(ctx, fields)
		if err != nil {
			return output, err
		}
		return output, service.removeRowsOfAccount(ctx, username)
	}}
}
