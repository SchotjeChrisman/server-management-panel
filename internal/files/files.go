// Package files is the file manager between the pages and the root service. It checks what a
// page sends by the rules of package filerules before the root service is asked, turns the codes
// the account-work copy answers with into sentences of its own, and writes paths, sizes and the
// outcome of work on ticked rows as the pages show them.
//
// Where what is:
//
//	files.go       the manager and the part of the root service it needs
//	refusals.go    what a refused request is, and the sentence for each code
//	paths.go       paths: the trail of a folder, a destination as typed, a folder inside another
//	sizes.go       a size as the file manager writes it
//	operations.go  listing, making, renaming and copying one entry
//	rows.go        the work on ticked rows and the sentence about how it went
//	transfers.go   downloads and uploads, and how long they may stand still
//	editor.go      the editor's text, read and saved
//
// The account whose home is worked in is always the caller's word: the pages hand in the
// session's account and nothing from the request.
package files

import (
	"context"
	"io"

	"serverpanel/internal/rootapi"
)

// RootService is the part of the root service the file manager needs. Its errors are those of
// rootapi.Client: a *rootapi.RefusedError when the root service answered that it will not do
// this, anything else when no answer came.
type RootService interface {
	ListFolder(ctx context.Context, fields rootapi.PathFields) (rootapi.Listing, error)
	ReadFile(ctx context.Context, fields rootapi.ReadFileFields) (rootapi.FileHeader, io.ReadCloser, error)
	WriteFile(ctx context.Context, fields rootapi.WriteFileFields, content io.Reader) error
	MakeFolder(ctx context.Context, fields rootapi.EntryFields) error
	MakeFile(ctx context.Context, fields rootapi.MakeFileFields) error
	RenameEntry(ctx context.Context, fields rootapi.RenameFields) error
	DuplicateFile(ctx context.Context, fields rootapi.EntryFields) error
	CopyEntries(ctx context.Context, fields rootapi.TransferFields) (rootapi.Outcome, error)
	MoveEntries(ctx context.Context, fields rootapi.TransferFields) (rootapi.Outcome, error)
	DeleteEntries(ctx context.Context, fields rootapi.EntriesFields) (rootapi.Outcome, error)
	SetPermission(ctx context.Context, fields rootapi.PermissionFields) (rootapi.Outcome, error)
}

// Manager is the file manager of every account's home folder.
type Manager struct {
	root RootService
}

func New(root RootService) *Manager {
	return &Manager{root: root}
}

// Entry is one entry of a folder: its name, its kind (rootapi.KindFolder and the others), its
// size, its permission as filerules.ShowPermission writes it and when it last changed.
type Entry = rootapi.Entry

// The kinds of an entry.
const (
	KindFolder  = rootapi.KindFolder
	KindFile    = rootapi.KindFile
	KindLink    = rootapi.KindLink
	KindSpecial = rootapi.KindSpecial
)
