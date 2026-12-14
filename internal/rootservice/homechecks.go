package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// The checks of the home operations: every field by its rule of package filerules, before the
// root service starts anything. The work itself is the account-work copy's (package accountwork).

const (
	maxFileBytes   = math.MaxInt32
	minIdleSeconds = 1
	maxIdleSeconds = 60
	// duplicatePrefix begins the name of the copy duplicate_file makes; the account-work copy
	// knows it too.
	duplicatePrefix = "copy-of-"
)

var (
	errIdleSeconds        = fmt.Errorf("idle_seconds is a number from %d to %d", minIdleSeconds, maxIdleSeconds)
	errHomeIsNoEntry      = errors.New("the home folder itself is not removed")
	errDestinationInside  = errors.New("the destination is a ticked folder or lies inside one")
	errDuplicateNameLong  = errors.New("the name of the copy would be longer than a name may be")
	errHomeOfAnotherOwner = errors.New("the home folder is not a folder of that account")
)

// homeRequest is a home operation that passed the root service's checks.
type homeRequest struct {
	operation rootapi.Operation
	username  string
	account   Account
	// home is the account's home folder as the copy opens it.
	home string
	// path names what the operation works on, for the log line.
	path string
	// fields are the checked fields, as the copy gets them.
	fields jsontext.Value
	// idle is how long a transfer may stand still; zero for an operation that sends no content.
	idle     time.Duration
	maxBytes int64
	// names are the ticked rows, the only names an outcome may give.
	names []string
}

// homeCheck reads and checks the fields of one home operation.
type homeCheck func(job *job, rawFields jsontext.Value) (homeRequest, error)

var homeChecks = map[rootapi.Operation]homeCheck{
	rootapi.ListFolder:           checking(checkListFolder),
	rootapi.ReadFile:             checking(checkReadFile),
	rootapi.WriteFile:            checking(checkWriteFile),
	rootapi.MakeFolder:           checking(checkEntry),
	rootapi.MakeFile:             checking(checkMakeFile),
	rootapi.RenameEntry:          checking(checkRenameEntry),
	rootapi.DuplicateFile:        checking(checkDuplicateFile),
	rootapi.CopyEntries:          checking(checkTransfer),
	rootapi.MoveEntries:          checking(checkTransfer),
	rootapi.DeleteEntries:        checking(checkEntries),
	rootapi.SetPermission:        checking(checkSetPermission),
	rootapi.RemoveEmptyFolder:    checking(checkRemoveEmptyFolder),
	rootapi.MakeAnonymousFolders: checking(checkMakeAnonymousFolders),
	rootapi.ReadBackupManifest:   checking(checkReadBackupManifest),
}

// checking reads the fields strictly into the operation's struct, checks them and then the
// account: a panel account whose home is a folder that belongs to it.
func checking[Fields any](check func(job *job, fields Fields) (homeRequest, error)) homeCheck {
	return func(job *job, rawFields jsontext.Value) (homeRequest, error) {
		fields, err := readFields[Fields](rawFields)
		if err != nil {
			return homeRequest{}, err
		}
		request, err := check(job, fields)
		if err != nil {
			return request, err
		}
		if request.account, err = job.homeAccount(request.username); err != nil {
			return request, err
		}
		request.fields, err = json.Marshal(fields)
		return request, err
	}
}

// homeAccount is the panel account whose home is a folder owned by it, looked at as root without
// following a link.
func (job *job) homeAccount(username string) (Account, error) {
	account, err := job.panelAccount(username)
	if err != nil {
		return Account{}, err
	}
	return account, job.checkHomeFolder(account)
}

func (job *job) checkHomeFolder(account Account) error {
	info, err := os.Lstat(job.path(account.Home))
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != account.Uid {
		return errHomeOfAnotherOwner
	}
	return nil
}

func checkListFolder(_ *job, fields rootapi.PathFields) (homeRequest, error) {
	return homeRequest{username: fields.Username, path: fields.Path}, filerules.CheckPath(fields.Path)
}

func checkReadFile(_ *job, fields rootapi.ReadFileFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: fields.Path, maxBytes: fields.MaxBytes}
	if err := filerules.CheckPath(fields.Path); err != nil {
		return request, err
	}
	if err := checkRange("max_bytes", fields.MaxBytes, 0, maxFileBytes); err != nil {
		return request, err
	}
	var err error
	request.idle, err = idleOf(fields.IdleSeconds)
	return request, err
}

// checkReadBackupManifest takes a backup by the name 111 lists it under; the copy reads the
// manifest within its cap and may stand still while it unpacks it.
func checkReadBackupManifest(_ *job, fields rootapi.BackupFileFields) (homeRequest, error) {
	request := homeRequest{
		username: fields.Username, path: path.Join(backuprules.Folder, fields.File),
		maxBytes: backupfile.MaxManifestBytes, idle: maxIdleSeconds * time.Second,
	}
	return request, checkBackupFileName(fields.File)
}

func checkWriteFile(_ *job, fields rootapi.WriteFileFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: path.Join(fields.Folder, fields.Name), maxBytes: fields.MaxBytes}
	if err := checkFolderAndName(fields.Folder, fields.Name); err != nil {
		return request, err
	}
	if err := checkRange("max_bytes", fields.MaxBytes, 1, maxFileBytes); err != nil {
		return request, err
	}
	var err error
	request.idle, err = idleOf(fields.IdleSeconds)
	return request, err
}

func checkEntry(_ *job, fields rootapi.EntryFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: path.Join(fields.Folder, fields.Name)}
	return request, checkFolderAndName(fields.Folder, fields.Name)
}

func checkMakeFile(_ *job, fields rootapi.MakeFileFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: path.Join(fields.Folder, fields.Name)}
	return request, checkFolderAndName(fields.Folder, fields.Name)
}

func checkDuplicateFile(job *job, fields rootapi.EntryFields) (homeRequest, error) {
	request, err := checkEntry(job, fields)
	if err != nil {
		return request, err
	}
	if !filerules.IsFileName(duplicatePrefix + fields.Name) {
		return request, errDuplicateNameLong
	}
	return request, nil
}

func checkRenameEntry(_ *job, fields rootapi.RenameFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: path.Join(fields.Folder, fields.Name)}
	if err := checkFolderAndName(fields.Folder, fields.Name); err != nil {
		return request, err
	}
	return request, filerules.CheckFileName(fields.NewName)
}

func checkEntries(_ *job, fields rootapi.EntriesFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: fields.Folder, names: fields.Names}
	return request, checkTicked(fields.Folder, fields.Names)
}

func checkSetPermission(_ *job, fields rootapi.PermissionFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: fields.Folder, names: fields.Names}
	if err := checkTicked(fields.Folder, fields.Names); err != nil {
		return request, err
	}
	_, err := filerules.ParsePermission(fields.Mode)
	return request, err
}

func checkTransfer(_ *job, fields rootapi.TransferFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: fields.Folder, names: fields.Names}
	if err := checkTicked(fields.Folder, fields.Names); err != nil {
		return request, err
	}
	if err := filerules.CheckPath(fields.To); err != nil {
		return request, err
	}
	for _, name := range fields.Names {
		if isSameOrInside(fields.To, path.Join(fields.Folder, name)) {
			return request, errDestinationInside
		}
	}
	return request, nil
}

func checkRemoveEmptyFolder(_ *job, fields rootapi.PathFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: fields.Path}
	if fields.Path == "" {
		return request, errHomeIsNoEntry
	}
	return request, filerules.CheckPath(fields.Path)
}

// checkMakeAnonymousFolders also wants the root service's record of the domain under this
// username: the folders are made for a domain of this account only.
func checkMakeAnonymousFolders(job *job, fields rootapi.AnonymousFoldersFields) (homeRequest, error) {
	request := homeRequest{username: fields.Username, path: fields.Domain}
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return request, err
	}
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return request, err
	}
	return request, job.checkDomainIsTheAccounts(fields.Username, fields.Domain)
}

func checkFolderAndName(folder, name string) error {
	if err := filerules.CheckPath(folder); err != nil {
		return err
	}
	return filerules.CheckFileName(name)
}

func checkTicked(folder string, names []string) error {
	if err := filerules.CheckPath(folder); err != nil {
		return err
	}
	return filerules.CheckTickedNames(names)
}

func checkRange(member string, number, lowest, highest int64) error {
	if number < lowest || number > highest {
		return fmt.Errorf("%s is a number from %d to %d", member, lowest, highest)
	}
	return nil
}

func idleOf(seconds int) (time.Duration, error) {
	if seconds < minIdleSeconds || seconds > maxIdleSeconds {
		return 0, errIdleSeconds
	}
	return time.Duration(seconds) * time.Second, nil
}

// isSameOrInside says whether a path is the folder or lies in it, by the names alone.
func isSameOrInside(candidate, folder string) bool {
	return candidate == folder || strings.HasPrefix(candidate, folder+"/")
}
