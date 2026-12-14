package rootapi

import "context"

// The database operations keep databases and their users in MariaDB. A name in their fields is a
// whole name, the account's prefix included, and every rule is package dbrules'.
//
// One of them that is not done answers with a code alone in Error and the reason in Output. Every
// code but CodeFailed means that nothing was changed. The database operations answer with
// CodeExists, CodeMissing, CodeTooMany and CodeFailed (homework.go) and with these:
const (
	// CodeInvalid: a field broke a rule.
	CodeInvalid = "invalid"
	// CodeNotPanelMade: MariaDB holds something the panel did not make, named in Output.
	CodeNotPanelMade = "not_panel_made"
	// CodeUnreachable: what MariaDB has could not be read, or MariaDB is not installed.
	CodeUnreachable = "unreachable"
)

// DatabaseUserFields are the fields of create_database and create_database_user.
type DatabaseUserFields struct {
	Username string `json:"username"`
	Database string `json:"database"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// DatabasePasswordFields are the fields of set_database_password.
type DatabasePasswordFields struct {
	Username string `json:"username"`
	User     string `json:"user"`
	Password string `json:"password"`
}

// DatabaseUsersFields are the fields of remove_database_users.
type DatabaseUsersFields struct {
	Username string   `json:"username"`
	Users    []string `json:"users"`
}

// RemoveDatabaseFields are the fields of remove_database: the database and the users the panel
// has for it.
type RemoveDatabaseFields struct {
	Username string   `json:"username"`
	Database string   `json:"database"`
	Users    []string `json:"users"`
}

// LockDatabaseUsersFields are the fields of lock_database_users.
type LockDatabaseUsersFields struct {
	Username string `json:"username"`
	Locked   bool   `json:"locked"`
}

// DatabasesFields are the fields of read_databases.
type DatabasesFields struct {
	Username  string   `json:"username"`
	Databases []string `json:"databases"`
}

// DatabaseLeftoversFields are the fields of check_database_leftovers: the databases and the
// database users the panel has rows for under the account.
type DatabaseLeftoversFields struct {
	Username  string   `json:"username"`
	Databases []string `json:"databases"`
	Users     []string `json:"users"`
}

// DatabaseSizes is the result of read_databases.
type DatabaseSizes struct {
	// Version is the leading digits and dots of the version MariaDB reports ("11.8.6"), or empty.
	Version string `json:"version"`
	// Databases are the asked databases MariaDB has; one it does not have is not among them.
	Databases []DatabaseSize `json:"databases"`
}

// DatabaseSize is MariaDB's estimate of the data and indexes of a database's tables.
type DatabaseSize struct {
	Name   string `json:"name"`
	Tables int64  `json:"tables"`
	Bytes  int64  `json:"bytes"`
}

// CreateDatabase creates the database with its first user, who gets every right on it.
func (client Client) CreateDatabase(ctx context.Context, fields DatabaseUserFields) ([]string, error) {
	return client.change(ctx, CreateDatabase, fields)
}

// CreateDatabaseUser creates a user with every right on a database that exists.
func (client Client) CreateDatabaseUser(ctx context.Context, fields DatabaseUserFields) ([]string, error) {
	return client.change(ctx, CreateDatabaseUser, fields)
}

// SetDatabasePassword gives a database user a new password and ends its open connections.
func (client Client) SetDatabasePassword(ctx context.Context, fields DatabasePasswordFields) ([]string, error) {
	return client.change(ctx, SetDatabasePassword, fields)
}

// RemoveDatabaseUsers removes database users and ends their connections; one that is not there is
// no error.
func (client Client) RemoveDatabaseUsers(ctx context.Context, fields DatabaseUsersFields) ([]string, error) {
	return client.change(ctx, RemoveDatabaseUsers, fields)
}

// RemoveDatabase removes the database with every user that holds a grant on it; what is not there
// is no error.
func (client Client) RemoveDatabase(ctx context.Context, fields RemoveDatabaseFields) ([]string, error) {
	return client.change(ctx, RemoveDatabase, fields)
}

// LockDatabaseUsers locks every database user of the account and ends their connections, or
// unlocks them.
func (client Client) LockDatabaseUsers(ctx context.Context, fields LockDatabaseUsersFields) ([]string, error) {
	return client.change(ctx, LockDatabaseUsers, fields)
}

// ReadDatabases reads MariaDB's version and the sizes of the account's databases.
func (client Client) ReadDatabases(ctx context.Context, fields DatabasesFields) (DatabaseSizes, error) {
	return read[DatabaseSizes](ctx, client, ReadDatabases, fields)
}

// CheckDatabaseLeftovers asks whether removing these databases and users of the account would
// leave MariaDB holding nothing under its prefix, so delete_user would not refuse at the end of
// the account's delete. It changes nothing; MariaDB that is not installed holds nothing.
func (client Client) CheckDatabaseLeftovers(ctx context.Context, fields DatabaseLeftoversFields) ([]string, error) {
	return client.change(ctx, CheckDatabaseLeftovers, fields)
}
