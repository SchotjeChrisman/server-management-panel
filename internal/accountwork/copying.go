package accountwork

import (
	"context"
	"io/fs"
	"os"
	"path"
	"slices"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// duplicatePrefix begins the name of the copy the row's "Copy" makes beside a file.
const duplicatePrefix = "copy-of-"

// duplicateFile copies a regular file to copy-of-<name> in the same folder. A name that is there,
// or that appears while the file is copied, is refused and left as it is.
func duplicateFile(ctx context.Context, home *os.Root, fields rootapi.EntryFields) error {
	target := path.Join(fields.Folder, duplicatePrefix+fields.Name)
	// Looked at first only so that a large file is not copied in vain; copyFile never replaces.
	if err := checkIsFree(home, target); err != nil {
		return err
	}
	return copyFile(ctx, home, path.Join(fields.Folder, fields.Name), target)
}

// copyItem is one folder or file a copy makes.
type copyItem struct {
	source, target string
	isFolder       bool
	// folderMode is the permission a copied folder gets once everything is in it.
	folderMode fs.FileMode
}

// tickedCopy is what the copy of one ticked row makes.
type tickedCopy struct {
	name  string
	items []copyItem
}

// copyEntries copies the rows into another folder, folders with what they hold, all with their
// permission bits. Nothing is replaced; links and special files are skipped and counted. The whole
// of what will be copied is listed before anything is written, so a destination inside a ticked
// folder, also one reached through a link, cannot make it copy without end; more than
// filerules.MaxCopiedEntries refuses the request.
func copyEntries(ctx context.Context, home *os.Root, fields rootapi.TransferFields) (rootapi.Outcome, error) {
	if err := checkIsFolder(home, fields.To); err != nil {
		return rootapi.Outcome{}, err
	}
	copies, outcome, err := planCopies(ctx, home, fields)
	if err != nil {
		return rootapi.Outcome{}, err
	}
	for _, ticked := range copies {
		if err := makeCopy(ctx, home, ticked.items); err != nil {
			if ctx.Err() != nil {
				return outcome, err
			}
			outcome.NotDone = append(outcome.NotDone, rootapi.NotDone{Name: ticked.name, Code: codeOf(err)})
			continue
		}
		outcome.Done++
	}
	return outcome, nil
}

// planCopies lists what the copy of each row makes. Rows that cannot be copied are named in the
// outcome already.
func planCopies(ctx context.Context, home *os.Root, fields rootapi.TransferFields) ([]tickedCopy, rootapi.Outcome, error) {
	outcome := rootapi.Outcome{NotDone: []rootapi.NotDone{}}
	var copies []tickedCopy
	itemCount := 0
	for _, name := range fields.Names {
		ticked := tickedCopy{name: name}
		skipped, err := planCopy(ctx, home, path.Join(fields.Folder, name), path.Join(fields.To, name), &ticked.items)
		if err != nil {
			if ctx.Err() != nil || codeOf(err) == rootapi.CodeTooMany {
				return nil, outcome, err
			}
			outcome.NotDone = append(outcome.NotDone, rootapi.NotDone{Name: name, Code: codeOf(err)})
			continue
		}
		outcome.Skipped += skipped
		itemCount += len(ticked.items)
		if itemCount > filerules.MaxCopiedEntries {
			return nil, outcome, codeError(rootapi.CodeTooMany)
		}
		if len(ticked.items) > 0 {
			copies = append(copies, ticked)
		}
	}
	return copies, outcome, nil
}

// planCopy lists the items of one row's copy and counts the links and special files it leaves
// out. A row that is itself a link or a special file makes nothing.
func planCopy(ctx context.Context, home *os.Root, source, target string, items *[]copyItem) (skipped int, err error) {
	info, err := home.Lstat(source)
	if err != nil {
		return 0, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return 1, nil
	}
	if err := checkIsFree(home, target); err != nil {
		return 0, err
	}
	*items = append(*items, copyItem{source: source, target: target, isFolder: info.IsDir(), folderMode: info.Mode().Perm()})
	if !info.IsDir() {
		return 0, nil
	}
	err = walkTree(ctx, home, source, func(name string, entry fs.DirEntry) error {
		if !entry.IsDir() && !entry.Type().IsRegular() {
			skipped++
			return nil
		}
		item := copyItem{source: name, target: path.Join(target, name[len(source)+1:]), isFolder: entry.IsDir()}
		if entry.IsDir() {
			folderInfo, err := home.Lstat(name)
			if err != nil {
				return err
			}
			item.folderMode = folderInfo.Mode().Perm()
		}
		*items = append(*items, item)
		if len(*items) > filerules.MaxCopiedEntries {
			return codeError(rootapi.CodeTooMany)
		}
		return nil
	})
	return skipped, err
}

// makeCopy makes the items in the order they were listed, each folder before what goes in it. A
// folder is writable while it fills and gets its own permission last, so that a folder of mode
// 0500 is copied too.
func makeCopy(ctx context.Context, home *os.Root, items []copyItem) error {
	for _, item := range items {
		if !item.isFolder {
			if err := copyFile(ctx, home, item.source, item.target); err != nil {
				return err
			}
			continue
		}
		if err := home.Mkdir(item.target, writableFolderMode); err != nil {
			return err
		}
	}
	for _, item := range slices.Backward(items) {
		if !item.isFolder {
			continue
		}
		if err := home.Chmod(item.target, item.folderMode); err != nil {
			return err
		}
	}
	return nil
}
