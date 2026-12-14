// Package backupfile is the backup file of an account: its manifest, and the writer and reader
// of the archive, a gzip stream of a tar archive in the PAX format. The writer reads a home
// through a Source; the reader writes into a home through its os.Root and takes nothing in the
// file on trust, since an account can upload or change any backup in its folder. The package
// runs no program and uses nothing of the panel but the file name rule, so it is tested in a
// temporary folder without root.
package backupfile

import (
	"errors"
	"slices"
)

// The parts of a backup by their form names, in the order 111 and 112 show them.
const (
	PartDomainsDirectory = "domains_directory"
	PartSubdomainLists   = "subdomain_lists"
	PartPOPAccounts      = "pop_accounts"
	PartForwarders       = "forwarders"
	PartAutoresponders   = "autoresponders"
	PartVacationMessages = "vacation_messages"
	PartEmailSettings    = "email_settings"
	PartFTPAccounts      = "ftp_accounts"
	PartFTPSettings      = "ftp_settings"
	PartDatabases        = "databases"
)

// Parts are the ten parts in the order the pages show them.
var Parts = []string{
	PartDomainsDirectory, PartSubdomainLists, PartPOPAccounts, PartForwarders, PartAutoresponders,
	PartVacationMessages, PartEmailSettings, PartFTPAccounts, PartFTPSettings, PartDatabases,
}

const (
	// MaxManifestBytes is the most the manifest panel.json holds.
	MaxManifestBytes = 4194304
	// MaxSealedBytes is the most the sealed part secrets.sealed holds.
	MaxSealedBytes = 4194304
	// MaxEntries is the most entries a backup holds, the manifest and the sealed part counted.
	MaxEntries = 2000000
	// MaxRestoredBytes is the most a restore writes into the home and hands to the database
	// client: 100 GiB.
	MaxRestoredBytes = 107374182400
	// MaxEntryNameBytes and MaxEntryNames bound the name of an entry.
	MaxEntryNameBytes = 4096
	MaxEntryNames     = 255
	// MaxLinkTextBytes is the longest text of a link a restore writes.
	MaxLinkTextBytes = 4096
	// MaxTalliedNames is how many names of one kind of left-out entry a result keeps.
	MaxTalliedNames = 20
)

// The names of the archive's own entries.
const (
	manifestName     = "panel.json"
	sealedName       = "secrets.sealed"
	databasesFolder  = "databases"
	databaseEnding   = ".sql.gz"
	domainsFolder    = "domains"
	mailFolder       = "mail"
	deployFolder     = "deploy"
	ownMaildirFolder = "Maildir"
)

var (
	// ErrNotBackup is a file whose first entry is not a manifest of at most its cap.
	ErrNotBackup = errors.New("This file is not a backup made by this panel.")
	// ErrTooManyEntries ends a backup that would hold more than MaxEntries entries.
	ErrTooManyEntries = errors.New("The backup would hold more than 2000000 entries.")
	// ErrTooLarge is a manifest or a sealed part over its cap.
	ErrTooLarge = errors.New("The manifest or the sealed part is over its cap.")
)

// IsPart says whether a name is one of the ten parts.
func IsPart(name string) bool {
	return slices.Contains(Parts, name)
}

// A Tally counts entries that were left out for one reason and keeps the first names.
type Tally struct {
	Count int
	Names []string
}

func (tally *Tally) add(name string) {
	tally.Count++
	if len(tally.Names) < MaxTalliedNames {
		tally.Names = append(tally.Names, name)
	}
}
