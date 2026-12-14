package rootapi

import (
	"context"
	"time"
)

// The storage operations make and remove the key the panel signs in to a backup storage with,
// and do one transfer there: a check, a send of a run's file, or a removal of files. A transfer
// runs in a unit of its own as panel-backup and is waited for. Every rule of their fields is
// package backuprules' and, for the host, the port and the host key lines, package deployrules'.
// One of them that is not done answers with a code alone in Error and the reason in Output, as
// the deploy operations do: CodeInvalid, CodeUnreachable when transfers are not installed,
// CodeMissing when the storage's key or a run's file is gone, CodeBusy while another transfer
// runs, and CodeFailed when sftp failed, with its last lines in Output.

// TransferAnswerWait is how long the web part waits for the answer of a transfer: the root
// service gives the transfer unit 21660 seconds.
const TransferAnswerWait = 21670 * time.Second

// StorageKeyFields are the fields of make_storage_key. Replace removes the key there is and
// makes a new one.
type StorageKeyFields struct {
	Storage int64 `json:"storage"`
	Replace bool  `json:"replace"`
}

// StorageNumberFields are the fields of remove_storage_key.
type StorageNumberFields struct {
	Storage int64 `json:"storage"`
}

// StorageFields are the fields of check_storage, and of every transfer: where the storage is,
// whom the panel signs in as, its folder and its host key lines.
type StorageFields struct {
	Storage int64    `json:"storage"`
	Host    string   `json:"host"`
	Port    int      `json:"port"`
	User    string   `json:"user"`
	Folder  string   `json:"folder"`
	Keys    []string `json:"keys"`
}

// SendBackupFields are the fields of send_backup: the storage, and the run's file of an account.
type SendBackupFields struct {
	StorageFields
	Run      string `json:"run"`
	Username string `json:"username"`
}

// StoredFile is a run's file of an account at a storage.
type StoredFile struct {
	Run      string `json:"run"`
	Username string `json:"username"`
}

// RemoveStoredFields are the fields of remove_stored: the storage and its files to remove.
type RemoveStoredFields struct {
	StorageFields
	Files []StoredFile `json:"files"`
}

// RunFields are the fields of remove_run.
type RunFields struct {
	Run string `json:"run"`
}

// MakeStorageKey makes the key of a storage when there is none, or a new one with Replace, and
// answers its public half in the form make_deploy_key does.
func (client Client) MakeStorageKey(ctx context.Context, fields StorageKeyFields) (DeployKey, []string, error) {
	return changeAndRead[DeployKey](ctx, client, MakeStorageKey, fields)
}

// RemoveStorageKey removes the key of a storage; one that is not there is no error.
func (client Client) RemoveStorageKey(ctx context.Context, fields StorageNumberFields) ([]string, error) {
	return client.change(ctx, RemoveStorageKey, fields)
}

// CheckStorage signs in to the storage, makes its folder and lists it.
func (client Client) CheckStorage(ctx context.Context, fields StorageFields) ([]string, error) {
	return client.waitingForTransfer().change(ctx, CheckStorage, fields)
}

// SendBackup sends a run's file of an account to the storage, and removes it here once the send
// ended well.
func (client Client) SendBackup(ctx context.Context, fields SendBackupFields) ([]string, error) {
	return client.waitingForTransfer().change(ctx, SendBackup, fields)
}

// RemoveStored removes files at the storage; one that is not there is no error.
func (client Client) RemoveStored(ctx context.Context, fields RemoveStoredFields) ([]string, error) {
	return client.waitingForTransfer().change(ctx, RemoveStored, fields)
}

// waitingForTransfer is the client for a transfer, which waits for the transfer unit.
func (client Client) waitingForTransfer() Client {
	if client.answerWait == 0 {
		client.answerWait = TransferAnswerWait
	}
	return client
}

// RemoveRun removes a run's folder with its files from the server; one that is not there is no
// error.
func (client Client) RemoveRun(ctx context.Context, fields RunFields) ([]string, error) {
	return client.change(ctx, RemoveRun, fields)
}
