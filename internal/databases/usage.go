package databases

import (
	"context"

	"serverpanel/internal/rootapi"
)

// BytesOf returns what MariaDB reports of the account's finished databases together, read anew
// for the nightly count of disk space. An account without one costs no read.
func (service *Service) BytesOf(ctx context.Context, username string) (int64, error) {
	own, err := service.databasesOf(ctx, username)
	if err != nil {
		return 0, err
	}
	var finished []string
	for _, database := range own {
		if !database.NotFinished {
			finished = append(finished, database.Name)
		}
	}
	if len(finished) == 0 {
		return 0, nil
	}
	sizes, err := service.rootService.ReadDatabases(ctx, rootapi.DatabasesFields{Username: username, Databases: finished})
	if err != nil {
		return 0, err
	}
	var total int64
	for _, size := range sizes.Databases {
		total += size.Bytes
	}
	return total, nil
}
