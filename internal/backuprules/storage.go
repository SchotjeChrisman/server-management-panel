package backuprules

import (
	"fmt"
	"strings"
	"time"
)

// The rules of a backup storage at another server, of a run of the server's backups and of the
// names its files get at a storage. Neither a user nor a folder allows a space, a quote, a line
// break or a control character, so each stays one word of the ssh_config and the batch the root
// service writes for sftp.

const (
	// MaxStorages is how many storages the list holds at most, "This server" among them.
	MaxStorages = 20
	// MaxStoredFiles is how many files one removal at a storage names at most.
	MaxStoredFiles = 500
	// DefaultStorageFolder is the folder at a storage when none is typed.
	DefaultStorageFolder = "backups"

	maxStorageUserBytes   = 32
	maxStorageFolderNames = 8
	maxStorageFolderBytes = 200
	folderSeparator       = "/"

	// runLayout writes a run's start in UTC as YYYYMMDD-HHMMSS.
	runLayout = "20060102-150405"

	lowerCaseLetters = "abcdefghijklmnopqrstuvwxyz"
	upperCaseLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digits           = "0123456789"
)

var (
	ErrNoStorageUser   = fmt.Errorf("Give a user of 1 to %d of a-z, 0-9, '_', '.' and '-' that begins with a letter, a digit or '_'.", maxStorageUserBytes)
	ErrNoStorageFolder = fmt.Errorf("Give 1 to %d folder names of A-Z, a-z, 0-9, '.', '_' and '-' joined by '/', with or without a '/' in front, none of them '.' or '..' or beginning with '-', in at most %d characters.", maxStorageFolderNames, maxStorageFolderBytes)
	ErrTooManyStorages = fmt.Errorf("The panel keeps at most %d backup storages.", MaxStorages)
)

// CheckStorageUser is the rule of the user the panel signs in as at a storage: 1 to 32 of a-z,
// 0-9, '_', '.' and '-', beginning with a letter, a digit or '_'.
func CheckStorageUser(user string) error {
	if user == "" || len(user) > maxStorageUserBytes || !hasOnly(user, lowerCaseLetters+digits+"_.-") {
		return ErrNoStorageUser
	}
	if strings.HasPrefix(user, ".") || strings.HasPrefix(user, "-") {
		return ErrNoStorageUser
	}
	return nil
}

// StorageFolderLevels checks the folder at a storage by its rule and returns each level of it,
// the first level first, as -mkdir makes them: "/srv/backups" gives "/srv" and "/srv/backups".
// The rule: at most 200 bytes, 1 to 8 names of A-Z, a-z, 0-9, '.', '_' and '-' joined by '/',
// with or without a '/' in front, no name "." or ".." or beginning with '-'.
func StorageFolderLevels(folder string) ([]string, error) {
	if len(folder) > maxStorageFolderBytes {
		return nil, ErrNoStorageFolder
	}
	isFromTheTop := strings.HasPrefix(folder, folderSeparator)
	names := strings.Split(strings.TrimPrefix(folder, folderSeparator), folderSeparator)
	if len(names) > maxStorageFolderNames {
		return nil, ErrNoStorageFolder
	}
	levels := make([]string, len(names))
	for position, name := range names {
		if !isFolderName(name) {
			return nil, ErrNoStorageFolder
		}
		levels[position] = strings.Join(names[:position+1], folderSeparator)
		if isFromTheTop {
			levels[position] = folderSeparator + levels[position]
		}
	}
	return levels, nil
}

func isFolderName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.HasPrefix(name, "-") {
		return false
	}
	return hasOnly(name, lowerCaseLetters+upperCaseLetters+digits+"._-")
}

// RunName is the name of the run that started at that moment: its start in UTC as
// YYYYMMDD-HHMMSS.
func RunName(started time.Time) string {
	return started.UTC().Format(runLayout)
}

// IsRun says whether a text has the form of a run's name.
func IsRun(run string) bool {
	moment, err := time.Parse(runLayout, run)
	return err == nil && RunName(moment) == run
}

// StoredName is the name of a run's file of an account at a storage, in the storage's folder:
// <run>-<username>.tar.gz.
func StoredName(run, username string) string {
	return run + "-" + username + BackupEnding
}

func hasOnly(text, allowed string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool { return !strings.ContainsRune(allowed, character) })
}
