package databases

import (
	"context"
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/steps"
)

// This file holds the ticked databases of MySQL databases (107) and deleting them.

var errTooManyTicked = &accounts.FieldError{Message: fmt.Sprintf("Tick at most %d rows at a time.", filerules.MaxTickedNames)}

// Named returns the ticked databases of the account, each once, by name. A name that is not one
// of the account's refuses the whole request, the same as a name nobody has.
func (service *Service) Named(ctx context.Context, owner accounts.Account, ticked []string) ([]Database, error) {
	names := slices.Compact(slices.Sorted(slices.Values(ticked)))
	if len(names) > filerules.MaxTickedNames {
		return nil, errTooManyTicked
	}
	own, err := service.databasesOf(ctx, owner.Username)
	if err != nil {
		return nil, err
	}
	named := make([]Database, 0, len(names))
	for _, name := range names {
		position := slices.IndexFunc(own, func(database Database) bool { return database.Name == name })
		if position < 0 {
			return nil, accounts.ErrNotAllowed
		}
		named = append(named, own[position])
	}
	return named, nil
}

// Delete deletes the ticked databases of the account, a job of its own for each under the
// database's name: MariaDB loses the database with its users, then the rows go. A database that
// is not finished or that MariaDB no longer has is deleted the same way. The first job that fails
// ends the request, and what failed stays listed, to be deleted again.
func (service *Service) Delete(ctx context.Context, owner accounts.Account, ticked []string, watcher steps.Watcher) error {
	return service.runJob(ctx, owner, func(ctx context.Context) error {
		going, err := service.Named(ctx, owner, ticked)
		if err != nil {
			return err
		}
		for _, database := range going {
			users, err := service.usersOf(ctx, database.Name)
			if err != nil {
				return err
			}
			if err := run(ctx, watcher, database.Name, service.removeDatabaseStep(owner.Username, database.Name, namesOf(users))); err != nil {
				return err
			}
		}
		return nil
	})
}
