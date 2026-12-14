package databases

import (
	"context"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// errNoSuchUser is the refusal when MariaDB lacks a user the panel has a row for.
var errNoSuchUser = &accounts.FieldError{Message: "The database server has no such user. Delete it and create it again."}

// SetPassword gives a finished user of a database of the account a new password; MariaDB ends the
// user's open connections. No row changes.
func (service *Service) SetPassword(ctx context.Context, owner accounts.Account, database, user, password string, watcher steps.Watcher) error {
	if err := dbrules.CheckPassword(password); err != nil {
		return refusedAt(FieldPassword, err)
	}
	return service.runJob(ctx, owner, func(ctx context.Context) error {
		if _, err := service.FinishedUser(ctx, owner, database, user); err != nil {
			return err
		}
		fields := rootapi.DatabasePasswordFields{Username: owner.Username, User: user, Password: password}
		set := steps.Step{Phrase: "Set a new password for " + user, Run: func(ctx context.Context) ([]string, error) {
			return service.rootService.SetDatabasePassword(ctx, fields)
		}}
		err := run(ctx, watcher, user, set)
		if refusalCode(err) == rootapi.CodeMissing {
			return errNoSuchUser
		}
		return err
	})
}
