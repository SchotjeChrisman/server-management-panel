package accountwork

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// The work on ticked rows of one folder. Each row is done or named with a code; the work stops at
// the first row after the root service stopped it.

// moveEntries moves the rows into another folder, never over a name that is there. A move is a
// rename, so it stays on one file system.
func moveEntries(ctx context.Context, home *os.Root, fields rootapi.TransferFields) (rootapi.Outcome, error) {
	if err := checkIsFolder(home, fields.To); err != nil {
		return rootapi.Outcome{}, err
	}
	return eachRow(ctx, fields.Names, func(name string) error {
		source := path.Join(fields.Folder, name)
		target := path.Join(fields.To, name)
		if _, err := home.Lstat(source); err != nil {
			return err
		}
		if err := checkIsFree(home, target); err != nil {
			return err
		}
		return home.Rename(source, target)
	})
}

// deleteEntries removes the rows, a folder with everything in it.
func deleteEntries(ctx context.Context, home *os.Root, fields rootapi.EntriesFields) (rootapi.Outcome, error) {
	return eachRow(ctx, fields.Names, func(name string) error {
		entry := path.Join(fields.Folder, name)
		info, err := home.Lstat(entry)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return removeTree(ctx, home, entry)
		}
		return home.Remove(entry)
	})
}

// setPermission sets the permission of each file and folder itself, never of what a folder holds.
// Links and special files are left as they are.
func setPermission(ctx context.Context, home *os.Root, fields rootapi.PermissionFields) (rootapi.Outcome, error) {
	mode, err := filerules.ParsePermission(fields.Mode)
	if err != nil {
		return rootapi.Outcome{}, err
	}
	return eachRow(ctx, fields.Names, func(name string) error {
		entry := path.Join(fields.Folder, name)
		info, err := home.Lstat(entry)
		if err != nil {
			return err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return codeError(rootapi.CodeNotFile)
		}
		return home.Chmod(entry, mode)
	})
}

// eachRow does the work for each row and gathers the outcome.
func eachRow(ctx context.Context, names []string, work func(name string) error) (rootapi.Outcome, error) {
	outcome := rootapi.Outcome{NotDone: []rootapi.NotDone{}}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return outcome, err
		}
		if err := work(name); err != nil {
			outcome.NotDone = append(outcome.NotDone, rootapi.NotDone{Name: name, Code: codeOf(err)})
			continue
		}
		outcome.Done++
	}
	return outcome, nil
}

// checkIsFree refuses a name that is there, a link included.
func checkIsFree(home *os.Root, name string) error {
	_, err := home.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return codeError(rootapi.CodeExists)
}
