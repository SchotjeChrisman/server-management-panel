package ips

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
)

// This file holds the one address of an account. A reseller and a user get theirs when they are
// created, and it is not changed afterwards; the sites of an admin answer on the server's address.
// The create forms check the choice before anything is made and give the address once the
// account exists.

// AddressOf returns the address the sites of an account answer on; has is false while it has none.
func (service *Service) AddressOf(ctx context.Context, account accounts.Account) (address string, has bool, err error) {
	all, err := listed(ctx, service.database)
	if err != nil {
		return "", false, err
	}
	for _, row := range all {
		isOfAdmin := account.Role == accounts.RoleAdmin && row.Status == Server
		if isOfAdmin || slices.Contains(row.Accounts, account.Username) {
			return row.Address, true, nil
		}
	}
	return "", false, nil
}

// OwnedAddressOf returns the address a user has for itself; isOwned is false when the account
// shares its address, or has none.
func (service *Service) OwnedAddressOf(ctx context.Context, account accounts.Account) (address string, isOwned bool, err error) {
	all, err := listed(ctx, service.database)
	if err != nil {
		return "", false, err
	}
	for _, row := range all {
		if row.Status == Owned && slices.Contains(row.Accounts, account.Username) {
			return row.Address, true, nil
		}
	}
	return "", false, nil
}

// ChoicesFor lists the addresses the Create account form offers for a new user of creator: the
// server's when the creator's accounts may use it, each of its shared ones and each of its free ones.
func (service *Service) ChoicesFor(ctx context.Context, creator accounts.Account) ([]Address, error) {
	shown, err := service.Of(ctx, creator)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(shown, func(address Address) bool { return address.Status == Owned }), nil
}

// CheckUserAddress says whether a new user of creator can get this address: it must be one of
// ChoicesFor.
func (service *Service) CheckUserAddress(ctx context.Context, creator accounts.Account, address string) error {
	_, err := service.choiceFor(ctx, creator, address)
	return err
}

func (service *Service) choiceFor(ctx context.Context, creator accounts.Account, address string) (Address, error) {
	choices, err := service.ChoicesFor(ctx, creator)
	if err != nil {
		return Address{}, err
	}
	position := slices.IndexFunc(choices, func(choice Address) bool { return choice.Address == address })
	if position < 0 {
		return Address{}, &accounts.FieldError{Field: FieldIP, Message: "Choose one of the addresses of the list."}
	}
	return choices[position], nil
}

// GiveUserAddress stores the address of a user that creator has just created. A free address
// becomes owned by that user.
func (service *Service) GiveUserAddress(ctx context.Context, creator accounts.Account, username, address string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	chosen, err := service.choiceFor(ctx, creator, address)
	if err != nil {
		return err
	}
	return service.change(ctx, func(transaction *sql.Tx) error {
		if chosen.Status == Free {
			chosen.Status = Owned
			if err := update(ctx, transaction, chosen); err != nil {
				return err
			}
		}
		return setAddressOf(ctx, transaction, username, chosen.Address)
	})
}

// DomainIP is the choice "Domain IP" of the Create reseller form.
type DomainIP string

const (
	// SharedServer, "Shared - server": the reseller's own sites answer on the server's address.
	SharedServer DomainIP = "server"
	// Assigned: the first of the reseller's new addresses becomes shared, and its own sites
	// answer on that one.
	Assigned DomainIP = "assigned"
)

// forNewReseller is what a new reseller gets of the list.
type forNewReseller struct {
	// assigned become the reseller's, each with the status it stands with here.
	assigned []Address
	// own is the address the reseller's own sites answer on.
	own string
	// missing is how many addresses the reseller's limits name beyond those that were free.
	missing int
}

// planForNewReseller says what a reseller with these limits and this choice gets of the list as
// it is: as many free addresses that no reseller has as its IPs limit names, lowest first, as far
// as there are. The choice is refused when it has no address to stand on.
func planForNewReseller(all []Address, limits accounts.Limits, choice DomainIP) (forNewReseller, error) {
	wanted := addressesWanted(limits.IPs, choice)
	var free []Address
	for _, address := range all {
		if address.Status == Free && address.Reseller == "" && len(free) < wanted {
			free = append(free, address)
		}
	}
	plan := forNewReseller{assigned: free, missing: wanted - len(free)}
	switch choice {
	case SharedServer:
		position := slices.IndexFunc(all, func(address Address) bool { return address.Status == Server })
		if position < 0 {
			return forNewReseller{}, &accounts.FieldError{Field: FieldDomainIP, Message: "The IP manager has no address yet. Add the server's address there first."}
		}
		plan.own = all[position].Address
	case Assigned:
		if wanted == 0 {
			return forNewReseller{}, &accounts.FieldError{Field: FieldDomainIP, Message: "This package gives the reseller no IP addresses, so none can be assigned."}
		}
		if len(free) == 0 {
			return forNewReseller{}, &accounts.FieldError{Field: FieldDomainIP, Message: "No address is free in the IP manager."}
		}
		plan.assigned[0].Status = Shared
		plan.own = plan.assigned[0].Address
	default:
		return forNewReseller{}, &accounts.FieldError{Field: FieldDomainIP, Message: "Choose the address of the reseller's domain."}
	}
	return plan, nil
}

// addressesWanted is how many addresses a new reseller gets by itself. A limit without a number
// names none, so such a reseller gets only the one that "Assigned" stands on; an admin assigns
// the rest by hand.
func addressesWanted(limit accounts.Limit, choice DomainIP) int {
	switch {
	case !limit.Unlimited:
		return int(min(limit.Value, MaxAddresses))
	case choice == Assigned:
		return 1
	}
	return 0
}

// CheckResellerAddress says whether a reseller with these limits can be created with this choice.
func (service *Service) CheckResellerAddress(ctx context.Context, limits accounts.Limits, choice DomainIP) error {
	all, err := listed(ctx, service.database)
	if err != nil {
		return err
	}
	_, err = planForNewReseller(all, limits, choice)
	return err
}

// GiveResellerAddresses gives a reseller that has just been created its addresses and stores the
// one its own sites answer on. missing is how many addresses its limits name beyond those that
// were free, for the warning of the created page.
func (service *Service) GiveResellerAddresses(ctx context.Context, reseller accounts.Account, choice DomainIP) (missing int, err error) {
	service.changes.Lock()
	defer service.changes.Unlock()

	all, err := listed(ctx, service.database)
	if err != nil {
		return 0, err
	}
	plan, err := planForNewReseller(all, reseller.Limits, choice)
	if err != nil {
		return 0, err
	}
	err = service.change(ctx, func(transaction *sql.Tx) error {
		for _, address := range plan.assigned {
			address.Reseller = reseller.Username
			if err := update(ctx, transaction, address); err != nil {
				return err
			}
		}
		return setAddressOf(ctx, transaction, reseller.Username, plan.own)
	})
	return plan.missing, err
}

// Release lets go of everything an account has of the list, before the account is deleted. An
// address a user had for itself is free again and stays with its reseller. The addresses of an
// account with Reseller level are no reseller's any more and free; its users went before it.
func (service *Service) Release(ctx context.Context, username string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	statements := []string{
		"UPDATE ips SET status = 'free' WHERE status = 'owned' AND address = (SELECT address FROM account_ips WHERE username = ?1)",
		"DELETE FROM account_ips WHERE username = ?1",
		"UPDATE ips SET status = 'free', reseller = NULL WHERE reseller = ?1",
	}
	return service.change(ctx, func(transaction *sql.Tx) error {
		for _, statement := range statements {
			if _, err := transaction.ExecContext(ctx, statement, username); err != nil {
				return fmt.Errorf("let go of the IP addresses of %s: %w", username, err)
			}
		}
		return nil
	})
}
