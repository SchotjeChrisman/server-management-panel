package accounts

import (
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
