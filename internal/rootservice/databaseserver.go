package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"

	"serverpanel/internal/dbrules"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

// What tells whether MariaDB is installed. Removing the packages, with purge too, leaves the data
// folder with every database in it, and a later install brings them back with their users and
// grants; so only a machine that has neither is without MariaDB.
const (
	databaseServerProgram = "/usr/sbin/mariadbd"
	databaseDataFolder    = "/var/lib/mariadb"
)

var errDatabaseServerNotInstalled = errors.New("the database server is not installed")

// codedError is the refusal of a database or mail operation. Its answer carries the code alone as
// its error and the reason in its output.
type codedError struct {
	code   string
	reason error
}

func (coded *codedError) Error() string {
	return coded.code + ": " + coded.reason.Error()
}

func (coded *codedError) Unwrap() error {
	return coded.reason
}

func withCode(code string, reason error) error {
	return &codedError{code: code, reason: reason}
}

// coded runs a database or mail operation and gives every refusal a code. One that the operation
// did not give came from reading or checking the fields, before anything was changed.
func coded(run operation) operation {
	return func(job *job, rawFields jsontext.Value) (jsontext.Value, error) {
		result, err := run(job, rawFields)
		var alreadyCoded *codedError
		if err != nil && !errors.As(err, &alreadyCoded) {
			return nil, withCode(rootapi.CodeInvalid, err)
		}
		return result, err
	}
}

func (job *job) isDatabaseServerInstalled() (bool, error) {
	for _, path := range []string{databaseServerProgram, databaseDataFolder} {
		isThere, err := job.system.PathExists(path)
		if err != nil {
			return false, withCode(rootapi.CodeUnreachable, err)
		}
		if isThere {
			return true, nil
		}
	}
	return false, nil
}

// readPicture reads what MariaDB has, which every decision of an operation is made on.
func (job *job) readPicture() (mariadb.Picture, error) {
	output, err := mariadb.Run(job.system, mariadb.PictureStatements)
	if err != nil {
		return mariadb.Picture{}, withCode(rootapi.CodeUnreachable, err)
	}
	picture, err := mariadb.ReadPicture(output)
	if err != nil {
		return mariadb.Picture{}, withCode(rootapi.CodeUnreachable, err)
	}
	return picture, nil
}

// readInstalledPicture is readPicture for the operations that make or read something, which a
// machine without MariaDB cannot do.
func (job *job) readInstalledPicture() (mariadb.Picture, error) {
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil {
		return mariadb.Picture{}, err
	}
	if !isInstalled {
		return mariadb.Picture{}, withCode(rootapi.CodeUnreachable, errDatabaseServerNotInstalled)
	}
	return job.readPicture()
}

// runStatements sends the statements to MariaDB in one run. Of a run that failed, only its error
// lines, without a hash, reach the answer and the log.
func (job *job) runStatements(statements ...string) (string, error) {
	output, err := mariadb.Run(job.system, statements...)
	if err != nil {
		return "", withCode(rootapi.CodeFailed, err)
	}
	return output, nil
}

// checkDatabaseServerHoldsNothingOf refuses to give a username back to the system while MariaDB
// holds anything under its prefix: a dropped database leaves its grants behind, and a new account
// of the same username would come into them. MariaDB that cannot be asked holds what it holds.
func (job *job) checkDatabaseServerHoldsNothingOf(username string) error {
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil {
		return err
	}
	if !isInstalled {
		return nil
	}
	picture, err := job.readPicture()
	if err != nil {
		return err
	}
	prefix, err := dbrules.Prefix(username)
	if err != nil {
		return err
	}
	found := heldUnderPrefix(picture, prefix)
	if len(found) > 0 {
		return withCode(rootapi.CodeExists, fmt.Errorf("the database server still holds %s", strings.Join(found, ", ")))
	}
	return nil
}

// heldUnderPrefix names the databases, users at any host and grants of the picture under the
// prefix. A grant counts by its database name with every "\" taken out, as MariaDB matches it.
func heldUnderPrefix(picture mariadb.Picture, prefix string) []string {
	var found []string
	for _, database := range picture.Databases {
		if strings.HasPrefix(database, prefix) {
			found = append(found, fmt.Sprintf("the database %q", database))
		}
	}
	for _, user := range picture.Users {
		if strings.HasPrefix(user.User, prefix) {
			found = append(found, fmt.Sprintf("the user %q at %q", user.User, user.Host))
		}
	}
	for _, grant := range picture.Grants {
		if strings.HasPrefix(strings.ReplaceAll(grant.Database, `\`, ""), prefix) {
			found = append(found, fmt.Sprintf("a grant on %q", grant.Database))
		}
	}
	return found
}
