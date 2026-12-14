package databases

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// This file holds what keeps the database users in step with the suspension of the accounts: a
// change of an account's suspended mark, and the start of the panel. An account that is kept out
// has its database users locked, which also ends their connections; databases, tables, passwords
// and grants stay as they are. Only an account with a database row is asked about: one without
// has no database user the panel made, and its suspension then does not need the database server.

// FollowAccount brings the database users in step with an account whose suspended mark or limits
// changed, and with the users it created, which are kept out with it: each that has a database
// row has its users locked when it is kept out and unlocked otherwise, as one job nobody watches.
func (service *Service) FollowAccount(ctx context.Context, username string) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		account, found, err := service.accounts.Account(ctx, username)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("there is no account %s whose database users could follow it", username)
		}
		users, err := service.accounts.UsersOf(ctx, username)
		if err != nil {
			return err
		}
		withDatabases, err := service.countsPerAccount(ctx)
		if err != nil {
			return err
		}
		var locks []steps.Step
		for _, concerned := range append([]accounts.Account{account}, users...) {
			if withDatabases[concerned.Username] == 0 {
				continue
			}
			isKeptOut, err := service.isKeptOut(ctx, concerned)
			if err != nil {
				return err
			}
			locks = append(locks, service.lockUsers(concerned.Username, isKeptOut))
		}
		return run(ctx, nil, "", locks...)
	})
}

// BringInStep is for the start of the panel, as one job about the whole server: every account
// with a database row has the doors of its database users closed, which a backup whose root
// service died left open, and every one of them that is kept out gets its database users locked,
// which closes a suspension whose lock step failed. It never unlocks, so a database user the
// server's owner locked by hand stays locked over a restart of the panel. With no database row no
// job runs, so the watcher is told of none.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		all, err := service.accounts.All(ctx)
		if err != nil {
			return err
		}
		withDatabases, err := service.countsPerAccount(ctx)
		if err != nil {
			return err
		}
		var closes, locks []steps.Step
		for _, account := range all {
			if withDatabases[account.Username] == 0 {
				continue
			}
			closes = append(closes, service.closeDoors(account.Username))
			isKeptOut, err := service.isKeptOut(ctx, account)
			if err != nil {
				return err
			}
			if isKeptOut {
				locks = append(locks, service.lockUsers(account.Username, true))
			}
		}
		if len(closes) == 0 {
			return nil
		}
		return run(ctx, watcher, "", append(closes, locks...)...)
	})
}

func (service *Service) closeDoors(username string) steps.Step {
	return steps.Step{Phrase: "Close the doors of the database users of " + username, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.CloseDatabaseDoors(ctx, rootapi.UserFields{Username: username})
	}}
}

func (service *Service) lockUsers(username string, isLocked bool) steps.Step {
	phrase := "Unlock database users of " + username
	if isLocked {
		phrase = "Lock database users of " + username
	}
	fields := rootapi.LockDatabaseUsersFields{Username: username, Locked: isLocked}
	return steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.LockDatabaseUsers(ctx, fields)
	}}
}
