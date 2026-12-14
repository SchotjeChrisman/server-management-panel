package web

import (
	"net/http"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/sites"
)

// This file holds what the create forms of a reseller and of a user ask beside the account
// itself: its first domain, and the address its sites answer on. The API checks both with the
// rest of the form, stores the address and adds the domain once the account exists.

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
		listed, err := pages.site.addressesAt(r, ipManagerAPIPath)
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
	shown, err := pages.site.addressesAt(r, ipAssignmentAPIPath)
	if err != nil {
		return Field{}, err
	}
	// An address one user owns is no choice for another.
	choices := slices.DeleteFunc(shown, func(address ips.Address) bool { return address.Status == ips.Owned })
	field := Field{Kind: Select, Name: ips.FieldIP, Label: "IP", Value: chosen, Required: true}
	for _, choice := range choices {
		field.Options = append(field.Options, Option{Value: choice.Address, Label: choice.Address + " - " + string(choice.Status)})
	}
	if len(choices) == 0 {
		field.Help = noAddressYet
	}
	return field, nil
}
