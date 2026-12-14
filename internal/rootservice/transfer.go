package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

// This file holds the transfers to a backup storage: check_storage, send_backup and
// remove_stored. Each is one run of OpenSSH's sftp with a batch file, as panel-backup in the
// transfer unit, which has the network the root service's unit lacks. The root service writes
// the storage's ssh_config, its known_hosts and the batch into the request folder, starts the
// unit and reads what sftp wrote, which is the other server's text.
//
// A transfer takes the transfer lock first; one that finds it taken is answered busy, since a
// send can run for hours. Inside it, it takes the one-operation lock twice, once to check and
// prepare and once to take the result, and gives it back while the unit runs, so the other
// operations are served meanwhile. Nothing takes the transfer lock while it holds the
// one-operation lock.

const (
	// transferRunLimit is how long systemctl start may wait for the transfer unit, which stops
	// sftp after 21600 seconds.
	transferRunLimit    = 21660 * time.Second
	transferRequestMode = 0o640

	storageSSHConfigName  = "ssh_config"
	storageKnownHostsName = "known_hosts"
	transferBatchName     = "batch"
	// storageHostAlias is the one host of a storage's ssh_config, which the unit's sftp names.
	storageHostAlias = "storage"
	partSuffix       = ".part"
)

var (
	errTransferRuns       = errors.New("another transfer to a backup storage runs")
	errNoStorageKey       = errors.New("the storage has no key")
	errNoRunFile          = errors.New("the run has no file of that account")
	errNoStoredFiles      = fmt.Errorf("a removal names 1 to %d files", backuprules.MaxStoredFiles)
	errNoRun              = errors.New("a run is named YYYYMMDD-HHMMSS")
	errTransferUnitFailed = errors.New("the transfer failed")
)

// storageSSHConfig is the whole ssh_config of a storage: nothing of root's or panel-backup's own
// configuration is read beside it.
const storageSSHConfig = `Host ` + storageHostAlias + `
    HostName %s
    Port %d
    User %s
    IdentityFile %s
    IdentitiesOnly yes
    IdentityAgent none
    BatchMode yes
    StrictHostKeyChecking yes
    UserKnownHostsFile ` + transferFolder + "/" + storageKnownHostsName + `
    GlobalKnownHostsFile /dev/null
    PreferredAuthentications publickey
    ForwardAgent no
    ControlPath none
    UpdateHostKeys no
    CheckHostIP no
    ConnectTimeout 15
    ServerAliveInterval 15
    ServerAliveCountMax 4
`

// transferOrder is what one transfer is to do.
type transferOrder struct {
	sshConfig  string
	knownHosts string
	batch      string
	// sent is the run's file that a send removes here once it ended well; empty for the other
	// transfers.
	sent string
	// needsNoTransfer is a removal on a server without transfers, where nothing can have been sent.
	needsNoTransfer bool
}

// transferOperation checks a request of a transfer and returns what the transfer is to do.
type transferOperation func(job *job, fields jsontext.Value) (transferOrder, error)

// transferOperations are the operations that start the transfer unit. The server serves them
// beside operateOneAtATime.
var transferOperations = map[rootapi.Operation]transferOperation{
	rootapi.CheckStorage: transferring((*job).orderCheck),
	rootapi.SendBackup:   transferring((*job).orderSend),
	rootapi.RemoveStored: transferring((*job).orderRemoval),
}

func transferring[Fields any](order func(*job, Fields) (transferOrder, error)) transferOperation {
	return func(job *job, rawFields jsontext.Value) (transferOrder, error) {
		fields, err := readFields[Fields](rawFields)
		if err != nil {
			return transferOrder{}, err
		}
		return order(job, fields)
	}
}

// operateTransfer runs a transfer as the lines at the top of this file say.
func (server *Server) operateTransfer(request rootapi.Request, order transferOperation) rootapi.Answer {
	job := server.newJob()
	err := server.transfer(job, request, order)
	return server.answerOf(job, request, nil, err)
}

func (server *Server) transfer(job *job, request rootapi.Request, order transferOperation) error {
	if !server.transferLock.TryLock() {
		return withCode(rootapi.CodeBusy, errTransferRuns)
	}
	defer server.transferLock.Unlock()
	var ordered transferOrder
	var err error
	server.alone(func() {
		if ordered, err = order(job, request.Fields); err != nil {
			err = invalidUnlessCoded(err)
			return
		}
		if !ordered.needsNoTransfer {
			err = job.prepareTransfer(ordered)
		}
	})
	if err != nil || ordered.needsNoTransfer {
		return err
	}
	// What systemctl says of a failed run points at the server's journal; sftp's own output is
	// what the answer gives.
	_, runErr := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"start", transferUnit}, Timeout: transferRunLimit})
	server.alone(func() { err = job.takeTransferResult(ordered, runErr) })
	return err
}

func (job *job) orderCheck(fields rootapi.StorageFields) (transferOrder, error) {
	levels, knownHosts, err := job.checkStorage(fields)
	if err != nil {
		return transferOrder{}, err
	}
	folder := levels[len(levels)-1]
	return newTransferOrder(fields, knownHosts, makeFolderLines(levels)+"ls "+folder+"\n"), nil
}

func (job *job) orderSend(fields rootapi.SendBackupFields) (transferOrder, error) {
	if !backuprules.IsRun(fields.Run) {
		return transferOrder{}, errNoRun
	}
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return transferOrder{}, err
	}
	levels, knownHosts, err := job.checkStorage(fields.StorageFields)
	if err != nil {
		return transferOrder{}, err
	}
	file := runFile(fields.Run, fields.Username)
	if err := job.checkRegularFileIsThere(file, errNoRunFile); err != nil {
		return transferOrder{}, err
	}
	stored := levels[len(levels)-1] + "/" + backuprules.StoredName(fields.Run, fields.Username)
	batch := makeFolderLines(levels) +
		"put " + file + " " + stored + partSuffix + "\n" +
		"rename " + stored + partSuffix + " " + stored + "\n"
	order := newTransferOrder(fields.StorageFields, knownHosts, batch)
	order.sent = file
	return order, nil
}

// orderRemoval removes each file with -rm, so a file that is gone already passes.
func (job *job) orderRemoval(fields rootapi.RemoveStoredFields) (transferOrder, error) {
	if len(fields.Files) == 0 || len(fields.Files) > backuprules.MaxStoredFiles {
		return transferOrder{}, errNoStoredFiles
	}
	for _, file := range fields.Files {
		if !backuprules.IsRun(file.Run) {
			return transferOrder{}, errNoRun
		}
		if err := rootapi.ValidUsername(file.Username); err != nil {
			return transferOrder{}, err
		}
	}
	levels, knownHosts, err := checkStorageFields(fields.StorageFields)
	if err != nil {
		return transferOrder{}, err
	}
	isInstalled, err := job.areTransfersInstalled()
	if err != nil {
		return transferOrder{}, withCode(rootapi.CodeUnreachable, err)
	}
	if !isInstalled {
		return transferOrder{needsNoTransfer: true}, nil
	}
	if err := job.checkStorageKeyIsThere(fields.Storage); err != nil {
		return transferOrder{}, err
	}
	var batch strings.Builder
	for _, file := range fields.Files {
		batch.WriteString("-rm " + levels[len(levels)-1] + "/" + backuprules.StoredName(file.Run, file.Username) + "\n")
	}
	return newTransferOrder(fields.StorageFields, knownHosts, batch.String()), nil
}

// checkStorage checks the fields of a storage, that transfers are installed and that the storage
// has its key. It returns the levels of the storage's folder and its known_hosts.
func (job *job) checkStorage(fields rootapi.StorageFields) (folderLevels []string, knownHosts string, err error) {
	if folderLevels, knownHosts, err = checkStorageFields(fields); err != nil {
		return nil, "", err
	}
	if err := job.checkTransfersAreInstalled(); err != nil {
		return nil, "", err
	}
	return folderLevels, knownHosts, job.checkStorageKeyIsThere(fields.Storage)
}

// checkStorageFields checks every field of a storage by its rule. The host, the port and the key
// lines are a git server's, so known_hosts is written for a storage as for the git servers.
func checkStorageFields(fields rootapi.StorageFields) (folderLevels []string, knownHosts string, err error) {
	if err := checkStorageNumber(fields.Storage); err != nil {
		return nil, "", err
	}
	if knownHosts, err = knownHostsOf([]rootapi.GitHost{{Host: fields.Host, Port: fields.Port, Keys: fields.Keys}}); err != nil {
		return nil, "", err
	}
	if err := backuprules.CheckStorageUser(fields.User); err != nil {
		return nil, "", err
	}
	if folderLevels, err = backuprules.StorageFolderLevels(fields.Folder); err != nil {
		return nil, "", err
	}
	return folderLevels, knownHosts, nil
}

func newTransferOrder(fields rootapi.StorageFields, knownHosts, batch string) transferOrder {
	return transferOrder{
		sshConfig:  fmt.Sprintf(storageSSHConfig, fields.Host, fields.Port, fields.User, storageKeyFile(fields.Storage)),
		knownHosts: knownHosts,
		batch:      batch,
	}
}

// makeFolderLines makes each level of the storage's folder in turn; the "-" lets one that is
// there already pass.
func makeFolderLines(levels []string) string {
	var lines strings.Builder
	for _, level := range levels {
		lines.WriteString("-mkdir " + level + "\n")
	}
	return lines.String()
}

// runFile is the file of an account in a run's folder.
func runFile(run, username string) string {
	return runsFolder + "/" + run + "/" + username + backuprules.BackupEnding
}

func (job *job) checkStorageKeyIsThere(storage int64) error {
	return job.checkRegularFileIsThere(storageKeyFile(storage), errNoStorageKey)
}

// checkRegularFileIsThere answers missing when the file is not a regular file, looked at without
// following a link.
func (job *job) checkRegularFileIsThere(file string, missing error) error {
	info, err := os.Lstat(job.path(file))
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return withCode(rootapi.CodeMissing, missing)
	}
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if !info.Mode().IsRegular() {
		return withCode(rootapi.CodeMissing, missing)
	}
	return nil
}

// prepareTransfer leaves the request alone in the request folder: the three files, root's with
// the group panel-backup, and no output of an earlier transfer.
func (job *job) prepareTransfer(order transferOrder) error {
	if err := job.checkUnitIsIdle(transferUnit, errTransferRuns); err != nil {
		return err
	}
	if err := job.makeFolderWhenMissing(transferFolder, serverBackupsFolderMode, backupUser); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	files := map[string]string{storageSSHConfigName: order.sshConfig, storageKnownHostsName: order.knownHosts, transferBatchName: order.batch}
	for name, content := range files {
		if err := job.replaceGroupFile(transferFolder+"/"+name, []byte(content), transferRequestMode, backupUser); err != nil {
			return withCode(rootapi.CodeFailed, err)
		}
	}
	if err := os.Remove(job.path(transferFolder + "/" + unitOutputFileName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return withCode(rootapi.CodeFailed, err)
	}
	return nil
}

// takeTransferResult answers how the transfer ended. One that failed answers with sftp's last
// lines; a send that ended well removes the run's file here.
func (job *job) takeTransferResult(order transferOrder, runErr error) error {
	if runErr != nil {
		content, err := job.readUnitOutput(transferFolder)
		if err != nil {
			job.say("the output of the transfer was not read: %v", err)
		}
		job.sayOutputOf([]byte(content))
		return withCode(rootapi.CodeFailed, fmt.Errorf("%w: %v", errTransferUnitFailed, runErr))
	}
	if order.sent == "" {
		return nil
	}
	if err := os.Remove(job.path(order.sent)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("sent and removed %q", order.sent)
	return nil
}
