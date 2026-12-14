package databases

import (
	"context"
	"errors"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// runJob runs a job of this package for an account under the one lock of sites. Once the job
// holds the lock it looks the account up again: an account that is kept out by then gets nothing
// done, so no database user is made unlocked for an account whose suspension ran while the
// request waited. The sizes kept for the account go when the job ends, after its rows are
// written: they may name databases that have gone or lack ones that are new.
func (service *Service) runJob(ctx context.Context, owner accounts.Account, job func(ctx context.Context) error) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		defer service.sizes.drop(owner.Username)
		if err := service.checkNotKeptOut(ctx, owner.Username); err != nil {
			return err
		}
		return job(ctx)
	})
}

func (service *Service) checkNotKeptOut(ctx context.Context, username string) error {
	account, found, err := service.accounts.Account(ctx, username)
	if err != nil {
		return err
	}
	if !found {
		return accounts.ErrNotAllowed
	}
	isKeptOut, err := service.isKeptOut(ctx, account)
	if err != nil {
		return err
	}
	if isKeptOut {
		return accounts.ErrNotAllowed
	}
	return nil
}

func (service *Service) isKeptOut(ctx context.Context, account accounts.Account) (bool, error) {
	creator, err := service.accounts.Creator(ctx, account)
	if err != nil {
		return false, err
	}
	return accounts.KeptOut(account, creator), nil
}

// run runs the steps of one job under subject as sites runs its own. A step the root service
// refused gets the page's sentence for the code it was refused with: the root service's output
// can name what MariaDB holds for other accounts, so it goes to Activity and the log alone.
func run(ctx context.Context, watcher steps.Watcher, subject string, list ...steps.Step) error {
	err := sites.RunSteps(ctx, watcher, subject, list...)
	var failed *sites.FailedError
	if code := refusalCode(err); code != "" && errors.As(err, &failed) {
		failed.Reason = sentenceFor(code)
	}
	return err
}

// refusalCode returns the code the root service refused a step with; empty when it gave no
// answer, when the job was stopped, or when nothing failed.
func refusalCode(err error) string {
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) {
		return ""
	}
	return refused.Reason
}

// sentenceFor is what the page says about a step the root service refused with this code. A code
// the panel does not know is read as rootapi.CodeFailed, the one that does not promise that
// nothing was changed.
func sentenceFor(code string) string {
	switch code {
	case rootapi.CodeInvalid:
		return "The root service did not accept a name or the password."
	case rootapi.CodeExists:
		return "The database server already has a database or a user of that name."
	case rootapi.CodeMissing:
		return "The database server does not have it."
	case rootapi.CodeTooMany:
		return "The database server holds as many databases or users of this account as the panel allows."
	case rootapi.CodeNotPanelMade:
		return "The database server holds something under this account's name that the panel did not make. The server's owner has to remove it first."
	case rootapi.CodeUnreachable:
		return "The database server could not be reached."
	}
	return "The database server did not finish the change; see Activity."
}

// removeDatabaseStep has the root service remove a database with the users the panel has for it,
// and every other user that holds a grant on it, and then removes the rows.
func (service *Service) removeDatabaseStep(username, database string, users []string) steps.Step {
	fields := rootapi.RemoveDatabaseFields{Username: username, Database: database, Users: users}
	return steps.Step{Phrase: "Remove database " + database, Run: func(ctx context.Context) ([]string, error) {
		output, err := service.rootService.RemoveDatabase(ctx, fields)
		if err != nil {
			return output, err
		}
		return output, service.removeDatabase(ctx, database)
	}}
}
