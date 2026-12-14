package sites

import (
	"context"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/siterules"
)

// This file holds what a new name must not collide with. A name is answered by one site only,
// and the names above and under a domain or a pointer stay with the account that has it. The
// messages name no domain of another account.

// hosted is what the sites of the server hold of the names there are.
type hosted struct {
	// answered has every name a site answers on: each domain and pointer with and without
	// "www." in front, and each subdomain.
	answered map[string]bool
	// holders has the account of every domain and pointer.
	holders map[string]string
}

// newHosted puts together what these domains hold, with the pointers and the subdomain labels
// of each by its name.
func newHosted(domains []Domain, pointers, labels map[string][]string) hosted {
	hosted := hosted{answered: map[string]bool{}, holders: map[string]string{}}
	for _, domain := range domains {
		for _, name := range siterules.AnsweredNames(domain.Name, pointers[domain.Name], labels[domain.Name]) {
			hosted.answered[name] = true
		}
		hosted.holders[domain.Name] = domain.Username
		for _, pointer := range pointers[domain.Name] {
			hosted.holders[pointer] = domain.Username
		}
	}
	return hosted
}

// hosted reads what the sites of the whole server hold.
func (service *Service) hosted(ctx context.Context) (hosted, error) {
	domains, err := service.All(ctx)
	if err != nil {
		return hosted{}, err
	}
	pointers, err := service.namesByDomain(ctx, "SELECT domain, name FROM pointers")
	if err != nil {
		return hosted{}, err
	}
	labels, err := service.namesByDomain(ctx, "SELECT domain, label FROM subdomains")
	if err != nil {
		return hosted{}, err
	}
	return newHosted(domains, pointers, labels), nil
}

// checkName says whether an account can add a domain or a pointer of this name beside what the
// server hosts. The account need not exist yet. field is the form field the name was typed
// into, and panelNames are the names the panel itself answers under.
func checkName(name, username, field string, hosted hosted, panelNames []string) error {
	if err := siterules.CheckDomain(name); err != nil {
		return refusedAt(field, err.Error())
	}
	for _, answered := range siterules.AnsweredNames(name, nil, nil) {
		if slices.Contains(panelNames, answered) {
			return refusedAt(field, "The panel itself answers on this name.")
		}
		if hosted.answered[answered] {
			return refusedAt(field, "This domain is on the server already.")
		}
	}
	for held, holder := range hosted.holders {
		if holder != username && belongTogether(name, held) {
			return refusedAt(field, "This name belongs with a domain of another account.")
		}
	}
	return nil
}

// checkNotAboveServerNames refuses an account that is not an admin a domain or pointer that is
// one of the server's own names or lies above one: whoever holds the zone above a name answers
// for it, and the panel and the zones of everybody depend on these.
func (service *Service) checkNotAboveServerNames(owner accounts.Account, name, field string) error {
	if owner.Role == accounts.RoleAdmin {
		return nil
	}
	for _, serverName := range service.settings.Current().ServerNames() {
		if serverName == name || strings.HasSuffix(serverName, "."+name) {
			return refusedAt(field, "The server's own name "+serverName+" lies in this name, so only an admin can have it.")
		}
	}
	return nil
}

// LiesInAccountsDomain says whether a name is, or lies under, a domain or pointer of an account
// that is not an admin. Administrator settings takes no such name for one of the server's own
// names, because that account's zone would answer for it.
func (service *Service) LiesInAccountsDomain(ctx context.Context, name string) (bool, error) {
	hosted, err := service.hosted(ctx)
	if err != nil {
		return false, err
	}
	for held, holder := range hosted.holders {
		if name != held && !strings.HasSuffix(name, "."+held) {
			continue
		}
		account, found, err := service.accounts.Account(ctx, holder)
		if err != nil {
			return false, err
		}
		if !found || account.Role != accounts.RoleAdmin {
			return true, nil
		}
	}
	return false, nil
}

// isPanelName says whether the panel itself answers under a name.
func (service *Service) isPanelName(name string) bool {
	return slices.Contains(service.settings.Current().Hostnames(), name)
}

// refusedAt is a refusal to show under one field of a form.
func refusedAt(field, message string) error {
	return &accounts.FieldError{Field: field, Message: message}
}

func refusedName(message string) error {
	return refusedAt(FieldDomain, message)
}

// belongTogether says whether two names are the same or one lies under the other:
// shop.example.com lies under example.com, the last labels are the same.
func belongTogether(name, other string) bool {
	return name == other || strings.HasSuffix(name, "."+other) || strings.HasSuffix(other, "."+name)
}
