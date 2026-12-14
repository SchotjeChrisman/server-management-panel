package databases

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// RemoveAllOf takes every database of an account off the database server before the account is
// deleted, as one job nobody watches: a step for each of its database rows, unfinished ones
// included, removes the database with the users of its rows and then the rows. The root service
// refuses to delete the system user while MariaDB holds anything under the account's prefix,
// since a new account of that username would otherwise come into the old databases, users and
// grants; so what the panel has no row for stops the delete there.
func (service *Service) RemoveAllOf(ctx context.Context, username string) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		defer service.sizes.drop(username)
		own, err := service.databasesOf(ctx, username)
		if err != nil {
			return err
		}
		removals := make([]steps.Step, 0, len(own))
		for _, database := range own {
			users, err := service.usersOf(ctx, database.Name)
			if err != nil {
				return err
			}
			removals = append(removals, service.removeDatabaseStep(username, database.Name, namesOf(users)))
		}
		return run(ctx, nil, "", removals...)
	})
}

// CheckRemovable refuses an account's delete before its first step when RemoveAllOf and then the
// root service's delete_user could not finish it: MariaDB is installed and cannot be asked, or it
// holds something under the account's prefix that the panel has no row for. Without that look the
// delete would remove the account's FTP accounts, sites and zones, and a reseller's delete its
// earlier users, before it stopped at the database step. The refusal names what MariaDB holds;
// every name in it lies under the prefix of this account, which the actor may delete.
func (service *Service) CheckRemovable(ctx context.Context, username string) error {
	fields := rootapi.DatabaseLeftoversFields{Username: username}
	own, err := service.databasesOf(ctx, username)
	if err != nil {
		return err
	}
	for _, database := range own {
		users, err := service.usersOf(ctx, database.Name)
		if err != nil {
			return err
		}
		fields.Databases = append(fields.Databases, database.Name)
		fields.Users = append(fields.Users, namesOf(users)...)
	}
	output, err := service.rootService.CheckDatabaseLeftovers(ctx, fields)
	switch refusalCode(err) {
	case rootapi.CodeNotPanelMade:
		message := fmt.Sprintf("%s cannot be deleted: %s. The server's owner has to remove or rename it first.", username, lastOf(output))
		return &accounts.FieldError{Message: message}
	case rootapi.CodeUnreachable:
		return &accounts.FieldError{Message: username + " cannot be deleted while the database server cannot be reached."}
	}
	return err
}

// lastOf returns the last line of the root service's output, where a refusal gives its reason.
func lastOf(output []string) string {
	if len(output) == 0 {
		return "the database server holds something the panel did not make"
	}
	return output[len(output)-1]
}
