package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/sites"
)

// This file holds what the create forms of a reseller and of a user ask beside the account
// itself: its first domain, and the address its sites answer on. Both are checked with the
// rest of the form; the address is stored and the domain added once the account exists.

// firstDomain is the two fields as they were typed.
type firstDomain struct {
	Domain string
	// Address is the choice of "Domain IP" on the Create reseller form, and the address chosen
	// under "IP" on the Create account form.
	Address string
}

// hasFirstDomain says whether the accounts of these pages are created with a domain: all but
// admins, whose own domains are added at User level and answer on the server's address.
func (pages accountPages) hasFirstDomain() bool {
	return pages.role != accounts.RoleAdmin
}

// addressFieldName is the name of the address field of the create form of these pages.
func (pages accountPages) addressFieldName() string {
	if pages.role == accounts.RoleReseller {
		return ips.FieldDomainIP
	}
	return ips.FieldIP
}

func (pages accountPages) typedFirstDomain(r *http.Request) firstDomain {
	return firstDomain{Domain: r.PostFormValue(sites.FieldDomain), Address: r.PostFormValue(pages.addressFieldName())}
}

const domainHelp = "Lower-case, without https:// or www."

// noAddressYet stands under the address field while there is nothing to choose from: until an
// address exists no domain can be made.
const noAddressYet = "There is no IP address to give yet, so no domain can be made. An admin adds the server's address in the IP manager first."

// domainField is the box a new domain is typed into, on the create forms and on Add another
// domain.
func domainField(typed string) Field {
	return Field{Kind: Text, Name: sites.FieldDomain, Label: "Domain", Value: typed, Required: true, Wide: true, Help: domainHelp, Autocomplete: "off"}
}

// addressField is "Domain IP" of the Create reseller form, a choice of how the reseller gets
// its address, or "IP" of the Create account form, a choice among the creator's addresses.
func (pages accountPages) addressField(r *http.Request, actor accounts.Account, chosen string) (Field, error) {
	if pages.role == accounts.RoleReseller {
		listed, err := pages.site.ips.All(r.Context(), actor)
		if err != nil {
			return Field{}, err
		}
		field := Field{
			Kind: Select, Name: ips.FieldDomainIP, Label: "Domain IP", Value: chosen, Required: true,
			Options: []Option{{Value: string(ips.SharedServer), Label: "Shared - server"}, {Value: string(ips.Assigned), Label: "Assigned"}},
		}
		if len(listed) == 0 {
			field.Help = noAddressYet
		}
		return field, nil
	}
	choices, err := pages.site.ips.ChoicesFor(r.Context(), actor)
	if err != nil {
		return Field{}, err
	}
	field := Field{Kind: Select, Name: ips.FieldIP, Label: "IP", Value: chosen, Required: true}
	for _, choice := range choices {
		field.Options = append(field.Options, Option{Value: choice.Address, Label: choice.Address + " - " + string(choice.Status)})
	}
	if len(choices) == 0 {
		field.Help = noAddressYet
	}
	return field, nil
}

// checkFirstDomain says whether the account of a create form can be created with its domain
// and its address: the account's own fields first, then the domain against the limits the
// account would get, then the address. Nothing is made.
func (pages accountPages) checkFirstDomain(ctx context.Context, actor accounts.Account, typed accounts.NewAccount, typedDomain firstDomain) error {
	limits, err := pages.site.accounts.CheckNew(ctx, actor, pages.level, pages.role, typed)
	if err != nil {
		return err
	}
	owner := accounts.Account{Username: typed.Username, Role: pages.role, Creator: actor.Username, Limits: limits}
	if err := pages.site.sites.CheckFirst(ctx, owner, typedDomain.Domain); err != nil {
		return err
	}
	if pages.role == accounts.RoleReseller {
		return pages.site.ips.CheckResellerAddress(ctx, limits, ips.DomainIP(typedDomain.Address))
	}
	return pages.site.ips.CheckUserAddress(ctx, actor, typedDomain.Address)
}

// madeWithAccount is what a new account got beside itself: its address and its first domain.
type madeWithAccount struct {
	// domain is the domain of the form, also when it could not be finished; address is the
	// account's address, empty when none was stored or it could not be read. The welcome
	// message names both.
	domain  string
	address string
	// hasAddress says whether the address was stored; without it the domain is not added.
	hasAddress bool
	steps      []string // what was done, for the created page
	// warnings say what did not work although the account exists.
	warnings []Alert
}

// giveFirstAddress stores the address of an account that was just created. The account exists
// by now and stays whatever happens here: what fails goes to the log and into a warning.
func (pages accountPages) giveFirstAddress(ctx context.Context, actor, created accounts.Account, typed firstDomain) madeWithAccount {
	made := madeWithAccount{domain: typed.Domain}
	warning, err := pages.giveAddress(ctx, actor, created, typed.Address)
	if warning.Title != "" {
		made.warnings = append(made.warnings, warning)
	}
	if err != nil {
		log.Printf("the address of the new account %s was not stored: %v", created.Username, err)
		made.warnings = append(made.warnings, couldNotCreate(typed.Domain, "The account's IP address could not be stored. The log on the server says why."))
		return made
	}
	made.hasAddress = true
	address, _, err := pages.site.ips.AddressOf(ctx, created)
	if err != nil {
		log.Printf("the address of the new account %s was not read: %v", created.Username, err)
	}
	made.address = address
	return made
}

// addFirstDomain adds the domain of the form to an account that was just created and has its
// address. What fails goes to the log and into a warning, and a domain that could not be
// finished is listed as such in that account.
func (pages accountPages) addFirstDomain(r *http.Request, created accounts.Account, made madeWithAccount) madeWithAccount {
	pairAddresses, warning := pages.nameServerAddresses(r.Context(), created)
	if warning.Title != "" {
		made.warnings = append(made.warnings, warning)
	}
	watcher := pages.site.watchJobs(r, created.Username, whatAddsDomain)
	if err := pages.site.sites.AddWithNameServers(r.Context(), created, made.domain, pairAddresses, watcher); err != nil {
		log.Printf("the domain %s of the new account %s was not created: %v", made.domain, created.Username, err)
		made.warnings = append(made.warnings, couldNotCreate(made.domain, reasonToShow(err)+" The domain is listed as not finished in that account."))
		return made
	}
	made.steps = []string{
		"Folder /home/" + created.Username + "/domains/" + made.domain + " created",
		"Domain " + made.domain + " created",
	}
	if pairAddresses != nil {
		made.steps = append(made.steps, "Name servers ns1."+made.domain+" and ns2."+made.domain+" created")
	}
	return made
}

// nameServerAddresses returns the two addresses the name servers of a new reseller stand on,
// by its package's choice: "Uses 2 IPs" the first and second of its new addresses, "Uses 3 IPs"
// the second and third, so that the domain has the first to itself. They are nil when the
// choice is none, and also when the reseller got fewer addresses than it needs, which warning
// then says.
func (pages accountPages) nameServerAddresses(ctx context.Context, created accounts.Account) (pair []string, warning Alert) {
	needed := created.Limits.NameServers.IPsNeeded()
	if pages.role != accounts.RoleReseller || needed == 0 {
		return nil, Alert{}
	}
	listed, err := pages.site.ips.Of(ctx, created)
	if err != nil {
		log.Printf("the addresses of the new account %s were not read: %v", created.Username, err)
		return nil, nameServersNotMade("The log on the server says why.")
	}
	var got []string
	for _, address := range listed {
		if address.Reseller == created.Username {
			got = append(got, address.Address)
		}
	}
	if len(got) < needed {
		return nil, nameServersNotMade(fmt.Sprintf("The reseller got %d of the %d addresses they need.", len(got), needed))
	}
	return got[needed-2 : needed], Alert{}
}

func nameServersNotMade(reason string) Alert {
	return Alert{Kind: Warning, Title: "Name servers were not made", Text: reason}
}

func couldNotCreate(domain, reason string) Alert {
	return Alert{Kind: Warning, Title: "Domain " + domain + " could not be created", Text: reason}
}

// giveAddress gives a new account its address. warning is set when a reseller got fewer
// addresses than its package names.
func (pages accountPages) giveAddress(ctx context.Context, actor, created accounts.Account, chosen string) (warning Alert, err error) {
	if pages.role != accounts.RoleReseller {
		return Alert{}, pages.site.ips.GiveUserAddress(ctx, actor, created.Username, chosen)
	}
	missing, err := pages.site.ips.GiveResellerAddresses(ctx, created, ips.DomainIP(chosen))
	if err != nil || missing == 0 {
		return Alert{}, err
	}
	title := "The reseller did not get every IP address it was to get"
	if limit := created.Limits.IPs; !limit.Unlimited {
		got := min(limit.Value, ips.MaxAddresses) - int64(missing)
		title = fmt.Sprintf("The reseller only got %d of its %d IPs", got, limit.Value)
	}
	return Alert{Kind: Warning, Title: title, Text: "No free addresses are left in the IP manager."}, nil
}

// reasonToShow is why a job of the sites did not do what was asked, in words a page may show.
// The root service's output is not among them: it can name files of other accounts.
func reasonToShow(err error) string {
	var fieldError *accounts.FieldError
	var failed *sites.FailedError
	switch {
	case errors.As(err, &fieldError):
		return fieldError.Message
	case errors.As(err, &failed):
		return failed.Reason
	case errors.Is(err, sites.ErrBusy):
		return busyText
	}
	return "The log on the server says why."
}
