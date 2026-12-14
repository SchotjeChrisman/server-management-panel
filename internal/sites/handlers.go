package sites

import (
	"context"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the Apache handlers of a domain: what the web server does with the files of
// an extension before it sends them. A handler is cgi-script or server-parsed and nothing
// else: a free text could send a file to the PHP of another account.

// Handler is a handler and the extensions it takes, kept as the root service is told of it.
type Handler = rootapi.Handler

func (service *Service) handlerRows() rowKind[Handler] {
	return rowKind[Handler]{
		list:   service.Handlers,
		name:   func(handler Handler) string { return handler.Handler },
		insert: insertHandler,
		remove: deleteHandler,
	}
}

// Handlers lists the handlers of a domain by name. A domain has each handler once, so two at
// most.
func (service *Service) Handlers(ctx context.Context, domain string) ([]Handler, error) {
	return read(ctx, service.database, scanHandler, "SELECT handler, extensions FROM handlers WHERE domain = ? ORDER BY handler", domain)
}

// handlersToWrite returns the handlers the site of a domain is written with: the cgi-script
// row stays stored and is left out while the account's limits have no CGI.
func handlersToWrite(handlers []Handler, accountHasCGI bool) []Handler {
	if accountHasCGI {
		return handlers
	}
	return slices.DeleteFunc(slices.Clone(handlers), func(handler Handler) bool {
		return handler.Handler == siterules.HandlerCGIScript
	})
}

// HandlersFor lists the handlers an account can give extensions: cgi-script only when its
// limits have CGI.
func HandlersFor(owner accounts.Account) []string {
	if owner.Limits.CGI {
		return []string{siterules.HandlerCGIScript, siterules.HandlerServerParsed}
	}
	return []string{siterules.HandlerServerParsed}
}

// AddHandler gives a finished domain of an account a handler and has the site written again
// and loaded. typedExtensions is the form's field: the extensions without their period, a
// space between them.
func (service *Service) AddHandler(ctx context.Context, owner accounts.Account, domain, handler, typedExtensions string, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		row, err := service.newHandler(ctx, domain, handler, typedExtensions)
		if err != nil {
			return siteChange{}, err
		}
		return siteChange{
			write: []statement{insertHandler(domain.Name, row)},
			undo:  []statement{deleteHandler(domain.Name, row.Handler)},
		}, nil
	})
}

// newHandler checks what was typed for a new handler of a domain: the handler is one of the
// two, cgi-script only for an account whose limits have CGI, the extensions follow their rule
// and none is php, and the domain has neither the handler nor one of the extensions among its
// handlers yet.
func (service *Service) newHandler(ctx context.Context, domain Domain, handler, typedExtensions string) (Handler, error) {
	owner, found, err := service.accounts.Account(ctx, domain.Username)
	if err != nil {
		return Handler{}, err
	}
	if !found {
		return Handler{}, accounts.ErrNotAllowed
	}
	if err := siterules.CheckHandler(handler, owner.Limits.CGI); err != nil {
		return Handler{}, refusedAt(FieldHandler, err.Error())
	}
	extensions, err := siterules.ParseExtensions(typedExtensions)
	if err == nil {
		err = siterules.CheckHandlerExtensions(extensions)
	}
	if err != nil {
		return Handler{}, refusedAt(FieldExtensions, err.Error())
	}
	existing, err := service.Handlers(ctx, domain.Name)
	if err != nil {
		return Handler{}, err
	}
	taken := make([][]string, len(existing))
	for position, row := range existing {
		if row.Handler == handler {
			return Handler{}, refusedAt(FieldHandler, "This domain has this handler already. Delete it to give it other extensions.")
		}
		taken[position] = row.Extensions
	}
	if err := checkExtensionsAreFree(extensions, taken, "handler"); err != nil {
		return Handler{}, err
	}
	return Handler{Handler: handler, Extensions: extensions}, nil
}

// DeleteHandlers handles "Delete selected" of Apache handlers: handlers are the ticked rows.
func (service *Service) DeleteHandlers(ctx context.Context, owner accounts.Account, domain string, handlers []string, watcher steps.Watcher) error {
	return deleteRows(ctx, service, owner, domain, service.handlerRows(), handlers, watcher)
}
