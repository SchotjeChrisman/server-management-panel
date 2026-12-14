package sites

import (
	"context"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the error pages of a domain: what its site shows for 401, 403, 404 and 500.
// A page of the account's own is the file <code>.shtml in the site's folder; the site shows it
// when it is there and the web server's page otherwise. So the panel stores nothing about
// them, a file put there in any other way counts the same, and nothing is written to the web
// server's configuration or loaded when one is saved. The root service reads and writes the
// files as the account.

// ErrorPage is the page of the account's own for one code, as the root service found it.
type ErrorPage = rootapi.ErrorPage

// OwnErrorPages returns the codes for which a domain's site shows a page of the account's own,
// in rising order.
func (service *Service) OwnErrorPages(ctx context.Context, domain Domain) ([]int, error) {
	pages, err := service.rootService.ReadErrorPages(ctx, domainFields(domain))
	if err != nil {
		return nil, failedToAsk("read the error pages of "+domain.Name, err)
	}
	return pages.Codes, nil
}

// ErrorPage returns the page of the account's own for one code: its text, or that a file is
// there which was not made on the page.
func (service *Service) ErrorPage(ctx context.Context, domain Domain, code int) (ErrorPage, error) {
	page, err := service.rootService.ReadErrorPage(ctx, errorPageFields(domain, code))
	if err != nil {
		return ErrorPage{}, failedToAsk("read "+errorPageOf(domain, code), err)
	}
	return page, nil
}

// SaveErrorPage handles Save of an error page of a finished domain of an account. typed is the
// form's field: a browser's line ends are stored as line feeds. Whatever file was there is
// replaced.
func (service *Service) SaveErrorPage(ctx context.Context, owner accounts.Account, domain string, code int, typed string, watcher steps.Watcher) error {
	ctx, onDomain, end, err := service.beginOn(ctx, owner, domain)
	if err != nil {
		return err
	}
	defer end()

	if err := checkErrorPageCode(code); err != nil {
		return err
	}
	text, err := siterules.ErrorPageTextFromForm(typed)
	if err != nil {
		return refusedAt(FieldErrorPageText, err.Error())
	}
	write := operation("Write "+errorPageOf(onDomain, code), func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteErrorPage(ctx, rootapi.ErrorPageTextFields{Username: onDomain.Username, Domain: onDomain.Name, Code: code, Text: text})
	})
	return run(ctx, watcher, onDomain.Name, nil, write)
}

// ResetErrorPage handles "Use the server's page again": the file of the account's own goes, so
// the site shows the web server's page for that code. A file that is not there is fine.
func (service *Service) ResetErrorPage(ctx context.Context, owner accounts.Account, domain string, code int, watcher steps.Watcher) error {
	ctx, onDomain, end, err := service.beginOn(ctx, owner, domain)
	if err != nil {
		return err
	}
	defer end()

	if err := checkErrorPageCode(code); err != nil {
		return err
	}
	remove := operation("Remove "+errorPageOf(onDomain, code), func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveErrorPage(ctx, errorPageFields(onDomain, code))
	})
	return run(ctx, watcher, onDomain.Name, nil, remove)
}

func checkErrorPageCode(code int) error {
	if err := siterules.CheckErrorPageCode(code); err != nil {
		return &accounts.FieldError{Message: err.Error()}
	}
	return nil
}

func errorPageFields(domain Domain, code int) rootapi.ErrorPageFields {
	return rootapi.ErrorPageFields{Username: domain.Username, Domain: domain.Name, Code: code}
}

// errorPageOf names an error page of a domain as a step and the server's log name it:
// "error page 404 of example.org".
func errorPageOf(domain Domain, code int) string {
	return "error page " + strconv.Itoa(code) + " of " + domain.Name
}
