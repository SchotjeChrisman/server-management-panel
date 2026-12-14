package ftp

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what keeps the FTP server and the account file in step with what changes
// elsewhere: a save of the Timeout or Max file upload size setting, the suspension or the limits
// of an account, the suspension of a domain, and the start of the panel. An account that is kept
// out has every line of it locked, its anonymous domain left out of the server, and then
// whatever it still runs ended, its FTP sessions among it: in that order, so that a client that
// is cut off finds the sign-in closed already. Between the two, the program has the database
// users and the mail follow the account.

// WriteServer sends the FTP server the two settings and every domain with anonymous FTP, as one
// job about the whole server: the settings were saved and the server is to follow them.
func (service *Service) WriteServer(ctx context.Context, watcher steps.Watcher) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		return sites.RunSteps(ctx, watcher, "", service.writeServer())
	})
}

// BringInStep is for the start of the panel, as one job about the whole server: the lines of
// every account are locked or opened by whether it is kept out, and then the FTP server is
// written, which also starts it. The FTP accounts themselves cannot be written again: their
// passwords are nowhere but in the root service's file.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		all, err := service.accounts.All(ctx)
		if err != nil {
			return err
		}
		locks, _, err := service.lockSteps(ctx, all)
		if err != nil {
			return err
		}
		return sites.RunSteps(ctx, watcher, "", append(locks, service.writeServer())...)
	})
}

// FollowAccount brings the FTP accounts in step with an account whose suspended mark or limits
// changed, and with the users it created, which are kept out with it: each has its lines locked
// or opened, and the FTP server is written when one of them has a domain with anonymous FTP.
// EndProcessesOf then ends what those that are kept out still run.
func (service *Service) FollowAccount(ctx context.Context, username string) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		concerned, err := service.accountAndUsers(ctx, username)
		if err != nil {
			return err
		}
		lockAndServer, _, err := service.lockSteps(ctx, concerned)
		if err != nil {
			return err
		}
		hasAnonymous, err := service.hasAnonymous(ctx, usernamesOf(concerned)...)
		if err != nil {
			return err
		}
		if hasAnonymous {
			lockAndServer = append(lockAndServer, service.writeServer())
		}
		return sites.RunSteps(ctx, nil, "", lockAndServer...)
	})
}

// EndProcessesOf ends whatever an account whose suspended mark or limits changed, and each user
// it created, still runs while it is kept out, its FTP sessions among it. It is a job of its own,
// meant to run after FollowAccount and the other steps of the change also when they failed,
// because ending what a kept-out account runs is never wrong.
func (service *Service) EndProcessesOf(ctx context.Context, username string) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		concerned, err := service.accountAndUsers(ctx, username)
		if err != nil {
			return err
		}
		_, keptOut, err := service.lockSteps(ctx, concerned)
		if err != nil {
			return err
		}
		var ending []steps.Step
		for _, keptOutUsername := range keptOut {
			ending = append(ending, service.endProcesses(keptOutUsername))
		}
		return sites.RunSteps(ctx, nil, "", ending...)
	})
}

// accountAndUsers returns an account and the users it created.
func (service *Service) accountAndUsers(ctx context.Context, username string) ([]accounts.Account, error) {
	account, found, err := service.accounts.Account(ctx, username)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("there is no account %s whose FTP accounts could follow it", username)
	}
	users, err := service.accounts.UsersOf(ctx, username)
	if err != nil {
		return nil, err
	}
	return append([]accounts.Account{account}, users...), nil
}

// SuspensionTurned is for sites, inside the job of a domain whose suspended mark was turned and
// whose site is loaded: the FTP server is written when the domain has anonymous FTP, which it
// then has or loses with the mark. No steps when it has none.
func (service *Service) SuspensionTurned(ctx context.Context, domain sites.Domain) ([]steps.Step, error) {
	setting, err := service.anonymousOf(ctx, domain.Name)
	if err != nil || !setting.isOn {
		return nil, err
	}
	return []steps.Step{service.writeServer()}, nil
}

// lockSteps returns a step for each account that locks its lines when it is kept out and opens
// them otherwise, and the usernames of those that are kept out.
func (service *Service) lockSteps(ctx context.Context, concerned []accounts.Account) (locks []steps.Step, keptOut []string, err error) {
	for _, account := range concerned {
		creator, err := service.accounts.Creator(ctx, account)
		if err != nil {
			return nil, nil, err
		}
		isKeptOut := accounts.KeptOut(account, creator)
		if isKeptOut {
			keptOut = append(keptOut, account.Username)
		}
		locks = append(locks, service.lock(account.Username, isKeptOut))
	}
	return locks, keptOut, nil
}

func (service *Service) lock(username string, isLocked bool) steps.Step {
	phrase := "Unlock the FTP accounts of " + username
	if isLocked {
		phrase = "Lock the FTP accounts of " + username
	}
	fields := rootapi.LockFTPFields{Username: username, Locked: isLocked}
	return steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.LockFTP(ctx, fields)
	}}
}

func (service *Service) endProcesses(username string) steps.Step {
	fields := rootapi.UserFields{Username: username}
	return steps.Step{Phrase: "End the processes of " + username, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.EndAccountProcesses(ctx, fields)
	}}
}

// hasAnonymous says whether a domain of one of these accounts has a row for anonymous FTP.
func (service *Service) hasAnonymous(ctx context.Context, usernames ...string) (bool, error) {
	withIt, err := service.anonymousDomains(ctx)
	if err != nil {
		return false, err
	}
	for _, username := range usernames {
		own, err := service.sites.Of(ctx, username)
		if err != nil {
			return false, err
		}
		for _, domain := range own {
			if _, isOn := withIt[domain.Name]; isOn {
				return true, nil
			}
		}
	}
	return false, nil
}

func usernamesOf(concerned []accounts.Account) []string {
	usernames := make([]string, len(concerned))
	for position, account := range concerned {
		usernames[position] = account.Username
	}
	return usernames
}
