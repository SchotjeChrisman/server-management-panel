package databases

import (
	"context"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/steps"
)

// DeleteUsers deletes the ticked users of a database of the account, in one job under the
// database's name: MariaDB loses the users and their connections, then the rows go. A user that
// is not finished is deleted the same way. A job that failed leaves the rows, to be deleted again.
func (service *Service) DeleteUsers(ctx context.Context, owner accounts.Account, database string, ticked []string, watcher steps.Watcher) error {
	return service.runJob(ctx, owner, func(ctx context.Context) error {
		going, err := service.namedUsers(ctx, owner, database, ticked)
		if err != nil || len(going) == 0 {
			return err
		}
		return run(ctx, watcher, database, service.removeUsersStep(owner.Username, going))
	})
}

// namedUsers returns the ticked users, each once, by name. A name that is not a user of that
// database of the account refuses the whole request, the same as a name nobody has.
func (service *Service) namedUsers(ctx context.Context, owner accounts.Account, database string, ticked []string) ([]string, error) {
	names := slices.Compact(slices.Sorted(slices.Values(ticked)))
	if len(names) > filerules.MaxTickedNames {
		return nil, errTooManyTicked
	}
	users, err := service.UsersOf(ctx, owner, database)
	if err != nil {
		return nil, err
	}
	own := namesOf(users)
	for _, name := range names {
		if !slices.Contains(own, name) {
			return nil, accounts.ErrNotAllowed
		}
	}
	return names, nil
}
