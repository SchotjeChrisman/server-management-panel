package databases

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Database is a database of an account as its row holds it, with the number of its user rows.
type Database struct {
	Name        string
	Users       int
	NotFinished bool
}

// databasesOf returns the databases of an account, by name.
func (service *Service) databasesOf(ctx context.Context, username string) ([]Database, error) {
	const query = `SELECT databases.name, databases.not_finished, COUNT(database_users.name) FROM databases
		LEFT JOIN database_users ON database_users.database = databases.name
		WHERE databases.username = ? GROUP BY databases.name ORDER BY databases.name`
	rows, err := service.database.QueryContext(ctx, query, username)
	if err != nil {
		return nil, fmt.Errorf("read the databases of %s: %w", username, err)
	}
	defer rows.Close()

	var found []Database
	for rows.Next() {
		var database Database
		if err := rows.Scan(&database.Name, &database.NotFinished, &database.Users); err != nil {
			return nil, fmt.Errorf("read a database of %s: %w", username, err)
		}
		found = append(found, database)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the databases of %s: %w", username, err)
	}
	return found, nil
}

// User is a user of a database as its row holds it.
type User struct {
	Name        string
	NotFinished bool
}

// usersOf returns the user rows of a database, by name.
func (service *Service) usersOf(ctx context.Context, database string) ([]User, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT name, not_finished FROM database_users WHERE database = ? ORDER BY name", database)
	if err != nil {
		return nil, fmt.Errorf("read the users of the database %s: %w", database, err)
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.Name, &user.NotFinished); err != nil {
			return nil, fmt.Errorf("read a user of the database %s: %w", database, err)
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the users of the database %s: %w", database, err)
	}
	return users, nil
}

// namesOf returns the names of users.
func namesOf(users []User) []string {
	names := make([]string, len(users))
	for position, user := range users {
		names[position] = user.Name
	}
	return names
}

// hasRow says whether a table of this package has a row of that name. A name holds the prefix of
// the one account it can belong to, so a row of that name is that account's. table is always a
// constant of this file.
func (service *Service) hasRow(ctx context.Context, table, name string) (bool, error) {
	var found string
	err := service.database.QueryRowContext(ctx, "SELECT name FROM "+table+" WHERE name = ?", name).Scan(&found)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("look up %s: %w", name, err)
	}
	return true, nil
}

const (
	databasesTable = "databases"
	usersTable     = "database_users"
)

// insertNotFinished writes the rows of a new database and its first user, both marked not
// finished.
func (service *Service) insertNotFinished(ctx context.Context, username, database, user string) error {
	return service.change(ctx,
		statement{"INSERT INTO databases (name, username, not_finished) VALUES (?, ?, 1)", []any{database, username}},
		statement{"INSERT INTO database_users (name, database, not_finished) VALUES (?, ?, 1)", []any{user, database}},
	)
}

// markFinished clears the marks of a database and of its users.
func (service *Service) markFinished(ctx context.Context, database string) error {
	return service.change(ctx,
		statement{"UPDATE databases SET not_finished = 0 WHERE name = ?", []any{database}},
		statement{"UPDATE database_users SET not_finished = 0 WHERE database = ?", []any{database}},
	)
}

// removeDatabase removes the row of a database, and with it the rows of its users.
func (service *Service) removeDatabase(ctx context.Context, database string) error {
	return service.change(ctx, statement{"DELETE FROM databases WHERE name = ?", []any{database}})
}

// insertUserNotFinished writes the row of a new user of a database, marked not finished.
func (service *Service) insertUserNotFinished(ctx context.Context, database, user string) error {
	return service.change(ctx, statement{"INSERT INTO database_users (name, database, not_finished) VALUES (?, ?, 1)", []any{user, database}})
}

// markUserFinished clears the mark of a user.
func (service *Service) markUserFinished(ctx context.Context, user string) error {
	return service.change(ctx, statement{"UPDATE database_users SET not_finished = 0 WHERE name = ?", []any{user}})
}

// removeUsers removes the rows of users.
func (service *Service) removeUsers(ctx context.Context, users []string) error {
	statements := make([]statement, len(users))
	for position, user := range users {
		statements[position] = statement{"DELETE FROM database_users WHERE name = ?", []any{user}}
	}
	return service.change(ctx, statements...)
}

// statement is one statement on the tables with its values. text is always a constant of this
// file.
type statement struct {
	text   string
	values []any
}

// change runs statements on the tables in one transaction, so that the rows of a database and of
// its users never stand halfway changed.
func (service *Service) change(ctx context.Context, statements ...statement) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("change the databases: %w", err)
	}
	defer transaction.Rollback()
	for _, each := range statements {
		if _, err := transaction.ExecContext(ctx, each.text, each.values...); err != nil {
			return fmt.Errorf("change the databases: %w", err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("change the databases: %w", err)
	}
	return nil
}
