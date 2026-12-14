package accounts

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Limits are kept as one JSON text: nothing queries a single limit, and a new limit needs no new column.
const schema = `
CREATE TABLE IF NOT EXISTS accounts (
	username            TEXT PRIMARY KEY,
	role                TEXT NOT NULL CHECK (role IN ('admin', 'reseller', 'user')),
	creator             TEXT NOT NULL REFERENCES accounts (username),
	email               TEXT NOT NULL,
	password_hash       TEXT NOT NULL,
	limits              TEXT NOT NULL,
	package_owner       TEXT NOT NULL,
	package_name        TEXT NOT NULL,
	suspended           INTEGER NOT NULL,
	not_finished        INTEGER NOT NULL,
	sessions_count_from INTEGER NOT NULL
) STRICT;
CREATE INDEX IF NOT EXISTS accounts_by_creator ON accounts (creator);
CREATE TABLE IF NOT EXISTS packages (
	owner  TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	kind   TEXT NOT NULL CHECK (kind IN ('reseller', 'user')),
	name   TEXT NOT NULL,
	limits TEXT NOT NULL,
	PRIMARY KEY (owner, kind, name)
) STRICT;
`

const accountColumns = `username, role, creator, email, password_hash, limits, package_owner, package_name,
	suspended, not_finished, sessions_count_from`

// Store reads and writes accounts and packages. Other packages can read through it;
// only the Service changes anything, so every change passes its lock and its rules.
type Store struct {
	database *sql.DB
}

// NewStore creates the tables of this package when they are not there yet.
func NewStore(ctx context.Context, database *sql.DB) (*Store, error) {
	if _, err := database.ExecContext(ctx, schema); err != nil {
		return nil, fmt.Errorf("create the account tables: %w", err)
	}
	return &Store{database: database}, nil
}

// Account looks one account up; found is false when there is none of that name.
func (store *Store) Account(ctx context.Context, username string) (account Account, found bool, err error) {
	matches, err := store.accountsWhere(ctx, "username = ?", username)
	if err != nil || len(matches) == 0 {
		return Account{}, false, err
	}
	return matches[0], true, nil
}

// Creator returns the account that made this one; the first admin is its own creator.
func (store *Store) Creator(ctx context.Context, account Account) (Account, error) {
	creator, found, err := store.Account(ctx, account.Creator)
	if err != nil {
		return Account{}, err
	}
	if !found {
		return Account{}, fmt.Errorf("account %s has no creator %s", account.Username, account.Creator)
	}
	return creator, nil
}

// HasAccounts says whether any account exists, finished or not.
func (store *Store) HasAccounts(ctx context.Context) (bool, error) {
	var count int
	err := store.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM accounts").Scan(&count)
	if err != nil {
		return false, fmt.Errorf("count the accounts: %w", err)
	}
	return count > 0, nil
}

// All returns every account, finished or not, by username.
func (store *Store) All(ctx context.Context) ([]Account, error) {
	return store.accountsWhere(ctx, "1 = 1")
}

func (store *Store) accountsWithRole(ctx context.Context, role Role) ([]Account, error) {
	return store.accountsWhere(ctx, "role = ?", string(role))
}

func (store *Store) accountsNotFinished(ctx context.Context) ([]Account, error) {
	return store.accountsWhere(ctx, "not_finished = 1")
}

func (store *Store) accountsCreatedBy(ctx context.Context, creator string) ([]Account, error) {
	return store.accountsWhere(ctx, "creator = ? AND username <> creator", creator)
}

// UsersOf returns the users an account created: the accounts that are kept out with it while
// it is suspended, and whose domains count against its limits.
func (store *Store) UsersOf(ctx context.Context, creator string) ([]Account, error) {
	return store.accountsWhere(ctx, "creator = ? AND role = ?", creator, string(RoleUser))
}

// accountsHeldBy returns the accounts that keep this one from being deleted on its own:
// the ones it created and the ones that name one of its packages.
func (store *Store) accountsHeldBy(ctx context.Context, username string) ([]Account, error) {
	return store.accountsWhere(ctx, "(creator = ? OR package_owner = ?) AND username <> ?", username, username, username)
}

func (store *Store) accountsNamingPackage(ctx context.Context, pkg Package) ([]Account, error) {
	return store.accountsWhere(ctx, "package_owner = ? AND package_name = ? AND role = ?", pkg.Owner, pkg.Name, string(pkg.Kind))
}

// accountsWhere is the one place that reads account rows. condition is always a constant of this file.
func (store *Store) accountsWhere(ctx context.Context, condition string, values ...any) ([]Account, error) {
	query := "SELECT " + accountColumns + " FROM accounts WHERE " + condition + " ORDER BY username"
	rows, err := store.database.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, fmt.Errorf("read accounts: %w", err)
	}
	defer rows.Close()

	var accounts []Account
	for rows.Next() {
		account, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read accounts: %w", err)
	}
	return accounts, nil
}

func scanAccount(rows *sql.Rows) (Account, error) {
	var account Account
	var limits string
	var sessionsCountFrom int64
	err := rows.Scan(&account.Username, &account.Role, &account.Creator, &account.Email, &account.PasswordHash,
		&limits, &account.PackageOwner, &account.PackageName, &account.Suspended, &account.NotFinished,
		&sessionsCountFrom)
	if err != nil {
		return Account{}, fmt.Errorf("read an account: %w", err)
	}
	if err := json.Unmarshal([]byte(limits), &account.Limits); err != nil {
		return Account{}, fmt.Errorf("read the limits of %s: %w", account.Username, err)
	}
	account.SessionsCountFrom = time.Unix(0, sessionsCountFrom)
	return account, nil
}

const insertAccountValues = "INSERT INTO accounts (" + accountColumns + ") SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?"

func (store *Store) insertAccount(ctx context.Context, account Account) error {
	values, err := accountValues(account)
	if err != nil {
		return err
	}
	if _, err := store.database.ExecContext(ctx, insertAccountValues, values...); err != nil {
		return fmt.Errorf("write the account %s: %w", account.Username, err)
	}
	return nil
}

// insertFirstAccount writes the account only when no account exists. The check and the write are
// one statement, so no second first account can slip in between them.
func (store *Store) insertFirstAccount(ctx context.Context, account Account) (inserted bool, err error) {
	values, err := accountValues(account)
	if err != nil {
		return false, err
	}
	statement := insertAccountValues + " WHERE NOT EXISTS (SELECT 1 FROM accounts)"
	result, err := store.database.ExecContext(ctx, statement, values...)
	if err != nil {
		return false, fmt.Errorf("write the first account %s: %w", account.Username, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("write the first account %s: %w", account.Username, err)
	}
	return count == 1, nil
}

func accountValues(account Account) ([]any, error) {
	limits, err := json.Marshal(account.Limits)
	if err != nil {
		return nil, fmt.Errorf("write the limits of %s: %w", account.Username, err)
	}
	return []any{account.Username, string(account.Role), account.Creator, account.Email, account.PasswordHash,
		string(limits), account.PackageOwner, account.PackageName, account.Suspended, account.NotFinished,
		account.SessionsCountFrom.UnixNano()}, nil
}

func (store *Store) markFinished(ctx context.Context, username string) error {
	return store.changeAccount(ctx, username, "not_finished = 0")
}

func (store *Store) markNotFinished(ctx context.Context, username string) error {
	return store.changeAccount(ctx, username, "not_finished = 1")
}

// Sessions that count must have begun after the moment. MAX keeps the moment from going back
// when the server's clock was set back, which would bring ended sessions to life again.
const endSessions = "sessions_count_from = MAX(sessions_count_from, ?)"

func (store *Store) endSessions(ctx context.Context, username string, moment time.Time) error {
	return store.changeAccount(ctx, username, endSessions, moment.UnixNano())
}

func (store *Store) endSessionsOfUsersCreatedBy(ctx context.Context, creator string, moment time.Time) error {
	statement := "UPDATE accounts SET " + endSessions + " WHERE creator = ? AND role = ?"
	if _, err := store.database.ExecContext(ctx, statement, moment.UnixNano(), creator, string(RoleUser)); err != nil {
		return fmt.Errorf("end the sessions of the users of %s: %w", creator, err)
	}
	return nil
}

func (store *Store) setSuspended(ctx context.Context, username string, suspended bool, moment time.Time) error {
	return store.changeAccount(ctx, username, "suspended = ?, "+endSessions, suspended, moment.UnixNano())
}

func (store *Store) setPasswordHash(ctx context.Context, username, hash string, moment time.Time) error {
	return store.changeAccount(ctx, username, "password_hash = ?, "+endSessions, hash, moment.UnixNano())
}

func (store *Store) setEmail(ctx context.Context, username, email string) error {
	return store.changeAccount(ctx, username, "email = ?", email)
}

func (store *Store) setLimits(ctx context.Context, username string, limits Limits, packageOwner, packageName string) error {
	text, err := json.Marshal(limits)
	if err != nil {
		return fmt.Errorf("write the limits of %s: %w", username, err)
	}
	return store.changeAccount(ctx, username, "limits = ?, package_owner = ?, package_name = ?", string(text), packageOwner, packageName)
}

// changeAccount is the one place that updates an account row. assignments is always a constant of this file.
func (store *Store) changeAccount(ctx context.Context, username, assignments string, values ...any) error {
	statement := "UPDATE accounts SET " + assignments + " WHERE username = ?"
	if _, err := store.database.ExecContext(ctx, statement, append(values, username)...); err != nil {
		return fmt.Errorf("change the account %s: %w", username, err)
	}
	return nil
}

func (store *Store) deleteAccount(ctx context.Context, username string) error {
	if _, err := store.database.ExecContext(ctx, "DELETE FROM accounts WHERE username = ?", username); err != nil {
		return fmt.Errorf("remove the account %s: %w", username, err)
	}
	return nil
}

// findPackage looks one package up; found is false when the owner has none of that kind and name.
func (store *Store) findPackage(ctx context.Context, owner string, kind PackageKind, name string) (pkg Package, found bool, err error) {
	owned, err := store.packagesOf(ctx, owner, kind)
	if err != nil {
		return Package{}, false, err
	}
	for _, pkg := range owned {
		if pkg.Name == name {
			return pkg, true, nil
		}
	}
	return Package{}, false, nil
}

func (store *Store) packagesOf(ctx context.Context, owner string, kind PackageKind) ([]Package, error) {
	const query = "SELECT name, limits FROM packages WHERE owner = ? AND kind = ? ORDER BY name"
	rows, err := store.database.QueryContext(ctx, query, owner, string(kind))
	if err != nil {
		return nil, fmt.Errorf("read the packages of %s: %w", owner, err)
	}
	defer rows.Close()

	var packages []Package
	for rows.Next() {
		pkg := Package{Owner: owner, Kind: kind}
		var limits string
		if err := rows.Scan(&pkg.Name, &limits); err != nil {
			return nil, fmt.Errorf("read a package of %s: %w", owner, err)
		}
		if err := json.Unmarshal([]byte(limits), &pkg.Limits); err != nil {
			return nil, fmt.Errorf("read the limits of package %s: %w", pkg.Name, err)
		}
		packages = append(packages, pkg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the packages of %s: %w", owner, err)
	}
	return packages, nil
}

func (store *Store) insertPackage(ctx context.Context, pkg Package) error {
	limits, err := json.Marshal(pkg.Limits)
	if err != nil {
		return fmt.Errorf("write the limits of package %s: %w", pkg.Name, err)
	}
	const statement = "INSERT INTO packages (owner, kind, name, limits) VALUES (?, ?, ?, ?)"
	if _, err := store.database.ExecContext(ctx, statement, pkg.Owner, string(pkg.Kind), pkg.Name, string(limits)); err != nil {
		return fmt.Errorf("write the package %s: %w", pkg.Name, err)
	}
	return nil
}

// setPackageLimits gives a package new limits and hands them to every account that names it.
// Both happen or neither: an account never has other limits than the package it names.
func (store *Store) setPackageLimits(ctx context.Context, pkg Package, limits Limits) error {
	text, err := json.Marshal(limits)
	if err != nil {
		return fmt.Errorf("write the limits of package %s: %w", pkg.Name, err)
	}
	transaction, err := store.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("change the package %s: %w", pkg.Name, err)
	}
	defer transaction.Rollback()

	const changePackage = "UPDATE packages SET limits = ? WHERE owner = ? AND kind = ? AND name = ?"
	if _, err := transaction.ExecContext(ctx, changePackage, string(text), pkg.Owner, string(pkg.Kind), pkg.Name); err != nil {
		return fmt.Errorf("change the package %s: %w", pkg.Name, err)
	}
	const changeAccounts = "UPDATE accounts SET limits = ? WHERE package_owner = ? AND package_name = ? AND role = ?"
	if _, err := transaction.ExecContext(ctx, changeAccounts, string(text), pkg.Owner, pkg.Name, string(pkg.Kind)); err != nil {
		return fmt.Errorf("give the accounts on package %s its limits: %w", pkg.Name, err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("change the package %s: %w", pkg.Name, err)
	}
	return nil
}

func (store *Store) deletePackage(ctx context.Context, pkg Package) error {
	const statement = "DELETE FROM packages WHERE owner = ? AND kind = ? AND name = ?"
	if _, err := store.database.ExecContext(ctx, statement, pkg.Owner, string(pkg.Kind), pkg.Name); err != nil {
		return fmt.Errorf("remove the package %s: %w", pkg.Name, err)
	}
	return nil
}
