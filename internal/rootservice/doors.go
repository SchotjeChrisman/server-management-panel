package rootservice

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"serverpanel/internal/dbrules"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

// The doors of the database users (mariadb's doors.go): for the length of a long job the chosen
// user of each database may sign in over the socket as the account's system user, so that its
// dump runs as the account. Doors are closed at the end of each job, at the start of the next
// one of the account, and by close_database_doors, which panel-web sends at its start and after
// a long job whose answer never came.

// databaseServerNotInstalled is the reason of every database of a backup on a server without
// MariaDB.
const databaseServerNotInstalled = "The database server is not installed."

// keptHashesFolder holds a file per account whose job has doors open: the hashes its door users
// had before the job. A root service killed in the middle of the job loses what it read into
// memory; started again, it closes the doors with these, not with what SQL through the door set
// meanwhile. They are password hashes, so the folder and its files are root's alone.
const keptHashesFolder = "/etc/server-panel/doors"

func keptHashesFile(username string) string {
	return keptHashesFolder + "/" + username + ".json"
}

// doorUser is a database whose dump signs in as its user, with the user's own hash.
type doorUser struct {
	database dbrules.DatabaseName
	user     dbrules.UserName
	hash     mariadb.Hash
}

// readHashes reads the plugin and the hash of every user MariaDB has.
func (job *job) readHashes() ([]mariadb.UserHash, error) {
	output, err := job.runStatements(mariadb.HashStatements)
	if err != nil {
		return nil, err
	}
	hashes, err := mariadb.ReadHashes(output)
	if err != nil {
		return nil, withCode(rootapi.CodeUnreachable, err)
	}
	return hashes, nil
}

// doorUsersOf decides, on the picture and the hashes, which of the asked databases can be dumped:
// the database is there, its user is at the server itself, holds the grant on it and has a hash
// of the panel's form. Every other one is left out with its reason.
func doorUsersOf(picture mariadb.Picture, hashes []mariadb.UserHash, asked []checkedDatabase) (usable []doorUser, leftOut []rootapi.NotDumped) {
	for _, database := range asked {
		hash, isUsable := hashOfUsableUser(picture, hashes, database)
		if !isUsable {
			leftOut = append(leftOut, rootapi.NotDumped{Database: database.name.String(), Reason: rootapi.NoDatabaseUser})
			continue
		}
		usable = append(usable, doorUser{database: database.name, user: database.user, hash: hash})
	}
	return usable, leftOut
}

func hashOfUsableUser(picture mariadb.Picture, hashes []mariadb.UserHash, database checkedDatabase) (mariadb.Hash, bool) {
	account := mariadb.Account{User: database.user.String(), Host: mariadb.UserHost}
	if !slices.Contains(picture.Databases, database.name.String()) || !slices.Contains(picture.Users, account) {
		return mariadb.Hash{}, false
	}
	holdsGrant := slices.ContainsFunc(grantsOnDatabase(picture, database.name), func(grant mariadb.Grant) bool { return grant.Account == account })
	if !holdsGrant {
		return mariadb.Hash{}, false
	}
	index := slices.IndexFunc(hashes, func(user mariadb.UserHash) bool { return user.Account == account })
	if index < 0 {
		return mariadb.Hash{}, false
	}
	return hashes[index].Hash()
}

// openDoors closes every door of the account that is still open and opens those of the job. The
// hashes from before the job are kept before any door opens; those kept from a job that was
// never closed come first, since what their users read now may be what that job's SQL set.
func (job *job) openDoors(username string, hashes []mariadb.UserHash, users []doorUser) error {
	before, err := job.keptHashes(username)
	if err != nil {
		return err
	}
	statements := closeStatements(username, hashes, before)
	addHashesOf(before, users)
	opened := map[string]bool{}
	for _, door := range users {
		if !opened[door.user.String()] {
			statements = append(statements, mariadb.OpenDoor(door.user, before[door.user]))
			opened[door.user.String()] = true
		}
	}
	if len(statements) == 0 {
		return nil
	}
	if len(opened) > 0 {
		if err := job.keepHashes(username, before); err != nil {
			return err
		}
	}
	if _, err := job.runStatements(statements...); err != nil {
		return err
	}
	if len(opened) > 0 {
		job.say("opened the doors of the database users %s", strings.Join(slices.Sorted(maps.Keys(opened)), ", "))
	}
	return nil
}

// closeDoorsOf sets every database user of the account at the server itself back to its own
// hash alone: a user of doors to the hash from before its job, as kept or as the job read it,
// any other to the hash it has now. Then the kept hashes are not needed any more.
func (job *job) closeDoorsOf(username string, doors []doorUser) error {
	before, err := job.keptHashes(username)
	if err != nil {
		return err
	}
	addHashesOf(before, doors)
	hashes, err := job.readHashes()
	if err != nil {
		return err
	}
	statements := closeStatements(username, hashes, before)
	if len(statements) > 0 {
		if _, err := job.runStatements(statements...); err != nil {
			return err
		}
		job.say("closed the doors of %d database users", len(statements))
	}
	return job.forgetKeptHashes(username)
}

// addHashesOf adds the hash of each door's user that is not kept already.
func addHashesOf(before map[dbrules.UserName]mariadb.Hash, doors []doorUser) {
	for _, door := range doors {
		if _, isKept := before[door.user]; !isKept {
			before[door.user] = door.hash
		}
	}
}

// keptHashes reads the hashes kept from before a job of the account whose doors were not closed;
// none when there is no such job.
func (job *job) keptHashes(username string) (map[dbrules.UserName]mariadb.Hash, error) {
	before := map[dbrules.UserName]mariadb.Hash{}
	content, err := os.ReadFile(job.path(keptHashesFile(username)))
	if errors.Is(err, fs.ErrNotExist) {
		return before, nil
	}
	if err != nil {
		return nil, err
	}
	var texts map[string]string
	if err := json.Unmarshal(content, &texts); err != nil {
		return nil, fmt.Errorf("read %s: %w", keptHashesFile(username), err)
	}
	for userText, hashText := range texts {
		user, err := dbrules.CheckUserName(username, userText)
		hash, isHash := mariadb.ParseHash(hashText)
		if err != nil || !isHash {
			return nil, fmt.Errorf("%s holds an entry that is no user of the account with a hash", keptHashesFile(username))
		}
		before[user] = hash
	}
	return before, nil
}

func (job *job) keepHashes(username string, before map[dbrules.UserName]mariadb.Hash) error {
	texts := map[string]string{}
	for user, hash := range before {
		texts[user.String()] = hash.String()
	}
	content, err := json.Marshal(texts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(job.path(keptHashesFolder), privateFolderMode); err != nil {
		return err
	}
	return replaceFile(job.path(keptHashesFile(username)), content, privateFileMode)
}

func (job *job) forgetKeptHashes(username string) error {
	if err := os.Remove(job.path(keptHashesFile(username))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// closeStatements close the door of every user of the account at the server itself whose plugin
// and hash are the panel's; for a user whose door was never open the statement changes nothing.
// A user of doors gets the hash from before the job whatever it has now: SQL signed in through
// the door may have set the user's own password, which MariaDB lets every user do.
func closeStatements(username string, hashes []mariadb.UserHash, before map[dbrules.UserName]mariadb.Hash) []string {
	var statements []string
	for _, account := range hashes {
		user, err := dbrules.CheckUserName(username, account.User)
		if err != nil || account.Host != mariadb.UserHost {
			continue
		}
		hash, isHash := account.Hash()
		if hashBefore, isDoorUser := before[user]; isDoorUser {
			hash, isHash = hashBefore, true
		}
		if isHash {
			statements = append(statements, mariadb.CloseDoor(user, hash))
		}
	}
	return statements
}

// closeDatabaseDoors needs no more than the username rule: panel-web sends it for every account
// with a database at its start. Without MariaDB there is no door.
func (job *job) closeDatabaseDoors(fields rootapi.UserFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil || !isInstalled {
		return err
	}
	return job.closeDoorsOf(fields.Username, nil)
}
