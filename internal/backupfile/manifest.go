package backupfile

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"time"
)

// ManifestVersion is the only version of the manifest there is.
const ManifestVersion = 1

// Manifest is panel.json, the first entry of a backup. panel-web writes it from its own tables.
// It holds per ticked part the rows as the create form of that feature takes them, keyed by
// domain where the feature belongs to a domain; no password, hash or key is ever in it. Read from
// a file it is text from outside: every value is checked by its feature's rule when it is used.
type Manifest struct {
	Version  int       `json:"version"`
	Made     time.Time `json:"made"`
	Username string    `json:"username"`
	// Parts are the form names that were ticked.
	Parts []string `json:"parts"`
	// Domains are the account's finished domains.
	Domains []string `json:"domains"`

	Subdomains     map[string][]string        `json:"subdomains,omitzero"`
	Mailboxes      map[string][]Mailbox       `json:"mailboxes,omitzero"`
	Forwarders     map[string][]Forwarder     `json:"forwarders,omitzero"`
	Autoresponders map[string][]Autoresponder `json:"autoresponders,omitzero"`
	Vacations      map[string][]Vacation      `json:"vacations,omitzero"`
	EmailSettings  map[string]EmailSettings   `json:"email_settings,omitzero"`
	FTPAccounts    map[string][]FTPAccount    `json:"ftp_accounts,omitzero"`
	FTPSettings    map[string]FTPSettings     `json:"ftp_settings,omitzero"`
	Databases      []Database                 `json:"databases,omitzero"`
}

// Mailbox is a mailbox with its size limit in megabytes as Create mail account takes it.
type Mailbox struct {
	Name string `json:"name"`
	Size string `json:"size"`
}

// Forwarder is a forwarder as Create new forwarder takes it.
type Forwarder struct {
	Name        string `json:"name"`
	Destination string `json:"destination"`
}

// Autoresponder is an autoresponder as Create new autoresponder takes it; an empty CC is none.
type Autoresponder struct {
	Name string `json:"name"`
	Text string `json:"text"`
	CC   string `json:"cc"`
}

// Vacation is a vacation message as Set new vacation message takes it.
type Vacation struct {
	Mailbox   string `json:"mailbox"`
	Text      string `json:"text"`
	StartPart string `json:"start_part"`
	StartDate string `json:"start_date"`
	EndPart   string `json:"end_part"`
	EndDate   string `json:"end_date"`
}

// EmailSettings are a domain's catch-all and spam filters.
type EmailSettings struct {
	CatchAllKind    string      `json:"catch_all_kind"`
	CatchAllAddress string      `json:"catch_all_address"`
	Blocks          []SpamBlock `json:"blocks"`
	IsAdultFiltered bool        `json:"is_adult_filtered"`
}

// SpamBlock is one block of Spam filters.
type SpamBlock struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// FTPAccount is an FTP account as Create FTP account takes it, without its password.
type FTPAccount struct {
	Local  string `json:"local"`
	Access string `json:"access"`
}

// FTPSettings are a domain's anonymous FTP.
type FTPSettings struct {
	IsOn    bool   `json:"is_on"`
	Upload  bool   `json:"upload"`
	Welcome string `json:"welcome"`
}

// Database is a database with the names of its users.
type Database struct {
	Name  string   `json:"name"`
	Users []string `json:"users"`
}

// ForeignBackupError refuses a manifest made for another account. It protects nothing, since
// anyone can write a name into a file; it keeps database names and paths fitting.
type ForeignBackupError struct {
	Username string
}

func (refusal ForeignBackupError) Error() string {
	return fmt.Sprintf("This backup was made for the account %s.", refusal.Username)
}

// ReadManifest reads a manifest strictly: JSON without unknown, repeated or case-variant members,
// of version 1 and made for the username.
func ReadManifest(encoded []byte, username string) (Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal(encoded, &manifest, json.RejectUnknownMembers(true)); err != nil {
		return Manifest{}, ErrNotBackup
	}
	if manifest.Version != ManifestVersion {
		return Manifest{}, ErrNotBackup
	}
	if manifest.Username != username {
		return Manifest{}, ForeignBackupError{Username: manifest.Username}
	}
	return manifest, nil
}

// KnownParts are the parts the manifest names that are one of the ten, in the order the pages
// show them; any other name is ignored.
func (manifest Manifest) KnownParts() []string {
	return slices.DeleteFunc(slices.Clone(Parts), func(part string) bool {
		return !slices.Contains(manifest.Parts, part)
	})
}
