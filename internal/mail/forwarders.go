package mail

import (
	"context"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what Forwarders (118) lists, what Create new forwarder and Modify forwarder
// (119) do, and its delete. Each job stores the rows and then writes the domain's mail; when that
// is not written the rows are put back as they were.

// Forwarder is a forwarder as Forwarders lists it.
type Forwarder struct {
	Name    string
	Address string
	// Destination is mailrules.DestinationFail, mailrules.DestinationBlackhole or addresses with
	// commas between them.
	Destination string
}

func forwarderOf(domain string, row forwarderRow) Forwarder {
	return Forwarder{Name: row.name, Address: mailrules.SignInName(row.name, domain), Destination: row.destination}
}

// Forwarders lists the forwarders of a domain by name.
func (service *Service) Forwarders(ctx context.Context, domain sites.Domain) ([]Forwarder, error) {
	rows, err := service.forwardersOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	listed := make([]Forwarder, len(rows))
	for position, row := range rows {
		listed[position] = forwarderOf(domain.Name, row)
	}
	return listed, nil
}

// Forwarder returns a forwarder of a domain by its name, for its page. A name that is not one is
// refused like a domain of another account.
func (service *Service) Forwarder(ctx context.Context, domain sites.Domain, name string) (Forwarder, error) {
	row, err := service.forwarderNamed(ctx, domain.Name, name)
	if err != nil {
		return Forwarder{}, err
	}
	return forwarderOf(domain.Name, row), nil
}

func (service *Service) forwarderNamed(ctx context.Context, domain, name string) (forwarderRow, error) {
	rows, err := service.forwardersOf(ctx, domain)
	if err != nil {
		return forwarderRow{}, err
	}
	position := slices.IndexFunc(rows, func(row forwarderRow) bool { return row.name == name })
	if position < 0 {
		return forwarderRow{}, accounts.ErrNotAllowed
	}
	return rows[position], nil
}

// TypedForwarder is a forwarder as the form of Create new forwarder or Modify forwarder carries
// it. Modify takes no name.
type TypedForwarder struct {
	Name        string
	Destination string
}

// CreateForwarder adds a forwarder to a finished domain of the account and returns its address.
// Its name is free among the domain's mailboxes and forwarders and is not the username.
func (service *Service) CreateForwarder(ctx context.Context, owner accounts.Account, domain sites.Domain, typed TypedForwarder, watcher steps.Watcher) (string, error) {
	if err := service.checkHasHostname(); err != nil {
		return "", err
	}
	name, err := mailrules.TypedName(typed.Name)
	if err != nil {
		return "", refusedAt(FieldName, err)
	}
	if err := mailrules.CheckMailboxOrForwarderName(name, owner.Username); err != nil {
		return "", refusedAt(FieldName, err)
	}
	destination, err := mailrules.TypedDestination(typed.Destination)
	if err != nil {
		return "", refusedAt(FieldDestination, err)
	}
	address := mailrules.SignInName(name, domain.Name)
	return address, service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		if err := service.checkNameIsFree(ctx, domain.Name, name); err != nil {
			return err
		}
		if err := service.checkRoomFor(ctx, owner, domain.Name, forwardersCounted); err != nil {
			return err
		}
		created := forwarderRow{name: name, destination: destination}
		return service.writeChange(ctx, watcher, address, current,
			[]statement{insertForwarder(domain.Name, created)}, []statement{deleteForwarder(domain.Name, name)})
	})
}

// ChangeForwarder gives a forwarder of a finished domain the typed destination.
func (service *Service) ChangeForwarder(ctx context.Context, domain sites.Domain, name string, typed TypedForwarder, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	destination, err := mailrules.TypedDestination(typed.Destination)
	if err != nil {
		return refusedAt(FieldDestination, err)
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		before, err := service.forwarderNamed(ctx, domain.Name, name)
		if err != nil {
			return err
		}
		after := forwarderRow{name: name, destination: destination}
		return service.writeChange(ctx, watcher, mailrules.SignInName(name, domain.Name), current,
			[]statement{setForwarder(domain.Name, after)}, []statement{setForwarder(domain.Name, before)})
	})
}

// DeleteForwarders deletes ticked forwarders of a finished domain, each named by its name and
// each once. A name that is not one of the domain's forwarders, or that the catch-all sends to,
// refuses the whole request before anything changes.
func (service *Service) DeleteForwarders(ctx context.Context, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		rows, err := service.forwardersOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		going, err := named(ticked, rows, func(row forwarderRow) string { return row.name })
		if err != nil {
			return err
		}
		var names []string
		var removal, putBack []statement
		for _, row := range going {
			names = append(names, row.name)
			removal = append(removal, deleteForwarder(domain.Name, row.name))
			putBack = append(putBack, insertForwarder(domain.Name, row))
		}
		if err := service.checkNotNamedByCatchAll(ctx, current, names); err != nil {
			return err
		}
		return service.writeChange(ctx, watcher, domain.Name, current, removal, putBack)
	})
}
