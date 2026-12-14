package cronjobs

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/steps"
)

// This file holds what keeps the crontabs in step with what changes elsewhere: the suspension of
// an account, its delete, and the start of the panel. An account that is kept out has no crontab;
// its rows stay, and its crontab is written again when it is let in.

// FollowAccount brings the crontabs in step with an account whose suspended mark or limits
// changed, and with the users it created, which are kept out with it: each that is kept out has
// its crontab removed, each other that has jobs has it written, as one job nobody watches. It is
// meant to run before what a kept-out account runs is ended, so that no job starts after that.
func (service *Service) FollowAccount(ctx context.Context, username string) error {
	return service.alone(ctx, func(ctx context.Context) error {
		account, found, err := service.accounts.Account(ctx, username)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("there is no account %s whose cron jobs could follow it", username)
		}
		users, err := service.accounts.UsersOf(ctx, username)
		if err != nil {
			return err
		}
		list, err := service.followSteps(ctx, append([]accounts.Account{account}, users...))
		if err != nil {
			return err
		}
		return run(ctx, nil, list...)
	})
}

// BringInStep is for the start of the panel, as one job about the whole server: every account
// that is kept out has its crontab removed, and every other that has jobs has it written. A
// failure is the caller's to log; the crontabs stay as they were.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	return service.alone(ctx, func(ctx context.Context) error {
		all, err := service.accounts.All(ctx)
		if err != nil {
			return err
		}
		list, err := service.followSteps(ctx, all)
		if err != nil || len(list) == 0 {
			return err
		}
		return run(ctx, watcher, list...)
	})
}

// followSteps are the steps that bring the crontabs of these accounts in step. The removals come
// first: a write that fails stops the job, and a kept-out account must not keep its jobs for that.
func (service *Service) followSteps(ctx context.Context, concerned []accounts.Account) ([]steps.Step, error) {
	withJobs, err := service.withJobs(ctx)
	if err != nil {
		return nil, err
	}
	var removals, writes []steps.Step
	for _, account := range concerned {
		isKeptOut, err := service.isKeptOut(ctx, account)
		if err != nil {
			return nil, err
		}
		if isKeptOut {
			removals = append(removals, service.removeCrontab(account.Username))
			continue
		}
		if !withJobs[account.Username] {
			continue
		}
		jobs, err := service.Of(ctx, account.Username)
		if err != nil {
			return nil, err
		}
		writes = append(writes, service.crontab(account.Username, jobs))
	}
	return append(removals, writes...), nil
}

// RemoveCrontabOf is for the delete of an account, before its system user goes: its crontab is
// removed. Its rows go with the account's row.
func (service *Service) RemoveCrontabOf(ctx context.Context, username string) error {
	return service.alone(ctx, func(ctx context.Context) error {
		return run(ctx, nil, service.removeCrontab(username))
	})
}
