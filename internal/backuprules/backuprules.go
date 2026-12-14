// Package backuprules holds the rules of this panel's backups that both programs use: the name a
// backup file and a database export get, which names 111 lists as backups, which files an import
// takes, and the free-space floor. All of it is pure. Like backupfile it uses nothing of the panel but the file name rule of filerules, so the
// names it lists are names the file manager can show.
package backuprules

import (
	"fmt"
	"strings"
	"time"

	"serverpanel/internal/filerules"
)

const (
	// Folder is the folder of an account's backups in its home, which 111 calls /backups.
	Folder = "backups"
	// FolderMode and FileMode keep the backups the account's alone: the web server's group can
	// enter the home and needs nothing here.
	FolderMode = 0o700
	FileMode   = 0o600

	// BackupEnding ends the name of every file 111 lists.
	BackupEnding = ".tar.gz"
	// ExportEnding ends the name of a database export, and of a compressed file an import takes;
	// SQLEnding that of a plain one.
	ExportEnding = ".sql.gz"
	SQLEnding    = ".sql"
	// MaxBackupsOfADay is the highest number a backup's name takes for one day.
	MaxBackupsOfADay = 99
	// MaxListedBackups is how many backups 111 lists, the newest by their moment of change.
	MaxListedBackups = 200

	// FloorCheckBytes is how often the free space is asked for again while a file is written.
	FloorCheckBytes = 67108864
	// floorTenths is the floor: less than one tenth of the filesystem free.
	floorTenths = 10

	backupNamePrefix = "backup-"
	// nameDateLayout writes the English month in three letters, the day without a leading zero
	// and the year.
	nameDateLayout = "Jan-2-2006"
)

// BackupName is the name of the backup with that number of the day the moment lies in, in the
// moment's time zone: backup-Dec-10-2026-1.tar.gz.
func BackupName(moment time.Time, number int) string {
	return fmt.Sprintf("%s%s-%d%s", backupNamePrefix, moment.Format(nameDateLayout), number, BackupEnding)
}

// ExportName is the name of the export of the database with that number of the day the moment
// lies in, in the moment's time zone: alice_shop-Dec-10-2026-1.sql.gz.
func ExportName(database string, moment time.Time, number int) string {
	return fmt.Sprintf("%s-%s-%d%s", database, moment.Format(nameDateLayout), number, ExportEnding)
}

// IsExportOf says whether a name has the form of an export of the database: a name the file
// manager can show that begins with the database's name and a "-" and ends in .sql.gz.
func IsExportOf(database, name string) bool {
	return filerules.IsFileName(name) && strings.HasPrefix(name, database+"-") && strings.HasSuffix(name, ExportEnding)
}

// IsImportable says whether an import takes the file at that path by its name: one that ends in
// .sql, or in .sql.gz and is unpacked first.
func IsImportable(path string) bool {
	return strings.HasSuffix(path, SQLEnding) || IsCompressedSQL(path)
}

// IsCompressedSQL says whether an import unpacks the file at that path before the client reads it.
func IsCompressedSQL(path string) bool {
	return strings.HasSuffix(path, ExportEnding)
}

// IsBackupFileName says whether 111 lists a regular file of this name in the folder of backups:
// a name the file manager can show that ends in .tar.gz.
func IsBackupFileName(name string) bool {
	return filerules.IsFileName(name) && strings.HasSuffix(name, BackupEnding)
}

// IsBelowFloor says whether a filesystem with so many blocks free for an account, of so many in
// all, has less than a tenth of itself free, where no backup file is written.
func IsBelowFloor(availableBlocks, totalBlocks uint64) bool {
	return availableBlocks*floorTenths < totalBlocks
}

// MaxShownLineBytes is the most of a line from outside a page shows: a dump's or an import's last
// line, or a name a backup left out.
const MaxShownLineBytes = 400

// ShownLine is a line from outside as a page shows it: cut at 400 bytes, every byte outside 0x20
// to 0x7E written "?".
func ShownLine(text string) string {
	shown := []byte(text[:min(len(text), MaxShownLineBytes)])
	for index, character := range shown {
		if character < ' ' || character > '~' {
			shown[index] = '?'
		}
	}
	return string(shown)
}
