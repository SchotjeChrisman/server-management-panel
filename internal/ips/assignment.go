package ips

import (
	"context"

	"serverpanel/internal/accounts"
)

// This file holds IP assignment of Reseller level: what an account with that level does with
// the addresses it was given.

// Of lists what IP assignment shows the actor: the server's address when its accounts may use
// it, and the addresses assigned to it, lowest first.
func (service *Service) Of(ctx context.Context, actor accounts.Account) ([]Address, error) {
	if !accounts.HasLevel(actor.Role, accounts.LevelReseller) {
		return nil, accounts.ErrNotAllowed
	}
	all, err := listed(ctx, service.database)
	if err != nil {
		return nil, err
	}
	return shownTo(actor, all), nil
}

// shownTo picks from all addresses those an account with Reseller level sees.
func shownTo(reseller accounts.Account, all []Address) []Address {
	var shown []Address
	for _, address := range all {
		isUsableServerAddress := address.Status == Server && mayUseServerAddress(reseller)
		if isUsableServerAddress || address.Reseller == reseller.Username {
			shown = append(shown, address)
		}
	}
	return shown
}

// mayUseServerAddress says whether the accounts an account creates may answer on the server's
// address: those of an admin, and those of a reseller whose limits have "Share server IP".
func mayUseServerAddress(reseller accounts.Account) bool {
	return reseller.Role == accounts.RoleAdmin || reseller.Limits.ShareServerIP
}

// Share handles "Share selected": the ticked free addresses of the actor become shared.
func (service *Service) Share(ctx context.Context, actor accounts.Account, ticked []string) error {
	return service.turn(ctx, actor, ticked, checkShare, Shared)
}

// Free handles "Free selected": the ticked shared addresses of the actor that no account uses
// become free.
func (service *Service) Free(ctx context.Context, actor accounts.Account, ticked []string) error {
	return service.turn(ctx, actor, ticked, checkFree, Free)
}

// turn gives the ticked addresses of the actor's page a status, when each of them allows it.
func (service *Service) turn(ctx context.Context, actor accounts.Account, ticked []string, check func(Address) error, status Status) error {
	if !accounts.HasLevel(actor.Role, accounts.LevelReseller) {
		return accounts.ErrNotAllowed
	}
	defer service.lockForChange()()

	all, err := listed(ctx, service.database)
	if err != nil {
		return err
	}
	picked, err := pick(shownTo(actor, all), ticked)
	if err != nil || len(picked) == 0 {
		return err
	}
	if err := checkEach(picked, check); err != nil {
		return err
	}
	for position := range picked {
		picked[position].Status = status
	}
	return service.each(ctx, picked, update)
}
