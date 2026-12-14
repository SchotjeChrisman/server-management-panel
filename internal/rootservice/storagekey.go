package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"

	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
)

// This file holds make_storage_key and remove_storage_key: the key the panel signs in to a backup
// storage with. Root makes it with ssh-keygen and gives it to panel-backup, the one user that
// runs sftp; the private half never leaves this server.

// The server's own backups, which the install step makes: the runs, the keys of the storages
// and the folder a transfer is handed its request in. Transfers are installed while sftp, the
// transfer unit's file and this folder are there.
const (
	serverBackupsFolder = "/var/lib/server-panel-backups"
	storageKeysFolder   = serverBackupsFolder + "/keys"
	transferFolder      = serverBackupsFolder + "/request"
	runsFolder          = serverBackupsFolder + "/runs"
	sftpProgram         = "/usr/bin/sftp"
	transferUnit        = "server-panel-transfer.service"
	transferUnitFile    = "/etc/systemd/system/" + transferUnit
	// backupUser runs sftp and nothing else; its group reads the server's backups.
	backupUser = "panel-backup"

	serverBackupsFolderMode fs.FileMode = 0o750
	storageKeyMode          fs.FileMode = 0o600
	publicKeySuffix                     = ".pub"

	// Storage 1 is "This server", which has no key; the others are numbered up to SQLite's
	// largest 32-bit row number.
	minStorageNumber = 2
	maxStorageNumber = 2147483647
)

var (
	errTransfersNotInstalled = errors.New("transfers to backup storages are not installed on this server")
	errNoStorageNumber       = fmt.Errorf("a storage is a number from %d to %d", minStorageNumber, maxStorageNumber)
)

func checkStorageNumber(storage int64) error {
	if storage < minStorageNumber || storage > maxStorageNumber {
		return errNoStorageNumber
	}
	return nil
}

func storageKeyFile(storage int64) string {
	return storageKeysFolder + "/" + strconv.FormatInt(storage, 10)
}

func (job *job) checkTransfersAreInstalled() error {
	isInstalled, err := job.areTransfersInstalled()
	if err != nil {
		return withCode(rootapi.CodeUnreachable, err)
	}
	if !isInstalled {
		return withCode(rootapi.CodeUnreachable, errTransfersNotInstalled)
	}
	return nil
}

func (job *job) areTransfersInstalled() (bool, error) {
	for _, path := range []string{sftpProgram, sshKeygenProgram, transferUnitFile, serverBackupsFolder} {
		isThere, err := exists(job.path(path))
		if err != nil || !isThere {
			return false, err
		}
	}
	return true, nil
}

func (job *job) makeStorageKey(fields rootapi.StorageKeyFields) (jsontext.Value, error) {
	if err := checkStorageNumber(fields.Storage); err != nil {
		return nil, err
	}
	if err := job.checkTransfersAreInstalled(); err != nil {
		return nil, err
	}
	if err := job.makeFolderWhenMissing(storageKeysFolder, serverBackupsFolderMode, backupUser); err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	if fields.Replace {
		if err := job.removeStorageKeyFiles(fields.Storage); err != nil {
			return nil, withCode(rootapi.CodeFailed, err)
		}
	}
	key, err := job.storageKeyMadeWhenMissing(fields.Storage)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	job.say("the key of storage %d is there", fields.Storage)
	return json.Marshal(key)
}

// storageKeyMadeWhenMissing runs ssh-keygen as root when the storage has no key, gives the key to
// panel-backup with mode 0600 and returns its public half, read back from the .pub file beside it.
func (job *job) storageKeyMadeWhenMissing(storage int64) (rootapi.DeployKey, error) {
	key := job.path(storageKeyFile(storage))
	isThere, err := exists(key)
	if err != nil {
		return rootapi.DeployKey{}, err
	}
	if !isThere {
		comment := "server-panel backup storage " + strconv.FormatInt(storage, 10)
		if err := job.run(Command{Program: sshKeygenProgram, Arguments: []string{"-q", "-t", "ed25519", "-N", "", "-C", comment, "-f", key}}); err != nil {
			return rootapi.DeployKey{}, err
		}
	}
	// ssh-keygen made it with the group of the root service's unit.
	if err := job.system.SetOwner(key, backupUser); err != nil {
		return rootapi.DeployKey{}, err
	}
	if err := os.Chmod(key, storageKeyMode); err != nil {
		return rootapi.DeployKey{}, err
	}
	keys, err := os.OpenRoot(job.path(storageKeysFolder))
	if err != nil {
		return rootapi.DeployKey{}, err
	}
	defer keys.Close()
	publicKey, err := readPublicKey(keys, strconv.FormatInt(storage, 10)+publicKeySuffix)
	if err != nil {
		return rootapi.DeployKey{}, err
	}
	if _, err := deployrules.ParseDeployKey(publicKey.PublicKey); err != nil {
		return rootapi.DeployKey{}, err
	}
	return publicKey, nil
}

func (job *job) removeStorageKey(fields rootapi.StorageNumberFields) error {
	if err := checkStorageNumber(fields.Storage); err != nil {
		return err
	}
	if err := job.removeStorageKeyFiles(fields.Storage); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("removed the key of storage %d", fields.Storage)
	return nil
}

// removeStorageKeyFiles removes the key of a storage and its public half; what is not there is
// fine.
func (job *job) removeStorageKeyFiles(storage int64) error {
	for _, file := range []string{storageKeyFile(storage), storageKeyFile(storage) + publicKeySuffix} {
		if err := os.Remove(job.path(file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
