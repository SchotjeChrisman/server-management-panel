package ips

import (
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
)

// This file holds what each button of the two pages asks of one ticked address. One address that
// does not allow it refuses the whole request, with a sentence that names it.

// refused is a refusal about a ticked row: it belongs to no field and is shown above the list.
func refused(format string, values ...any) error {
	return &accounts.FieldError{Message: fmt.Sprintf(format, values...)}
}

// pick returns the ticked addresses out of those a page shows, each once. An address that is not
// on the page is answered like one that does not exist.
func pick(shown []Address, ticked []string) ([]Address, error) {
	var picked []Address
	for _, address := range ticked {
		position := slices.IndexFunc(shown, func(row Address) bool { return row.Address == address })
		if position < 0 {
			return nil, accounts.ErrNotAllowed
		}
		if !slices.ContainsFunc(picked, func(row Address) bool { return row.Address == address }) {
			picked = append(picked, shown[position])
		}
	}
	return picked, nil
}

// checkAssign: "Assign to" takes an address that is free and that no reseller has.
func checkAssign(address Address) error {
	switch {
	case address.Status == Server:
		return refused("%s is the server's address and cannot be assigned.", address.Address)
	case address.Reseller != "":
		return refused("%s is assigned to %s already.", address.Address, address.Reseller)
	}
	return nil
}

// checkUnassign: "Remove from reseller" takes back an address a reseller has and nobody uses.
func checkUnassign(address Address) error {
	switch {
	case address.Status == Server:
		return refused("%s is the server's address and belongs to no reseller.", address.Address)
	case address.Reseller == "":
		return refused("%s is not assigned to a reseller.", address.Address)
	case address.Status != Free:
		return refused("%s is in use: only a free address can be taken back from its reseller.", address.Address)
	case address.NameServer != "":
		return refusedForNameServer(address)
	}
	return nil
}

// refusedForNameServer refuses to take away an address that carries a name server: the zones
// that name it would lose their name server.
func refusedForNameServer(address Address) error {
	return refused("%s carries the name server %s. Delete its name servers first.", address.Address, address.NameServer)
}

// checkDelete: "Delete" removes an address that is free and that no reseller has. The server's
// address goes only as the last one, when no account and no domain is left that answers on it.
func checkDelete(address Address, isOnlyAddress, hasDomains bool) error {
	switch {
	case address.Reseller != "":
		return refused("%s is assigned to %s: only a free address that no reseller has can be deleted.", address.Address, address.Reseller)
	case address.Status == Server && !isOnlyAddress:
		return refused("%s is the server's address: it can be deleted only when it is the last address.", address.Address)
	case address.Status == Server && (hasDomains || len(address.Accounts) > 0):
		return refused("%s is the server's address: it can be deleted only when no account and no domain uses it.", address.Address)
	case address.NameServer != "":
		return refusedForNameServer(address)
	}
	return nil
}

const notTheResellersToChange = "%s is the server's address and not yours to change."

// checkShare: "Share selected" turns a free address of the reseller into a shared one.
func checkShare(address Address) error {
	switch address.Status {
	case Server:
		return refused(notTheResellersToChange, address.Address)
	case Shared:
		return refused("%s is shared already.", address.Address)
	case Owned:
		return refused("%s belongs to the user %s and cannot be shared.", address.Address, owner(address))
	}
	return nil
}

// checkFree: "Free selected" turns a shared address of the reseller that no account uses into a
// free one.
func checkFree(address Address) error {
	switch {
	case address.Status == Server:
		return refused(notTheResellersToChange, address.Address)
	case address.Status == Free:
		return refused("%s is free already.", address.Address)
	case address.Status == Owned:
		return refused("%s belongs to the user %s: it is free again when that user is deleted.", address.Address, owner(address))
	case len(address.Accounts) > 0:
		return refused("%s cannot be freed: accounts still use it.", address.Address)
	}
	return nil
}

// owner is the user an owned address belongs to.
func owner(address Address) string {
	if len(address.Accounts) == 0 {
		return ""
	}
	return address.Accounts[0]
}

// checkEach runs one check over every picked address and stops at the first that refuses.
func checkEach(picked []Address, check func(Address) error) error {
	for _, address := range picked {
		if err := check(address); err != nil {
			return err
		}
	}
	return nil
}
