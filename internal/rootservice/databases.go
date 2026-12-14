package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/dbrules"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

// The database operations. Every field passes its rule of dbrules before MariaDB is asked
// anything, every decision is made on the picture of what MariaDB has, and a name read from the
// picture goes into a statement only when it passes the name rule too. A password goes nowhere
// but into its hash.

var (
	errNoDatabaseUserNamed       = errors.New("Name at least one database user.")
	errTooManyDatabaseUsersNamed = fmt.Errorf("Name at most %d database users.", dbrules.MaxUsersPerDatabase)
	errTooManyDatabasesNamed     = fmt.Errorf("Name at most %d databases.", dbrules.MaxDatabasesPerAccount)
)

// newDatabaseUser is a user to create, with its database, as its fields passed the rules.
type newDatabaseUser struct {
	database dbrules.DatabaseName
	user     dbrules.UserName
	hash     mariadb.Hash
	prefix   string
}

// checkNewDatabaseUser checks the fields of create_database and create_database_user: a panel
// account, both names the account's and the password rule.
func (job *job) checkNewDatabaseUser(fields rootapi.DatabaseUserFields) (newDatabaseUser, error) {
	if _, err := job.panelAccount(fields.Username); err != nil {
		return newDatabaseUser{}, err
	}
	database, err := dbrules.CheckDatabaseName(fields.Username, fields.Database)
	if err != nil {
		return newDatabaseUser{}, err
	}
	user, err := dbrules.CheckUserName(fields.Username, fields.User)
	if err != nil {
		return newDatabaseUser{}, err
	}
	if err := dbrules.CheckPassword(fields.Password); err != nil {
		return newDatabaseUser{}, err
	}
	prefix, err := dbrules.Prefix(fields.Username)
	if err != nil {
		return newDatabaseUser{}, err
	}
	return newDatabaseUser{database: database, user: user, hash: mariadb.HashPassword(fields.Password), prefix: prefix}, nil
}

func (job *job) createDatabase(fields rootapi.DatabaseUserFields) error {
	asked, err := job.checkNewDatabaseUser(fields)
	if err != nil {
		return err
	}
	picture, err := job.readInstalledPicture()
	if err != nil {
		return err
	}
	if err := checkRoomForDatabase(picture, asked); err != nil {
		return err
	}
	_, err = job.runStatements(
		mariadb.CreateDatabase(asked.database),
		mariadb.CreateUser(asked.user, asked.hash),
		mariadb.GrantAllOnDatabase(asked.database, asked.user),
	)
	if err != nil {
		return err
	}
	job.say("created the database %s with the user %s", asked.database, asked.user)
	return nil
}

// checkRoomForDatabase refuses a database whose name is taken, also by grants a dropped database
// left behind, a user whose name is taken at any host, and a database beyond the account's cap.
func checkRoomForDatabase(picture mariadb.Picture, asked newDatabaseUser) error {
	if slices.Contains(picture.Databases, asked.database.String()) {
		return withCode(rootapi.CodeExists, fmt.Errorf("the database server has the database %s", asked.database))
	}
	if hasUserAtAnyHost(picture, asked.user) {
		return withCode(rootapi.CodeExists, fmt.Errorf("the database server has the user %s", asked.user))
	}
	if len(grantsOnDatabase(picture, asked.database)) > 0 {
		return withCode(rootapi.CodeExists, fmt.Errorf("the database server has a grant on the database %s", asked.database))
	}
	underPrefix := 0
	for _, database := range picture.Databases {
		if strings.HasPrefix(database, asked.prefix) {
			underPrefix++
		}
	}
	if underPrefix >= dbrules.MaxDatabasesPerAccount {
		return withCode(rootapi.CodeTooMany, fmt.Errorf("an account has at most %d databases", dbrules.MaxDatabasesPerAccount))
	}
	return nil
}

func (job *job) createDatabaseUser(fields rootapi.DatabaseUserFields) error {
	asked, err := job.checkNewDatabaseUser(fields)
	if err != nil {
		return err
	}
	picture, err := job.readInstalledPicture()
	if err != nil {
		return err
	}
	if err := checkRoomForDatabaseUser(picture, asked); err != nil {
		return err
	}
	if _, err := job.runStatements(mariadb.CreateUser(asked.user, asked.hash), mariadb.GrantAllOnDatabase(asked.database, asked.user)); err != nil {
		return err
	}
	job.say("created the user %s of the database %s", asked.user, asked.database)
	return nil
}

func checkRoomForDatabaseUser(picture mariadb.Picture, asked newDatabaseUser) error {
	if !slices.Contains(picture.Databases, asked.database.String()) {
		return withCode(rootapi.CodeMissing, fmt.Errorf("the database server has no database %s", asked.database))
	}
	if hasUserAtAnyHost(picture, asked.user) {
		return withCode(rootapi.CodeExists, fmt.Errorf("the database server has the user %s", asked.user))
	}
	escaped := mariadb.EscapedDatabaseName(asked.database)
	grants := 0
	for _, grant := range picture.Grants {
		if grant.Database == escaped {
			grants++
		}
	}
	if grants >= dbrules.MaxUsersPerDatabase {
		return withCode(rootapi.CodeTooMany, fmt.Errorf("a database has at most %d users", dbrules.MaxUsersPerDatabase))
	}
	return nil
}

func (job *job) setDatabasePassword(fields rootapi.DatabasePasswordFields) error {
	if _, err := job.panelAccount(fields.Username); err != nil {
		return err
	}
	user, err := dbrules.CheckUserName(fields.Username, fields.User)
	if err != nil {
		return err
	}
	if err := dbrules.CheckPassword(fields.Password); err != nil {
		return err
	}
	picture, err := job.readInstalledPicture()
	if err != nil {
		return err
	}
	if !slices.Contains(picture.Users, mariadb.Account{User: user.String(), Host: mariadb.UserHost}) {
		return withCode(rootapi.CodeMissing, fmt.Errorf("the database server has no user %s at %s", user, mariadb.UserHost))
	}
	// A lock on the user stays, and so does its connection cap.
	if _, err := job.runStatements(mariadb.SetPassword(user, mariadb.HashPassword(fields.Password)), mariadb.KillUser(user)); err != nil {
		return err
	}
	job.say("gave the user %s a new password", user)
	return nil
}

// removeDatabaseUsers needs no more than the username rule: the account may be half deleted.
func (job *job) removeDatabaseUsers(fields rootapi.DatabaseUsersFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	if len(fields.Users) == 0 {
		return errNoDatabaseUserNamed
	}
	users, err := checkUserNames(fields.Username, fields.Users)
	if err != nil {
		return err
	}
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil || !isInstalled {
		return err
	}
	if _, err := job.runStatements(dropStatements(users)...); err != nil {
		return err
	}
	job.say("removed the database users %s", strings.Join(fields.Users, ", "))
	return nil
}

// removeDatabase drops the users with a grant on the database before the database: a dropped
// database leaves its grants behind, and one created again under its name would be theirs.
func (job *job) removeDatabase(fields rootapi.RemoveDatabaseFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	database, err := dbrules.CheckDatabaseName(fields.Username, fields.Database)
	if err != nil {
		return err
	}
	users, err := checkUserNames(fields.Username, fields.Users)
	if err != nil {
		return err
	}
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil || !isInstalled {
		return err
	}
	picture, err := job.readPicture()
	if err != nil {
		return err
	}
	holders, err := panelUsersWithGrantOn(picture, fields.Username, database)
	if err != nil {
		return err
	}
	for _, holder := range holders {
		if !slices.Contains(users, holder) {
			users = append(users, holder)
		}
	}
	// A client killed at its time does not stop the server's drop; a repeat waits for it.
	if _, err := job.runStatements(append(dropStatements(users), mariadb.DropDatabase(database))...); err != nil {
		return err
	}
	job.say("removed the database %s", database)
	return nil
}

// panelUsersWithGrantOn returns the users that hold a grant on the database and refuses when one
// of them is not one the panel makes: a user of the account's name at the server itself.
func panelUsersWithGrantOn(picture mariadb.Picture, username string, database dbrules.DatabaseName) ([]dbrules.UserName, error) {
	var holders []dbrules.UserName
	for _, grant := range grantsOnDatabase(picture, database) {
		user, err := dbrules.CheckUserName(username, grant.Account.User)
		if err != nil || grant.Account.Host != mariadb.UserHost {
			return nil, withCode(rootapi.CodeNotPanelMade,
				fmt.Errorf("the user %q at %q holds a grant on the database and was not made by the panel", grant.Account.User, grant.Account.Host))
		}
		holders = append(holders, user)
	}
	return holders, nil
}

// lockDatabaseUsers needs no more than the username rule, so a half deleted account is locked too.
func (job *job) lockDatabaseUsers(fields rootapi.LockDatabaseUsersFields) error {
	prefix, err := dbrules.Prefix(fields.Username)
	if err != nil {
		return err
	}
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil || !isInstalled {
		return err
	}
	picture, err := job.readPicture()
	if err != nil {
		return err
	}
	users := job.panelUsersOf(picture, fields.Username, prefix)
	if len(users) == 0 {
		return nil
	}
	var statements []string
	for _, user := range users {
		if fields.Locked {
			statements = append(statements, mariadb.LockUser(user), mariadb.KillUser(user))
		} else {
			statements = append(statements, mariadb.UnlockUser(user))
		}
	}
	if _, err := job.runStatements(statements...); err != nil {
		return err
	}
	job.say("set the lock of %d database users to %t", len(users), fields.Locked)
	return nil
}

// panelUsersOf returns the users of the account's name at the server itself, and names in the
// output the users under its prefix that are left alone, since the panel does not make them.
func (job *job) panelUsersOf(picture mariadb.Picture, username, prefix string) []dbrules.UserName {
	var users []dbrules.UserName
	for _, account := range picture.Users {
		if !strings.HasPrefix(account.User, prefix) {
			continue
		}
		user, err := dbrules.CheckUserName(username, account.User)
		if err != nil || account.Host != mariadb.UserHost {
			job.say("left alone the user %q at %q, which the panel did not make", account.User, account.Host)
			continue
		}
		users = append(users, user)
	}
	return users
}

// checkDatabaseLeftovers is delete_user's look at MariaDB taken ahead of an account's delete, on
// the picture as the delete's remove_database steps will leave it. So a delete that delete_user
// would refuse at its end is refused before its first step, with nothing changed. MariaDB can
// change between the two looks; delete_user's own stays the last guard.
func (job *job) checkDatabaseLeftovers(fields rootapi.DatabaseLeftoversFields) error {
	prefix, err := dbrules.Prefix(fields.Username)
	if err != nil {
		return err
	}
	databases, err := checkDatabaseNames(fields.Username, fields.Databases)
	if err != nil {
		return err
	}
	if len(fields.Users) > dbrules.MaxDatabasesPerAccount*dbrules.MaxUsersPerDatabase {
		return errTooManyDatabaseUsersNamed
	}
	users, err := checkEachUserName(fields.Username, fields.Users)
	if err != nil {
		return err
	}
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil || !isInstalled {
		return err
	}
	picture, err := job.readPicture()
	if err != nil {
		return err
	}
	found := heldUnderPrefix(leftAfterRemoving(picture, fields.Username, databases, users), prefix)
	if len(found) > 0 {
		return withCode(rootapi.CodeNotPanelMade, fmt.Errorf("the database server holds %s, which the panel did not make", strings.Join(found, ", ")))
	}
	return nil
}

// leftAfterRemoving is the picture as remove_database leaves it once it has run for each of the
// databases with the users the panel has for them: the databases gone, and with them, at the
// server itself, those users and every user of the account's name that held a grant on one of
// them, their grants included. Any other holder of a grant makes remove_database refuse, so its
// grant stays in the picture.
func leftAfterRemoving(picture mariadb.Picture, username string, databases []dbrules.DatabaseName, users []dbrules.UserName) mariadb.Picture {
	removedDatabases := map[string]bool{}
	droppedUsers := map[string]bool{}
	for _, user := range users {
		droppedUsers[user.String()] = true
	}
	for _, database := range databases {
		removedDatabases[database.String()] = true
		for _, grant := range grantsOnDatabase(picture, database) {
			if _, err := dbrules.CheckUserName(username, grant.Account.User); err == nil && grant.Account.Host == mariadb.UserHost {
				droppedUsers[grant.Account.User] = true
			}
		}
	}
	isDropped := func(account mariadb.Account) bool {
		return account.Host == mariadb.UserHost && droppedUsers[account.User]
	}
	var left mariadb.Picture
	for _, database := range picture.Databases {
		if !removedDatabases[database] {
			left.Databases = append(left.Databases, database)
		}
	}
	for _, account := range picture.Users {
		if !isDropped(account) {
			left.Users = append(left.Users, account)
		}
	}
	for _, grant := range picture.Grants {
		if !isDropped(grant.Account) {
			left.Grants = append(left.Grants, grant)
		}
	}
	return left
}

func (job *job) readDatabases(fields rootapi.DatabasesFields) (jsontext.Value, error) {
	if _, err := job.panelAccount(fields.Username); err != nil {
		return nil, err
	}
	databases, err := checkDatabaseNames(fields.Username, fields.Databases)
	if err != nil {
		return nil, err
	}
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil {
		return nil, err
	}
	if !isInstalled {
		return nil, withCode(rootapi.CodeUnreachable, errDatabaseServerNotInstalled)
	}
	output, err := job.runStatements(mariadb.SizesStatements(databases))
	if err != nil {
		return nil, err
	}
	sizes, err := mariadb.ReadSizes(output, databases)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	return json.Marshal(resultOfSizes(sizes))
}

func resultOfSizes(sizes mariadb.Sizes) rootapi.DatabaseSizes {
	result := rootapi.DatabaseSizes{Version: sizes.Version, Databases: []rootapi.DatabaseSize{}}
	for _, size := range sizes.Databases {
		result.Databases = append(result.Databases, rootapi.DatabaseSize{Name: size.Name.String(), Tables: size.Tables, Bytes: size.Bytes})
	}
	return result
}

// checkUserNames checks a list of at most the cap of users, each the account's and none twice.
func checkUserNames(username string, names []string) ([]dbrules.UserName, error) {
	if len(names) > dbrules.MaxUsersPerDatabase {
		return nil, errTooManyDatabaseUsersNamed
	}
	return checkEachUserName(username, names)
}

// checkEachUserName checks that each name is the account's and none is there twice.
func checkEachUserName(username string, names []string) ([]dbrules.UserName, error) {
	if err := checkOnce("database user", names); err != nil {
		return nil, err
	}
	users := make([]dbrules.UserName, 0, len(names))
	for _, name := range names {
		user, err := dbrules.CheckUserName(username, name)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", name, err)
		}
		users = append(users, user)
	}
	return users, nil
}

// checkDatabaseNames checks a list of at most the cap of databases, each the account's and none
// twice.
func checkDatabaseNames(username string, names []string) ([]dbrules.DatabaseName, error) {
	if len(names) > dbrules.MaxDatabasesPerAccount {
		return nil, errTooManyDatabasesNamed
	}
	if err := checkOnce("database", names); err != nil {
		return nil, err
	}
	databases := make([]dbrules.DatabaseName, 0, len(names))
	for _, name := range names {
		database, err := dbrules.CheckDatabaseName(username, name)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", name, err)
		}
		databases = append(databases, database)
	}
	return databases, nil
}

// dropStatements drop each user and end its connections, which a drop leaves open otherwise.
func dropStatements(users []dbrules.UserName) []string {
	var statements []string
	for _, user := range users {
		statements = append(statements, mariadb.DropUser(user), mariadb.KillUser(user))
	}
	return statements
}

func hasUserAtAnyHost(picture mariadb.Picture, user dbrules.UserName) bool {
	return slices.ContainsFunc(picture.Users, func(account mariadb.Account) bool { return account.User == user.String() })
}

// grantsOnDatabase returns the grant rows whose database is the name as it stands or escaped: as
// it stands it is a pattern that reaches the database too.
func grantsOnDatabase(picture mariadb.Picture, database dbrules.DatabaseName) []mariadb.Grant {
	escaped := mariadb.EscapedDatabaseName(database)
	var grants []mariadb.Grant
	for _, grant := range picture.Grants {
		if grant.Database == database.String() || grant.Database == escaped {
			grants = append(grants, grant)
		}
	}
	return grants
}
