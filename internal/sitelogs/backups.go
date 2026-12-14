package sitelogs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

// Backup is one rotated log of a domain.
type Backup struct {
	Name    string
	Bytes   int64
	Rotated time.Time
}

// backupName is what logrotate calls a rotated log of a site: one of the two files, or one of
// a subdomain with its label in front, then the number of the rotation from 1 to 99, and ".gz"
// once it is compressed.
var backupName = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)?(?:access|error)\.log\.[1-9][0-9]?(?:\.gz)?$`)

// ErrNotListed says a file was asked for that is not one of the backups of the domain.
var ErrNotListed = errors.New("sitelogs: this is not a backed up log of the domain")

// Backups lists the rotated logs in the log folder of a domain, by name: the regular files
// that are named as logrotate names them. A domain without a log folder has none.
func (folder Folder) Backups(domain string) ([]Backup, error) {
	entries, err := os.ReadDir(folder.of(domain))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var backups []Backup
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !backupName.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		backups = append(backups, Backup{Name: entry.Name(), Bytes: info.Size(), Rotated: info.ModTime()})
	}
	return backups, nil
}

// OpenBackup opens one backup of a domain for reading. The name must be one that Backups lists
// for that domain, so no name that was asked for is ever made part of a path; any other is
// ErrNotListed. The caller closes the file.
func (folder Folder) OpenBackup(domain, name string) (*os.File, Backup, error) {
	backups, err := folder.Backups(domain)
	if err != nil {
		return nil, Backup{}, err
	}
	position := slices.IndexFunc(backups, func(backup Backup) bool { return backup.Name == name })
	if position < 0 {
		return nil, Backup{}, ErrNotListed
	}
	file, err := os.Open(filepath.Join(folder.of(domain), backups[position].Name))
	if err != nil {
		return nil, Backup{}, err
	}
	return file, backups[position], nil
}
