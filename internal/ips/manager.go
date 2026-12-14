package ips

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the IP manager of Admin level.

// All lists every address, lowest first.
func (service *Service) All(ctx context.Context, actor accounts.Account) ([]Address, error) {
	if !accounts.HasLevel(actor.Role, accounts.LevelAdmin) {
		return nil, accounts.ErrNotAllowed
	}
	return listed(ctx, service.database)
}

// Add handles "Add IP": it lists an address the server carries with that netmask. The first
// address becomes the server's; later ones start free. The default sites are written again,
// which the watcher follows as a job about the address; when that fails or the watcher stops
// it, the address is not listed.
func (service *Service) Add(ctx context.Context, actor accounts.Account, address, netmask string, watcher steps.Watcher) error {
	if !accounts.HasLevel(actor.Role, accounts.LevelAdmin) {
		return accounts.ErrNotAllowed
	}
	service.changes.Lock()
	defer service.changes.Unlock()

	if err := siterules.CheckAddress(address); err != nil {
		return &accounts.FieldError{Field: FieldAddress, Message: err.Error()}
	}
	oneBits, err := siterules.ParseNetmask(netmask)
	if err != nil {
		return &accounts.FieldError{Field: FieldNetmask, Message: err.Error()}
	}
	already, err := listed(ctx, service.database)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(already, func(row Address) bool { return row.Address == address }) {
		return &accounts.FieldError{Field: FieldAddress, Message: "This address is in the list already."}
	}
	if len(already) >= MaxAddresses {
		return &accounts.FieldError{Field: FieldAddress, Message: fmt.Sprintf("The list holds %d addresses and takes no more.", MaxAddresses)}
	}
	isCarried, err := service.serverCarries(address, oneBits)
	if err != nil {
		return err
	}
	if !isCarried {
		return &accounts.FieldError{Field: FieldAddress, Message: "The server does not have this address with this netmask."}
	}

	added := []Address{{Address: address, Netmask: netmask, Status: Free}}
	if len(already) == 0 {
		added[0].Status = Server
	}
	if err := service.each(ctx, added, insert); err != nil {
		return err
	}
	if err := service.writeDefaultSites(ctx, watcher, added); err != nil {
		// The address leaves the list again even when the browser has gone away meanwhile.
		return errors.Join(err, service.each(context.WithoutCancel(ctx), added, remove))
	}
	return nil
}

// serverCarries says whether one of the server's network interfaces has exactly this address
// with a netmask of so many one-bits.
func (service *Service) serverCarries(address string, oneBits int) (bool, error) {
	carried, err := service.interfaceAddresses()
	if err != nil {
		return false, fmt.Errorf("read the addresses of the server's network interfaces: %w", err)
	}
	for _, interfaceAddress := range carried {
		// An interface address is written "203.0.113.10/24". One that is written otherwise is
		// no address with a netmask, and so not the one asked for.
		prefix, err := netip.ParsePrefix(interfaceAddress.String())
		if err == nil && prefix.Addr().String() == address && prefix.Bits() == oneBits {
			return true, nil
		}
	}
	return false, nil
}

// Assign handles "Assign to": the ticked addresses go to an account with Reseller level, which
// may not get more than its IPs limit.
func (service *Service) Assign(ctx context.Context, actor accounts.Account, reseller string, ticked []string) error {
	if !accounts.HasLevel(actor.Role, accounts.LevelAdmin) {
		return accounts.ErrNotAllowed
	}
	defer service.lockForChange()()

	all, err := listed(ctx, service.database)
	if err != nil {
		return err
	}
	picked, err := pick(all, ticked)
	if err != nil || len(picked) == 0 {
		return err
	}
	receiver, found, err := service.accounts.Account(ctx, reseller)
	if err != nil {
		return err
	}
	if !found || receiver.NotFinished || !accounts.HasLevel(receiver.Role, accounts.LevelReseller) {
		return &accounts.FieldError{Field: FieldReseller, Message: "Choose the reseller the addresses go to."}
	}
	if err := checkEach(picked, checkAssign); err != nil {
		return err
	}
	if err := checkIPsLimit(receiver, len(assignedTo(all, receiver.Username)), len(picked)); err != nil {
		return err
	}
	for position := range picked {
		picked[position].Reseller = receiver.Username
	}
	return service.each(ctx, picked, update)
}

// assignedTo returns the addresses among these that one account with Reseller level has.
func assignedTo(addresses []Address, reseller string) []Address {
	var assigned []Address
	for _, address := range addresses {
		if address.Reseller == reseller {
			assigned = append(assigned, address)
		}
	}
	return assigned
}

// checkIPsLimit refuses when an account that has so many addresses would get more than its IPs
// limit with these further ones.
func checkIPsLimit(receiver accounts.Account, has, further int) error {
	limit := receiver.Limits.IPs
	if limit.Unlimited || int64(has+further) <= limit.Value {
		return nil
	}
	return refused("%s may have %d IP addresses and has %d.", receiver.Username, limit.Value, has)
}

// Unassign handles "Remove from reseller": the ticked addresses are no reseller's any more.
func (service *Service) Unassign(ctx context.Context, actor accounts.Account, ticked []string) error {
	if !accounts.HasLevel(actor.Role, accounts.LevelAdmin) {
		return accounts.ErrNotAllowed
	}
	defer service.lockForChange()()

	all, err := listed(ctx, service.database)
	if err != nil {
		return err
	}
	picked, err := pick(all, ticked)
	if err != nil || len(picked) == 0 {
		return err
	}
	if err := checkEach(picked, checkUnassign); err != nil {
		return err
	}
	for position := range picked {
		picked[position].Reseller = ""
	}
	return service.each(ctx, picked, update)
}

// Delete handles "Delete": the ticked addresses leave the list, and the default sites are
// written again, which the watcher follows as one job about those addresses; when that fails
// or the watcher stops it, the addresses stay listed.
func (service *Service) Delete(ctx context.Context, actor accounts.Account, ticked []string, watcher steps.Watcher) error {
	if !accounts.HasLevel(actor.Role, accounts.LevelAdmin) {
		return accounts.ErrNotAllowed
	}
	defer service.lockForChange()()

	all, err := listed(ctx, service.database)
	if err != nil {
		return err
	}
	picked, err := pick(all, ticked)
	if err != nil || len(picked) == 0 {
		return err
	}
	hasDomains, err := service.hasDomains(ctx)
	if err != nil {
		return err
	}
	isOnlyAddress := len(all) == 1
	err = checkEach(picked, func(address Address) error { return checkDelete(address, isOnlyAddress, hasDomains) })
	if err != nil {
		return err
	}
	if err := service.each(ctx, picked, remove); err != nil {
		return err
	}
	if err := service.writeDefaultSites(ctx, watcher, picked); err != nil {
		// The addresses are listed again even when the browser has gone away meanwhile.
		return errors.Join(err, service.each(context.WithoutCancel(ctx), picked, insert))
	}
	return nil
}
