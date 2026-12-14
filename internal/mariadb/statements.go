package mariadb

import (
	"fmt"
	"strings"

	"serverpanel/internal/dbrules"
)

// A database user always signs in from the server itself and from nowhere else.
const UserHost = "localhost"

// The nine forms of statement that change something. A name stands between backticks or quotes
// and holds only a-z, 0-9 and "_", and none of the forms holds a "\" inside quotes, so they mean
// the same whatever sql_mode an admin sets on the server.

func CreateDatabase(database dbrules.DatabaseName) string {
	return fmt.Sprintf("CREATE DATABASE `%s`;", database)
}

func CreateUser(user dbrules.UserName, hash Hash) string {
	return fmt.Sprintf("CREATE USER %s IDENTIFIED VIA mysql_native_password USING '%s' WITH MAX_USER_CONNECTIONS %d;",
		account(user), hash, dbrules.MaxUserConnections)
}

// GrantAllOnDatabase names the database by its escaped form: in a grant on a database "_" stands
// for any one character, so the plain name would also reach a database of another account.
func GrantAllOnDatabase(database dbrules.DatabaseName, user dbrules.UserName) string {
	return fmt.Sprintf("GRANT ALL PRIVILEGES ON `%s`.* TO %s;", EscapedDatabaseName(database), account(user))
}

func SetPassword(user dbrules.UserName, hash Hash) string {
	return fmt.Sprintf("ALTER USER %s IDENTIFIED VIA mysql_native_password USING '%s';", account(user), hash)
}

func LockUser(user dbrules.UserName) string {
	return fmt.Sprintf("ALTER USER %s ACCOUNT LOCK;", account(user))
}

func UnlockUser(user dbrules.UserName) string {
	return fmt.Sprintf("ALTER USER %s ACCOUNT UNLOCK;", account(user))
}

// KillUser ends the open connections of the user: a lock, a new password or a drop leaves them
// working otherwise.
func KillUser(user dbrules.UserName) string {
	return fmt.Sprintf("KILL USER %s;", account(user))
}

func DropUser(user dbrules.UserName) string {
	return fmt.Sprintf("DROP USER IF EXISTS %s;", account(user))
}

func DropDatabase(database dbrules.DatabaseName) string {
	return fmt.Sprintf("DROP DATABASE IF EXISTS `%s`;", database)
}

// EscapedDatabaseName is the name as a grant must give it, with "\" before each "_". MariaDB keeps
// it so in mysql.db.
func EscapedDatabaseName(database dbrules.DatabaseName) string {
	return strings.ReplaceAll(database.String(), "_", `\_`)
}

func account(user dbrules.UserName) string {
	return fmt.Sprintf("'%s'@'%s'", user, UserHost)
}
