package mail

import (
	"context"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Catch-all e-mail (117): what a domain does with mail to an address it does not
// have.

var (
	errNoCatchAllKind  = &accounts.FieldError{Field: FieldCatchAll, Message: "Choose Fail, Ignore or an address."}
	errNoLocalCatchAll = &accounts.FieldError{Field: FieldAddress, Message: "An address at this domain must be one of its mail accounts or forwarders."}
)

// CatchAll is a domain's catch-all: one of the kinds CatchAllFail, CatchAllIgnore and
// CatchAllAddress, and for the last the address it sends to.
type CatchAll struct {
	Kind    string
	Address string
}

// CatchAll returns the catch-all of a domain as it is stored.
func (service *Service) CatchAll(ctx context.Context, domain sites.Domain) (CatchAll, error) {
	stored, err := service.settingsOf(ctx, domain.Name)
	if err != nil {
		return CatchAll{}, err
	}
	return CatchAll{Kind: stored.catchAllKind, Address: stored.catchAllAddress}, nil
}

// SetCatchAll gives a finished domain the typed catch-all. An address at the domain itself or at
// one of its pointers must be a mailbox or forwarder of the domain, the account's own mailbox
// among them. The row is stored and the domain's mail written; when that is not written the old
// catch-all is stored again.
func (service *Service) SetCatchAll(ctx context.Context, domain sites.Domain, typed CatchAll, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	chosen, err := typedCatchAll(typed)
	if err != nil {
		return err
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		if chosen, err = service.withLocalCatchAll(ctx, current, chosen); err != nil {
			return err
		}
		before, err := service.settingsOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		after := before
		after.catchAllKind, after.catchAllAddress = chosen.Kind, chosen.Address
		return service.writeChange(ctx, watcher, domain.Name, current,
			[]statement{storeSettings(domain.Name, after)}, []statement{storeSettings(domain.Name, before)})
	})
}

// typedCatchAll checks a catch-all as the form carries it. Only an address keeps its address.
func typedCatchAll(typed CatchAll) (CatchAll, error) {
	switch typed.Kind {
	case CatchAllFail, CatchAllIgnore:
		return CatchAll{Kind: typed.Kind}, nil
	case CatchAllAddress:
		address, err := mailrules.TypedOutsideAddress(typed.Address)
		if err != nil {
			return CatchAll{}, refusedAt(FieldAddress, err)
		}
		return CatchAll{Kind: CatchAllAddress, Address: address}, nil
	}
	return CatchAll{}, errNoCatchAllKind
}

// withLocalCatchAll returns the catch-all with the part before "@" of an address at the domain
// made small, as Exim reads it, and refuses one that names no mailbox or forwarder of the domain.
func (service *Service) withLocalCatchAll(ctx context.Context, domain sites.Domain, chosen CatchAll) (CatchAll, error) {
	if chosen.Kind != CatchAllAddress {
		return chosen, nil
	}
	local, isAtDomain, err := service.localPartAtDomain(ctx, domain, chosen.Address)
	if err != nil || !isAtDomain {
		return chosen, err
	}
	// The address passed its rule, so its part before "@" is ASCII alone.
	local = strings.ToLower(local)
	names, err := service.mailboxAndForwarderNames(ctx, domain)
	if err != nil {
		return CatchAll{}, err
	}
	if !slices.Contains(names, local) {
		return CatchAll{}, errNoLocalCatchAll
	}
	_, addressDomain, _ := strings.Cut(chosen.Address, "@")
	chosen.Address = local + "@" + addressDomain
	return chosen, nil
}

// mailboxAndForwarderNames are the names mail of a domain is delivered or sent on to: the
// account's own mailbox, the domain's mailboxes and its forwarders.
func (service *Service) mailboxAndForwarderNames(ctx context.Context, domain sites.Domain) ([]string, error) {
	mailboxes, err := service.mailboxesOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	forwarders, err := service.forwardersOf(ctx, domain.Name)
	if err != nil {
		return nil, err
	}
	names := []string{domain.Username}
	for _, mailbox := range mailboxes {
		names = append(names, mailbox.name)
	}
	for _, forwarder := range forwarders {
		names = append(names, forwarder.name)
	}
	return names, nil
}
