// Package dbrules holds the rules on what the database pages are given: the prefix of an
// account, the name of a database and of a database user, and the password of a database user.
// The web part checks what a person typed with these functions, and the root service checks
// every field of a request with the same ones again before it asks MariaDB anything. All of them
// are pure, and the package uses nothing of the panel but the username rule of rootapi and the
// password rule of filerules.
//
// A name that passes its rule holds only a-z, 0-9 and "_", so nothing in it can end a quote or a
// backtick in a statement. Only the functions here make a DatabaseName or a UserName, so a
// statement built from one was built from a name that passed the rule. An error is a sentence to
// show at the field.
package dbrules

import (
	"fmt"
	"strings"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// The caps beside the package limit.
const (
	MaxDatabasesPerAccount = 1000
	MaxUsersPerDatabase    = 50
	// MaxUserConnections is the most connections one database user holds at one moment, so one
	// site gone wild cannot take all 151 the server has as installed.
	MaxUserConnections = 30
)

const (
	maxNameBytesAfterPrefix = 32
	nameCharacters          = "abcdefghijklmnopqrstuvwxyz0123456789_"
	// prefixEnd follows the username in the prefix. A username holds no "_", so the part of a
	// name before its first "_" names the one account it can belong to.
	prefixEnd = "_"
)

var errNameCharacters = fmt.Errorf("Give 1 to %d lower-case letters, digits and _.", maxNameBytesAfterPrefix)

// DatabaseName is the whole name of a database that passed the name rule.
type DatabaseName struct {
	name string
}

func (database DatabaseName) String() string {
	return database.name
}

// UserName is the whole name of a database user that passed the name rule.
type UserName struct {
	name string
}

func (user UserName) String() string {
	return user.name
}

// Owner is the username of the one account the user can belong to: the part of its name before
// the prefix's end, since a username holds none.
func (user UserName) Owner() string {
	owner, _, _ := strings.Cut(user.name, prefixEnd)
	return owner
}

// Prefix returns what every database and database user name of the account begins with: the
// username and "_".
func Prefix(username string) (string, error) {
	if err := rootapi.ValidUsername(username); err != nil {
		return "", err
	}
	return username + prefixEnd, nil
}

// CheckDatabaseName is the name rule for a database of the account.
func CheckDatabaseName(username, name string) (DatabaseName, error) {
	if err := checkName(username, name); err != nil {
		return DatabaseName{}, err
	}
	return DatabaseName{name: name}, nil
}

// CheckUserName is the name rule for a database user of the account.
func CheckUserName(username, name string) (UserName, error) {
	if err := checkName(username, name); err != nil {
		return UserName{}, err
	}
	return UserName{name: name}, nil
}

// checkName is the name rule: the account's prefix followed by 1 to 32 of a-z, 0-9 and "_". The
// name is checked exactly as given; nothing is trimmed or lower-cased.
func checkName(username, name string) error {
	prefix, err := Prefix(username)
	if err != nil {
		return err
	}
	afterPrefix, hasPrefix := strings.CutPrefix(name, prefix)
	if !hasPrefix {
		return fmt.Errorf("The name does not begin with %s.", prefix)
	}
	if afterPrefix == "" || len(afterPrefix) > maxNameBytesAfterPrefix || !hasOnlyNameCharacters(afterPrefix) {
		return errNameCharacters
	}
	return nil
}

func hasOnlyNameCharacters(text string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool {
		return !strings.ContainsRune(nameCharacters, character)
	})
}

// CheckPassword is the rule of a database password, which is the rule of an FTP password: the
// hash is taken over bytes, an application sends the password in the character set of its
// connection, and a letter outside ASCII would sign in from one application and not another.
func CheckPassword(password string) error {
	return filerules.CheckFTPPassword(password)
}
