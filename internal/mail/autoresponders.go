package mail

import (
	"context"
	"errors"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what Autoresponders (120) lists, what Create new autoresponder and Modify
// autoresponder (121) do, and its delete. Each job stores the row, has the root service write the
// text and then the domain's mail; when a step is refused or fails the rows are put back.

var errAutoresponderTaken = &accounts.FieldError{Field: FieldName, Message: "This domain has an autoresponder of that name already."}

// Autoresponder is an autoresponder as Autoresponders lists it and its page shows it.
type Autoresponder struct {
	Name    string
	Address string
	Text    string
	// CC is the address that gets a copy of every reply; empty: none.
	CC string
}

func autoresponderOf(domain string, row autoresponderRow) Autoresponder {
	return Autoresponder{Name: row.name, Address: mailrules.SignInName(row.name, domain), Text: row.text, CC: row.cc}
}

// Autoresponders lists the autoresponders of a domain by name.
func (service *Service) Autoresponders(ctx context.Context, domain sites.Domain) ([]Autoresponder, error) {
	rows, err := service.autorespondersOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	listed := make([]Autoresponder, len(rows))
	for position, row := range rows {
		listed[position] = autoresponderOf(domain.Name, row)
	}
	return listed, nil
}

// Autoresponder returns an autoresponder of a domain by its name, for its page. A name that is
// not one is refused like a domain of another account.
func (service *Service) Autoresponder(ctx context.Context, domain sites.Domain, name string) (Autoresponder, error) {
	row, err := service.autoresponderNamed(ctx, domain.Name, name)
	if err != nil {
		return Autoresponder{}, err
	}
	return autoresponderOf(domain.Name, row), nil
}

func (service *Service) autoresponderNamed(ctx context.Context, domain, name string) (autoresponderRow, error) {
	rows, err := service.autorespondersOf(ctx, domain)
	if err != nil {
		return autoresponderRow{}, err
	}
	position := slices.IndexFunc(rows, func(row autoresponderRow) bool { return row.name == name })
	if position < 0 {
		return autoresponderRow{}, accounts.ErrNotAllowed
	}
	return rows[position], nil
}

// TypedAutoresponder is an autoresponder as the form of Create new autoresponder or Modify
// autoresponder carries it. Modify takes no name. The CC counts only while HasCC is ticked.
type TypedAutoresponder struct {
	Name  string
	Text  string
	HasCC bool
	CC    string
}

// typedReply checks the text and the CC of a typed autoresponder and returns its row, without a
// name.
func typedReply(typed TypedAutoresponder) (autoresponderRow, error) {
	text, err := mailrules.CheckReplyText(typed.Text)
	if err != nil {
		return autoresponderRow{}, refusedAt(FieldText, err)
	}
	if !typed.HasCC {
		return autoresponderRow{text: text}, nil
	}
	cc, err := mailrules.TypedOutsideAddress(typed.CC)
	if err != nil {
		return autoresponderRow{}, refusedAt(FieldCC, err)
	}
	return autoresponderRow{text: text, cc: cc}, nil
}

// CreateAutoresponder adds an autoresponder to a finished domain of the account and returns its
// address. Its name may be a mailbox's, a forwarder's or the username, but not another
// autoresponder's.
func (service *Service) CreateAutoresponder(ctx context.Context, owner accounts.Account, domain sites.Domain, typed TypedAutoresponder, watcher steps.Watcher) (string, error) {
	if err := service.checkHasHostname(); err != nil {
		return "", err
	}
	name, err := mailrules.TypedName(typed.Name)
	if err != nil {
		return "", refusedAt(FieldName, err)
	}
	created, err := typedReply(typed)
	if err != nil {
		return "", err
	}
	created.name = name
	address := mailrules.SignInName(name, domain.Name)
	return address, service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		_, err = service.autoresponderNamed(ctx, domain.Name, name)
		switch {
		case err == nil:
			return errAutoresponderTaken
		case !errors.Is(err, accounts.ErrNotAllowed):
			return err
		}
		if err := service.checkRoomFor(ctx, owner, domain.Name, autorespondersCounted); err != nil {
			return err
		}
		return service.writeChange(ctx, watcher, address, current,
			[]statement{insertAutoresponder(domain.Name, created)}, []statement{deleteAutoresponder(domain.Name, name)},
			service.setTextStep(current, rootapi.MailTextAutoresponder, name, created.text))
	})
}

// ChangeAutoresponder gives an autoresponder of a finished domain the typed text and CC.
func (service *Service) ChangeAutoresponder(ctx context.Context, domain sites.Domain, name string, typed TypedAutoresponder, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	after, err := typedReply(typed)
	if err != nil {
		return err
	}
	after.name = name
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		before, err := service.autoresponderNamed(ctx, domain.Name, name)
		if err != nil {
			return err
		}
		return service.writeChange(ctx, watcher, mailrules.SignInName(name, domain.Name), current,
			[]statement{setAutoresponder(domain.Name, after)}, []statement{setAutoresponder(domain.Name, before)},
			service.setTextStep(current, rootapi.MailTextAutoresponder, name, after.text))
	})
}

// DeleteAutoresponders deletes ticked autoresponders of a finished domain, each named by its name
// and each once. A name that is not one of the domain's autoresponders refuses the whole request
// before anything changes. The root service removes the texts of names it is no longer given.
func (service *Service) DeleteAutoresponders(ctx context.Context, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		rows, err := service.autorespondersOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		going, err := named(ticked, rows, func(row autoresponderRow) string { return row.name })
		if err != nil {
			return err
		}
		var removal, putBack []statement
		for _, row := range going {
			removal = append(removal, deleteAutoresponder(domain.Name, row.name))
			putBack = append(putBack, insertAutoresponder(domain.Name, row))
		}
		return service.writeChange(ctx, watcher, domain.Name, current, removal, putBack)
	})
}
