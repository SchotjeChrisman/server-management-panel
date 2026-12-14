package files

import (
	"context"
	"slices"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// Folder is what one folder of a home holds, as far as a listing reads it.
type Folder struct {
	Entries []Entry // in no order
	// IsCut says the folder holds more than filerules.MaxListedEntries entries; the rest is
	// not listed.
	IsCut bool
	// Unshown counts the entries whose names the panel cannot show.
	Unshown int
}

// List reads the folder at path in the account's home. A path that breaks its rule, or is not
// a folder that is there, is not found.
func (manager *Manager) List(ctx context.Context, username, path string) (Folder, error) {
	if err := checkFolder(path); err != nil {
		return Folder{}, err
	}
	listing, err := manager.root.ListFolder(ctx, rootapi.PathFields{Username: username, Path: path})
	if code, _ := codeOf(err); code == rootapi.CodeMissing || code == rootapi.CodeNotFolder {
		return Folder{}, notFound()
	}
	if err != nil {
		return Folder{}, answerOf(err, Shown(path), "listed")
	}
	return Folder{Entries: listing.Entries, IsCut: listing.More, Unshown: listing.Unshown}, nil
}

// Entry finds the entry at path, which lies in a folder: the home folder itself is none.
func (manager *Manager) Entry(ctx context.Context, username, path string) (Entry, error) {
	folder, name := Split(path)
	if path == "" || checkFolder(path) != nil {
		return Entry{}, notFound()
	}
	listed, err := manager.List(ctx, username, folder)
	if err != nil {
		return Entry{}, err
	}
	position := slices.IndexFunc(listed.Entries, func(entry Entry) bool { return entry.Name == name })
	if position < 0 {
		return Entry{}, notFound()
	}
	return listed.Entries[position], nil
}

// MakeFolder makes a folder of that name in a folder; a name that is there is refused.
func (manager *Manager) MakeFolder(ctx context.Context, username, folder, name string) error {
	if err := checkNewEntry(folder, name); err != nil {
		return err
	}
	err := manager.root.MakeFolder(ctx, rootapi.EntryFields{Username: username, Folder: folder, Name: name})
	return answerOfMaking(err, name)
}

// MakeFile makes a file of that name in a folder, empty or holding the HTML template; a name
// that is there is refused.
func (manager *Manager) MakeFile(ctx context.Context, username, folder, name string, withTemplate bool) error {
	if err := checkNewEntry(folder, name); err != nil {
		return err
	}
	err := manager.root.MakeFile(ctx, rootapi.MakeFileFields{Username: username, Folder: folder, Name: name, Template: withTemplate})
	return answerOfMaking(err, name)
}

// checkNewEntry checks the folder a new entry goes into and the name that was typed for it.
func checkNewEntry(folder, name string) error {
	if err := checkFolder(folder); err != nil {
		return err
	}
	if err := filerules.CheckFileName(name); err != nil {
		return refused(err.Error())
	}
	return nil
}

// answerOfMaking: the folder the entry was to go into is not there.
func answerOfMaking(err error, name string) error {
	if code, _ := codeOf(err); code == rootapi.CodeMissing || code == rootapi.CodeNotFolder {
		return notFound()
	}
	return answerOf(err, name, "made")
}

// Rename gives the entry at path a new name in the same folder. Without overwrite a name that
// is there is refused. With it a file replaces a file, and a folder only an empty folder.
func (manager *Manager) Rename(ctx context.Context, username, path, newName string, overwrite bool) error {
	if path == "" || checkFolder(path) != nil {
		return notFound()
	}
	if err := filerules.CheckFileName(newName); err != nil {
		return refused(err.Error())
	}
	folder, name := Split(path)
	err := manager.root.RenameEntry(ctx, rootapi.RenameFields{
		Username: username, Folder: folder, Name: name, NewName: newName, Overwrite: overwrite,
	})
	code, _ := codeOf(err)
	switch code {
	case rootapi.CodeMissing:
		return notFound()
	case rootapi.CodeNotFolder, rootapi.CodeNotFile, rootapi.CodeNotEmpty:
		return refused(newName + " cannot be replaced.")
	}
	return answerOf(err, newName, "renamed")
}

// duplicatePrefix begins the name of the copy that "Copy" makes beside a file.
const duplicatePrefix = "copy-of-"

// Duplicate copies the file name of a folder to copy-of-<name> beside it. That name being
// there refuses it.
func (manager *Manager) Duplicate(ctx context.Context, username, folder, name string) error {
	if err := checkFolder(folder); err != nil {
		return err
	}
	if err := filerules.CheckFileName(name); err != nil {
		return notFound()
	}
	copyName := duplicatePrefix + name
	if !filerules.IsFileName(copyName) {
		return refused(copyName + " would be too long a name. Rename " + name + " first.")
	}
	err := manager.root.DuplicateFile(ctx, rootapi.EntryFields{Username: username, Folder: folder, Name: name})
	code, _ := codeOf(err)
	switch code {
	case rootapi.CodeMissing:
		return notFound()
	case rootapi.CodeExists:
		return refused(copyName + " is already there. Rename it first.")
	}
	return answerOf(err, name, "copied")
}
