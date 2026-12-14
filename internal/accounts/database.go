package accounts

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// The pragmas are in the address because database/sql opens several connections and each needs them.
const databaseOptions = "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"

// OpenDatabase opens the panel's one database file, creating it when it is not there,
// with foreign keys on and a wait of five seconds for another writer.
// The program opens it once and hands it to every package that keeps tables in it.
func OpenDatabase(path string) (*sql.DB, error) {
	database, err := sql.Open("sqlite", "file:"+path+databaseOptions)
	if err != nil {
		return nil, fmt.Errorf("open the database %s: %w", path, err)
	}
	// sql.Open does not touch the file; Ping does, so a wrong path fails here and not at the first query.
	if err := database.Ping(); err != nil {
		database.Close()
		return nil, fmt.Errorf("open the database %s: %w", path, err)
	}
	return database, nil
}

// Schema holds the tables of this package that came after milestone 1, for UpgradeSchema. The
// accounts and the packages have their tables from NewStore.
const Schema = commentsSchema + preferencesSchema

// SchemaVersion is the number of the milestone that last changed the tables. The file keeps it in
// SQLite's user_version. Milestone 1 never set it, so its file reads 0 and there is no 1.
const SchemaVersion = 2

// UpgradeSchema brings a database file that is below SchemaVersion, a new one included, up to it:
// it runs the table statements the packages hand it and writes the number, in one transaction.
// A program that stops halfway leaves the file as it was and does the step again at its next
// start. A file that is up to date is not touched.
func UpgradeSchema(ctx context.Context, database *sql.DB, tableStatements ...string) error {
	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("bring the database up to date: %w", err)
	}
	defer transaction.Rollback()

	var version int
	if err := transaction.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read the version of the database: %w", err)
	}
	if version >= SchemaVersion {
		return nil
	}
	for _, statement := range tableStatements {
		if _, err := transaction.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("bring the database up to date: %w", err)
		}
	}
	// A PRAGMA takes no placeholder; the number is a constant of this file.
	if _, err := transaction.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion)); err != nil {
		return fmt.Errorf("write the version of the database: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("bring the database up to date: %w", err)
	}
	return nil
}
