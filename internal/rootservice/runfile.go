package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"syscall"

	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

// This file holds what create_backup does for a run of the server's backups: the copy sends the
// archive as data lines, and the root service writes them to runs/<run>/<username>.tar.gz
// through a temporary name that is renamed once the copy's result came. The run's folder and
// the file belong to root with the group panel-backup, which sends them to a storage. And
// remove_run, which takes a run's folder away.

const (
	runFileMode        fs.FileMode = 0o640
	runTemporarySuffix             = ".tmp"
)

var errRunsNotInstalled = errors.New("the folder of the server's backups is not there; run the install step of backups")

// runBackupFile is the file of an account in a run's folder while it is written.
type runBackupFile struct {
	file *os.File
	// temporary and final are paths for this job, final the run's file of the account.
	temporary string
	final     string
	floor     *backuprules.FloorWriter
	written   int64
}

// statfsBlocks asks the filesystem a path lies on how many blocks it has free for an unprivileged
// user and how many in all, as the free-space floor counts them.
func statfsBlocks(path string) (available, total uint64, err error) {
	var facts syscall.Statfs_t
	if err := syscall.Statfs(path, &facts); err != nil {
		return 0, 0, err
	}
	return facts.Bavail, facts.Blocks, nil
}

// createRunFile makes the run's folder when it is missing and opens the temporary file of the
// account in it. freeBlocks reaches the machine; the tests give a stand-in.
func (job *job) createRunFile(run, username string, freeBlocks func(path string) (available, total uint64, err error)) (*runBackupFile, error) {
	isInstalled, err := exists(job.path(serverBackupsFolder))
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	if !isInstalled {
		return nil, withCode(rootapi.CodeUnreachable, errRunsNotInstalled)
	}
	for _, folder := range []string{runsFolder, runsFolder + "/" + run} {
		if err := job.makeFolderWhenMissing(folder, serverBackupsFolderMode, backupUser); err != nil {
			return nil, withCode(rootapi.CodeFailed, err)
		}
	}
	folder := job.path(runsFolder + "/" + run)
	written := &runBackupFile{temporary: folder + "/." + username + runTemporarySuffix, final: job.path(runFile(run, username))}
	written.file, err = os.OpenFile(written.temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, runFileMode)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	written.floor = backuprules.NewFloorWriter(written.file, func() (bool, error) {
		available, total, err := freeBlocks(folder)
		return backuprules.IsBelowFloor(available, total), err
	})
	return written, nil
}

// write writes one data line of the copy, within the free-space floor.
func (written *runBackupFile) write(piece []byte) error {
	count, err := written.floor.Write(piece)
	written.written += int64(count)
	switch {
	case errors.Is(err, backuprules.ErrBelowFloor):
		return withCode(rootapi.CodeLowSpace, err)
	case errors.Is(err, syscall.ENOSPC), errors.Is(err, syscall.EDQUOT):
		return withCode(rootapi.CodeDiskFull, err)
	case err != nil:
		return withCode(rootapi.CodeFailed, err)
	}
	return nil
}

// keep gives the whole file its mode and group and its name in the run.
func (written *runBackupFile) keep(job *job) error {
	err := errors.Join(written.file.Close(), os.Chmod(written.temporary, runFileMode), job.system.SetGroup(written.temporary, backupUser))
	if err == nil {
		err = os.Rename(written.temporary, written.final)
	}
	if err != nil {
		return withCode(rootapi.CodeFailed, errors.Join(err, written.discard()))
	}
	return nil
}

// discard removes what was written: no half backup ever stands under a run's file name.
func (written *runBackupFile) discard() error {
	written.file.Close()
	if err := os.Remove(written.temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (job *job) removeRun(fields rootapi.RunFields) error {
	if !backuprules.IsRun(fields.Run) {
		return withCode(rootapi.CodeInvalid, errNoRun)
	}
	runs, err := os.OpenRoot(job.path(runsFolder))
	if errors.Is(err, fs.ErrNotExist) {
		job.say("there is no run %s", fields.Run)
		return nil
	}
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	defer runs.Close()
	if err := runs.RemoveAll(fields.Run); err != nil {
		return withCode(rootapi.CodeFailed, fmt.Errorf("remove the run %s: %w", fields.Run, err))
	}
	job.say("removed the run %s", fields.Run)
	return nil
}
