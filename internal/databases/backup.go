package databases

import (
	"context"

	"serverpanel/internal/backupfile"
)

// FinishedWithUsers are the account's finished databases by name, each with the names of its
// finished users by name, as a backup's manifest names them.
func (service *Service) FinishedWithUsers(ctx context.Context, username string) ([]backupfile.Database, error) {
	all, err := service.databasesOf(ctx, username)
	if err != nil {
		return nil, err
	}
	var finished []backupfile.Database
	for _, database := range all {
		if database.NotFinished {
			continue
		}
		users, err := service.usersOf(ctx, database.Name)
		if err != nil {
			return nil, err
		}
		names := []string{}
		for _, user := range users {
			if !user.NotFinished {
				names = append(names, user.Name)
			}
		}
		finished = append(finished, backupfile.Database{Name: database.Name, Users: names})
	}
	return finished, nil
}
