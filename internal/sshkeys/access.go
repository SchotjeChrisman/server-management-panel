package sshkeys

import (
	"context"
	"errors"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// This file holds what keeps the shells, the key files and the system users' locks in step with
// what changes elsewhere: the suspension, the limits and the package of an account, and the start
// of the panel. An account without shell access has the shell nologin and no key file; its rows
// stay, and its file is written again when it has shell access again. A kept-out account has its
// system user expired, which closes every way in that asks PAM, SSH with a key among them.

// HasShellAccess says whether an account may log in over SSH: it is finished, not kept out, an
// admin or has its own SSH tick, and, as a user a reseller created, that reseller's tick "SSH
// access for users" is on. creator is what accounts.Store.Creator returns for the account.
func HasShellAccess(account, creator accounts.Account) bool {
	if account.NotFinished || accounts.KeptOut(account, creator) {
		return false
	}
	if account.Role == accounts.RoleAdmin {
		return true
	}
	if !account.Limits.SSH {
		return false
	}
	isResellersUser := account.Role == accounts.RoleUser && creator.Role == accounts.RoleReseller
	return !isResellersUser || creator.Limits.SSHForUsers
}

func (service *Service) hasShellAccess(ctx context.Context, account accounts.Account) (bool, error) {
	creator, err := service.accounts.Creator(ctx, account)
	if err != nil {
		return false, err
	}
	return HasShellAccess(account, creator), nil
}

// FollowAccount brings the shells, the key files and the locks of the system users in step with
// an account whose suspended mark, limits or package changed, and with the users it created,
// which are kept out with it and lose shell access with its tick. The shells and key files are
// one job and the locks another, both run and nobody watches either: a kept-out account must
// have its system user locked also when its key file could not be written. It is meant to run
// directly before what a kept-out account runs is ended, so that a session that is cut off finds
// the door closed.
func (service *Service) FollowAccount(ctx context.Context, username string) error {
	return service.alone(ctx, func(ctx context.Context) error {
		account, found, err := service.accounts.Account(ctx, username)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("there is no account %s whose SSH access could follow it", username)
		}
		users, err := service.accounts.UsersOf(ctx, username)
		if err != nil {
			return err
		}
		accesses, locks, err := service.followSteps(ctx, append([]accounts.Account{account}, users...))
		if err != nil {
			return err
		}
		return errors.Join(steps.Run(ctx, nil, "", accesses, nil), steps.Run(ctx, nil, "", locks, nil))
	})
}

// LockBeforeKeptOut locks the system users of an account whose suspended mark is about to be
// stored, and of the users it created, which are kept out with it, as a job nobody watches. The
// lock comes before the mark, so that a panel-web cut off between the two leaves no account
// kept out in the rows whose system user still lets it in; FollowAccount brings the shells and
// key files in step after the mark, and the start of the panel unlocks one whose mark was never
// stored.
func (service *Service) LockBeforeKeptOut(ctx context.Context, username string) error {
	return service.alone(ctx, func(ctx context.Context) error {
		users, err := service.accounts.UsersOf(ctx, username)
		if err != nil {
			return err
		}
		locks := []steps.Step{service.lockStep(username, true)}
		for _, user := range users {
			if !user.NotFinished {
				locks = append(locks, service.lockStep(user.Username, true))
			}
		}
		return steps.Run(ctx, nil, "", locks, nil)
	})
}

// BringInStep is for the start of the panel, as one job about the whole server: the panel's part
// of the SSH server's configuration, root's key file, and then each account's shell, key file
// and lock. On a server without an SSH server the first two are passed over, since the accounts'
// shells and locks need none.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	return service.alone(ctx, func(ctx context.Context) error {
		rootKeys, err := service.keysOf(ctx, RootLogin)
		if err != nil {
			return err
		}
		all, err := service.accounts.All(ctx)
		if err != nil {
			return err
		}
		accesses, locks, err := service.followSteps(ctx, all)
		if err != nil {
			return err
		}
		list := []steps.Step{
			unlessNoSSHServer(service.writeServerStep(service.passwordLogins())),
			unlessNoSSHServer(service.writeKeysStep(RootLogin, true, publicKeysOf(rootKeys))),
		}
		for position := range accesses {
			list = append(list, accesses[position], locks[position])
		}
		return steps.Run(ctx, watcher, "", list, nil)
	})
}

// followSteps returns, for each finished account, the step that writes its shell and key file
// and the step that locks or unlocks its system user, in the same order. An account that is not
// finished may have no system user yet.
func (service *Service) followSteps(ctx context.Context, concerned []accounts.Account) (accesses, locks []steps.Step, err error) {
	for _, account := range concerned {
		if account.NotFinished {
			continue
		}
		creator, err := service.accounts.Creator(ctx, account)
		if err != nil {
			return nil, nil, err
		}
		keys, err := service.keysOf(ctx, account.Username)
		if err != nil {
			return nil, nil, err
		}
		accesses = append(accesses, service.writeKeysStep(account.Username, HasShellAccess(account, creator), publicKeysOf(keys)))
		locks = append(locks, service.lockStep(account.Username, accounts.KeptOut(account, creator)))
	}
	return accesses, locks, nil
}

func (service *Service) lockStep(username string, isLocked bool) steps.Step {
	phrase := "Unlock the system user of " + username
	if isLocked {
		phrase = "Lock the system user of " + username
	}
	fields := rootapi.LockSystemUserFields{Username: username, Locked: isLocked}
	return steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.LockSystemUser(ctx, fields)
	}}
}

// unlessNoSSHServer has a step pass when the root service answers that there is no SSH server,
// with a line that says so in its output.
func unlessNoSSHServer(step steps.Step) steps.Step {
	run := step.Run
	step.Run = func(ctx context.Context) ([]string, error) {
		output, err := run(ctx)
		if isNoSSHServer(err) {
			return append(output, "There is no SSH server, so nothing was written."), nil
		}
		return output, err
	}
	return step
}
