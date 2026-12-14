package rootapi

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
)

// read_backup_manifest is a home operation and a conversation as read_file is: the request; the
// answer {"ok":true,"result":<FileHeader>} or a refusal; then data lines for exactly the manifest's
// size and {"ok":true,"end":true}.
//
// restore_backup is a long job as create_backup is, without the manifest: the request; the answer
// {"ok":true} once the root service took it, or a refusal such as busy; then progress lines; last
// the answer with a RestoreResult and what the root service did, or a refusal. The account-work
// copy gets a RestoreWork as its task and answers with progress lines, the sealed part of the
// backup as data lines when the backup has one, and last its RestoredFiles.

// CodeNotBackup refuses a file whose first entry is not a manifest of at most its cap.
const CodeNotBackup = "not_backup"

// BackupFileFields are the fields of read_backup_manifest: a backup in the account's folder of
// backups, by its name.
type BackupFileFields struct {
	Username string `json:"username"`
	File     string `json:"file"`
}

// RestoreBackupFields are the fields of restore_backup: the backup, the ticked parts, the
// account's domains it may write into and its databases, each with the user its import signs in
// as.
type RestoreBackupFields struct {
	Username  string           `json:"username"`
	File      string           `json:"file"`
	Parts     []string         `json:"parts"`
	Domains   []string         `json:"domains"`
	Databases []BackupDatabase `json:"databases"`
}

// RestoreWork is the task the account-work copy of restore_backup gets: the checked request with
// only the databases whose doors are open, and per domain the names its mailboxes file holds.
type RestoreWork struct {
	File      string              `json:"file"`
	Parts     []string            `json:"parts"`
	Domains   []string            `json:"domains"`
	Mailboxes map[string][]string `json:"mailboxes"`
	Databases []BackupDatabase    `json:"databases"`
}

// How a restore of files ended, as RestoredFiles.Ending says it.
const (
	EndedWhole      = "whole"
	EndedAtEntryCap = "entry_cap"
	EndedAtByteCap  = "byte_cap"
	EndedBroken     = "broken"
)

// RestoredFiles is what the copy wrote: counts, the entries it skipped by their reason, how the
// archive ended, and how each database's import ended.
type RestoredFiles struct {
	Files      int              `json:"files"`
	Folders    int              `json:"folders"`
	Links      int              `json:"links"`
	WrongTypes Tally            `json:"wrong_types"`
	BadNames   Tally            `json:"bad_names"`
	Outside    Tally            `json:"outside"`
	Clashes    Tally            `json:"clashes"`
	Refused    Tally            `json:"refused"`
	Ending     string           `json:"ending"`
	Databases  []DatabaseImport `json:"databases"`
}

// DatabaseImport is how the import of one database's dump ended: Problem is empty when it ended
// well, else the client's last line, or why there was no import.
type DatabaseImport struct {
	Database string `json:"database"`
	Problem  string `json:"problem"`
}

// What became of a backup's sealed part, as RestoredSecrets.State says it.
const (
	// SecretsNone: the backup holds no sealed part.
	SecretsNone = "none"
	// SecretsNotOpened: it does not open with this server's key for this account.
	SecretsNotOpened = "not_opened"
	SecretsOpened    = "opened"
)

// SecretsNotOpenedSentence is what Activity and the page say of a sealed part that does not open;
// no reason is given.
const SecretsNotOpenedSentence = "The passwords and certificates in this backup cannot be read on this server."

// RestoredSecrets is what the root service put back from the sealed part: per kind the names it
// set and those it did not, and the certificates it stored. Never a hash and never a key.
type RestoredSecrets struct {
	State        string                `json:"state"`
	FTP          PutBack               `json:"ftp"`
	Mail         PutBack               `json:"mail"`
	Databases    PutBack               `json:"databases"`
	Certificates []RestoredCertificate `json:"certificates"`
	// NotStored are the domains whose pair or request was in the backup and was not stored.
	NotStored []string `json:"not_stored"`
}

// PutBack names the sign-in names of one kind whose hash was set, and those that were in the
// backup and were not set: not on the server now, or not of the form the server writes.
type PutBack struct {
	Set    []string `json:"set"`
	NotSet []string `json:"not_set"`
}

// RestoredCertificate is what was stored for a domain: its pair with the pair's facts, and the
// text of its request, which is public, when a request was put back.
type RestoredCertificate struct {
	Domain  string           `json:"domain"`
	HasPair bool             `json:"has_pair"`
	Facts   CertificateFacts `json:"facts"`
	Request string           `json:"request"`
}

// RestoreResult is the answer of restore_backup.
type RestoreResult struct {
	Written RestoredFiles   `json:"written"`
	Secrets RestoredSecrets `json:"secrets"`
}

// ReadBackupManifest reads the manifest of a backup in the account's folder of backups: the
// bytes of its first entry, which must be panel.json of at most the manifest's cap. A file that is
// none answers CodeNotBackup.
func (client Client) ReadBackupManifest(ctx context.Context, fields BackupFileFields) ([]byte, error) {
	talk, first, err := client.converse(ctx, ReadBackupManifest, fields)
	if err != nil {
		return nil, err
	}
	content := &fileReader{ctx: ctx, talk: talk}
	defer content.Close()
	var header FileHeader
	if err := json.Unmarshal(first.Result, &header); err != nil {
		return nil, fmt.Errorf("read the root service's result: %w", err)
	}
	return io.ReadAll(content)
}

// StartRestoreBackup asks for a restore and returns once the root service took it, or with its
// refusal. Like a backup it ends with ctx.
func (client Client) StartRestoreBackup(ctx context.Context, fields RestoreBackupFields) (*LongJob, error) {
	if client.answerWait == 0 {
		client.answerWait = LongJobLineWait
	}
	talk, _, err := client.converse(ctx, RestoreBackup, fields)
	if err != nil {
		return nil, err
	}
	return &LongJob{talk: talk}, nil
}

// FinishRestore follows a restore to its end, as FinishBackup follows a backup.
func (job *LongJob) FinishRestore(ctx context.Context, onProgress func(BackupProgress) error) (RestoreResult, []string, error) {
	defer job.talk.close()
	line, err := job.follow(ctx, onProgress)
	if err != nil {
		return RestoreResult{}, nil, err
	}
	return resultOfLastLine[RestoreResult](line)
}
