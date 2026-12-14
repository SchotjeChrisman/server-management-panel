package rootservice

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

const (
	htpasswdProgram = "/usr/bin/htpasswd"
	// bcryptCost is the cost htpasswd hashes a password with.
	bcryptCost = "10"
)

var (
	errNotProtected      = errors.New("That folder is not protected.")
	errTooManyUsersNamed = fmt.Errorf("Name at most %d users.", siterules.MaxDirectoryUsers)
	errTooManyUsers      = fmt.Errorf("A protected folder has at most %d users.", siterules.MaxDirectoryUsers)
)

// setDirectoryUser adds a user to the password file of a protected folder or gives it a new
// password. htpasswd reads the password from its standard input, so it stands in no argument
// list that other processes can see.
func (job *job) setDirectoryUser(fields rootapi.DirectoryUserFields) error {
	if err := siterules.CheckDirectoryUser(fields.Name); err != nil {
		return err
	}
	if err := siterules.CheckDirectoryPassword(fields.Password); err != nil {
		return err
	}
	file, err := job.passwordFileOf(fields.Username, fields.Domain, fields.Number)
	if err != nil {
		return err
	}
	if err := checkRoomForUser(file, fields.Name); err != nil {
		return err
	}
	return job.run(Command{
		Program:   htpasswdProgram,
		Arguments: []string{"-i", "-B", "-C", bcryptCost, file, fields.Name},
		Input:     fields.Password + "\n",
	})
}

// removeDirectoryUsers removes users from a password file. htpasswd is content when a name is
// not in the file.
func (job *job) removeDirectoryUsers(fields rootapi.DirectoryUsersFields) error {
	if len(fields.Names) > siterules.MaxDirectoryUsers {
		return errTooManyUsersNamed
	}
	for _, name := range fields.Names {
		if err := siterules.CheckDirectoryUser(name); err != nil {
			return err
		}
	}
	if err := checkOnce("user", fields.Names); err != nil {
		return err
	}
	file, err := job.passwordFileOf(fields.Username, fields.Domain, fields.Number)
	if err != nil {
		return err
	}
	for _, name := range fields.Names {
		if err := job.run(Command{Program: htpasswdProgram, Arguments: []string{"-D", file, name}}); err != nil {
			return err
		}
	}
	return nil
}

// passwordFileOf returns where the password file of a protected folder of an account's domain is
// on this machine, and refuses a folder write_site made no file for.
func (job *job) passwordFileOf(username, domain string, number int) (string, error) {
	if _, err := job.accountOfDomain(username, domain); err != nil {
		return "", err
	}
	if number < 1 {
		return "", errNoFolderNumber
	}
	path := job.path(passwordFile(domain, number))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errNotProtected
	}
	return path, nil
}

// checkRoomForUser refuses a user beyond the cap of a password file. A user the file has already
// only gets a new password.
func checkRoomForUser(file, name string) error {
	content, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	// htpasswd writes one "name:hash" line per user, and neither part has white space.
	lines := strings.Fields(string(content))
	if slices.ContainsFunc(lines, func(line string) bool { return strings.HasPrefix(line, name+":") }) {
		return nil
	}
	if len(lines) >= siterules.MaxDirectoryUsers {
		return errTooManyUsers
	}
	return nil
}
