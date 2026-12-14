package backups

import (
	"context"
	"fmt"
	"time"
)

// "Last backup" of 107 and 109: the moment the newest backup of the account, export or backup of
// the server finished that holds the database's dump. A database that goes takes its moment
// with it, so one made again under that name starts with none.

// DatabaseBackupsSchema holds the table of the moments, for accounts.UpgradeSchemaTo, after the
// table of the databases it refers to.
const DatabaseBackupsSchema = `
CREATE TABLE database_backups (
	database TEXT PRIMARY KEY REFERENCES databases (name) ON DELETE CASCADE,
	moment   INTEGER NOT NULL
) STRICT;
`

// noteBackedUp keeps the moment as the last backup of each database, unless it has a later one.
// A database that went while its dump was written gets nothing.
func (service *Service) noteBackedUp(ctx context.Context, databases []string, moment time.Time) error {
	const statement = `INSERT INTO database_backups (database, moment) SELECT name, ? FROM databases WHERE name = ?
		ON CONFLICT (database) DO UPDATE SET moment = MAX(moment, excluded.moment)`
	for _, database := range databases {
		if _, err := service.database.ExecContext(context.WithoutCancel(ctx), statement, moment.UnixNano(), database); err != nil {
			return fmt.Errorf("note the backup of the database %s: %w", database, err)
		}
	}
	return nil
}

// LastBackups returns the moment of the last backup of each database of the account that has
// one, by its name.
func (service *Service) LastBackups(ctx context.Context, username string) (map[string]time.Time, error) {
	const query = `SELECT database_backups.database, database_backups.moment FROM database_backups
		JOIN databases ON databases.name = database_backups.database WHERE databases.username = ?`
	rows, err := service.database.QueryContext(ctx, query, username)
	if err != nil {
		return nil, fmt.Errorf("read the last backups of the databases of %s: %w", username, err)
	}
	defer rows.Close()
	moments := map[string]time.Time{}
	for rows.Next() {
		var database string
		var moment int64
		if err := rows.Scan(&database, &moment); err != nil {
			return nil, fmt.Errorf("read the last backup of a database of %s: %w", username, err)
		}
		moments[database] = time.Unix(0, moment)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the last backups of the databases of %s: %w", username, err)
	}
	return moments, nil
}
