// Package accountwork is what the account-work copy of panel-root does for a home operation: the
// work of the file manager in one account's home folder. The root service has checked the request
// and starts the copy as the account, with no other group; the copy reaches every file through an
// os.Root of the home, so a path with ".." or a link that leads out, or that has an absolute
// target, leads nowhere, and the kernel refuses whatever the account itself could not do.
//
// Each task is a function over the *os.Root and the task's fields, so the tests run them as their
// own user in a temporary folder. The copy answers with the codes of package rootapi and never
// with a sentence: it runs as the account, and its word is the account's.
package accountwork

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"

	"serverpanel/internal/rootapi"
)

const rootUid = 0

// Run is the whole of the copy for one home operation: it reads the task, does it as the user it
// runs as and answers, all on the lines of a conversation. An error is returned only when the
// conversation itself broke; a refused task is an answer.
func Run(input io.Reader, output io.Writer) error {
	if err := becomeUndumpable(); err != nil {
		return err
	}
	return serve(input, output, os.Getuid())
}

// becomeUndumpable is the copy's first step: from here on the kernel lets no other process of the
// account attach to it, read its memory or open its pipes through /proc, although they run as the
// same user.
func becomeUndumpable() error {
	const notDumpable = 0
	_, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, notDumpable, 0)
	if errno != 0 {
		return fmt.Errorf("prctl PR_SET_DUMPABLE: %w", errno)
	}
	return nil
}

// serve takes the uid from its caller, so that a test can give a task for another uid.
func serve(input io.Reader, output io.Writer, ownUid int) error {
	lines := rootapi.NewLines(input, output)
	var task rootapi.HomeTask
	if err := lines.Read(&task); err != nil {
		return errors.Join(fmt.Errorf("no task: %w", err), refuse(lines, rootapi.CodeFailed))
	}
	if err := checkRunsAs(ownUid, task.Uid); err != nil {
		return errors.Join(err, refuse(lines, rootapi.CodeDenied))
	}
	home, err := os.OpenRoot(task.Home)
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	defer home.Close()
	return do(home, task, lines, input)
}

// checkRunsAs keeps the copy from working with rights the task is not about: root's, when
// something started it without the account's ids, or another account's.
func checkRunsAs(ownUid int, taskUid uint32) error {
	if ownUid == rootUid {
		return errors.New("home work is not done as root")
	}
	if uint32(ownUid) != taskUid {
		return fmt.Errorf("home work for uid %d is not done as uid %d", taskUid, ownUid)
	}
	return nil
}

// do runs the task. The conversations read and write lines as they go; every other task answers
// with one line when it is done.
func do(home *os.Root, task rootapi.HomeTask, lines *rootapi.Lines, input io.Reader) error {
	switch task.Operation {
	case rootapi.WriteFile:
		fields, err := fieldsOf[rootapi.WriteFileFields](task)
		if err != nil {
			return errors.Join(err, refuse(lines, rootapi.CodeFailed))
		}
		return writeFile(home, fields, lines)
	case rootapi.ReadFile:
		fields, err := fieldsOf[rootapi.ReadFileFields](task)
		if err != nil {
			return errors.Join(err, refuse(lines, rootapi.CodeFailed))
		}
		return readFile(untilInputCloses(input), home, fields, lines)
	case rootapi.ListFolder:
		fields, err := fieldsOf[rootapi.PathFields](task)
		if err != nil {
			return errors.Join(err, refuse(lines, rootapi.CodeFailed))
		}
		return listFolder(untilInputCloses(input), home, fields, lines)
	case rootapi.CreateBackup:
		fields, err := fieldsOf[rootapi.CreateBackupFields](task)
		if err != nil {
			return errors.Join(err, refuse(lines, rootapi.CodeFailed))
		}
		return createBackup(input, home, fields, lines)
	case rootapi.RestoreBackup:
		work, err := fieldsOf[rootapi.RestoreWork](task)
		if err != nil {
			return errors.Join(err, refuse(lines, rootapi.CodeFailed))
		}
		return restoreBackup(input, home, work, lines)
	case rootapi.ExportDatabase, rootapi.ImportDatabase:
		fields, err := fieldsOf[rootapi.DatabaseJobFields](task)
		if err != nil {
			return errors.Join(err, refuse(lines, rootapi.CodeFailed))
		}
		if task.Operation == rootapi.ExportDatabase {
			return exportDatabase(input, home, fields, lines)
		}
		return importDatabase(input, home, fields, lines)
	case rootapi.ReadBackupManifest:
		fields, err := fieldsOf[rootapi.BackupFileFields](task)
		if err != nil {
			return errors.Join(err, refuse(lines, rootapi.CodeFailed))
		}
		return readBackupManifest(home, fields, lines)
	}
	result, err := doOneLineTask(untilInputCloses(input), home, task)
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	return lines.Write(answerWith(result))
}

func doOneLineTask(ctx context.Context, home *os.Root, task rootapi.HomeTask) (result any, err error) {
	switch task.Operation {
	case rootapi.MakeFolder:
		return change(task, func(fields rootapi.EntryFields) error { return makeFolder(home, fields) })
	case rootapi.MakeFile:
		return change(task, func(fields rootapi.MakeFileFields) error { return makeFile(home, fields) })
	case rootapi.RenameEntry:
		return change(task, func(fields rootapi.RenameFields) error { return renameEntry(home, fields) })
	case rootapi.DuplicateFile:
		return change(task, func(fields rootapi.EntryFields) error { return duplicateFile(ctx, home, fields) })
	case rootapi.RemoveEmptyFolder:
		return change(task, func(fields rootapi.PathFields) error { return removeEmptyFolder(home, fields) })
	case rootapi.MakeAnonymousFolders:
		return change(task, func(fields rootapi.AnonymousFoldersFields) error { return makeAnonymousFolders(home, fields) })
	case rootapi.CopyEntries:
		return report(task, func(fields rootapi.TransferFields) (rootapi.Outcome, error) { return copyEntries(ctx, home, fields) })
	case rootapi.MoveEntries:
		return report(task, func(fields rootapi.TransferFields) (rootapi.Outcome, error) { return moveEntries(ctx, home, fields) })
	case rootapi.DeleteEntries:
		return report(task, func(fields rootapi.EntriesFields) (rootapi.Outcome, error) { return deleteEntries(ctx, home, fields) })
	case rootapi.SetPermission:
		return report(task, func(fields rootapi.PermissionFields) (rootapi.Outcome, error) {
			return setPermission(ctx, home, fields)
		})
	}
	return nil, errors.New("unknown home work")
}

func change[Fields any](task rootapi.HomeTask, work func(Fields) error) (any, error) {
	fields, err := fieldsOf[Fields](task)
	if err != nil {
		return nil, err
	}
	return nil, work(fields)
}

func report[Fields any](task rootapi.HomeTask, work func(Fields) (rootapi.Outcome, error)) (any, error) {
	fields, err := fieldsOf[Fields](task)
	if err != nil {
		return nil, err
	}
	return work(fields)
}

// fieldsOf reads the fields of the task into the struct of its operation, as strictly as the
// root service read them.
func fieldsOf[Fields any](task rootapi.HomeTask) (Fields, error) {
	var fields Fields
	err := json.Unmarshal(task.Fields, &fields, json.RejectUnknownMembers(true))
	return fields, err
}

// untilInputCloses returns a context that ends when the root service closes the copy's input,
// which is how it stops an operation. Nothing else comes on the input once the task is read.
func untilInputCloses(input io.Reader) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		io.Copy(io.Discard, input)
		cancel()
	}()
	return ctx
}

// answerWith is the answer of work that is done: a result, or nothing for work that changes.
func answerWith(result any) rootapi.Answer {
	if result == nil {
		return rootapi.Answer{OK: true}
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return rootapi.Answer{Error: rootapi.CodeFailed}
	}
	return rootapi.Answer{OK: true, Result: encoded}
}

func refuse(lines *rootapi.Lines, code string) error {
	return lines.Write(rootapi.Answer{Error: code})
}
