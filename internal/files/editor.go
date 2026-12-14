package files

import (
	"context"
	"errors"
	"io"
	"strings"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// ErrCannotEdit: the file is larger than the editor takes, is no regular file, or is not text the
// editor can show.
var ErrCannotEdit = errors.New("This file cannot be edited here. Download it instead.")

// ReadText reads the file at path for the editor.
func (manager *Manager) ReadText(ctx context.Context, username, path string, idleSeconds int) (string, error) {
	if path == "" || checkFolder(path) != nil {
		return "", notFound()
	}
	_, content, err := manager.root.ReadFile(ctx, rootapi.ReadFileFields{
		Username: username, Path: path, MaxBytes: filerules.MaxEditorBytes, IdleSeconds: idleSeconds,
	})
	code, _ := codeOf(err)
	switch code {
	case rootapi.CodeMissing, rootapi.CodeNotFolder:
		return "", notFound()
	case rootapi.CodeTooLarge, rootapi.CodeNotFile:
		return "", ErrCannotEdit
	}
	_, name := Split(path)
	if err != nil {
		return "", answerOf(err, name, "read")
	}
	defer content.Close()
	read, err := io.ReadAll(content)
	if err != nil {
		return "", answerOf(err, name, "read")
	}
	text := string(read)
	if filerules.CheckEditorText(text) != nil {
		return "", ErrCannotEdit
	}
	return text, nil
}

// SaveText writes the editor's text of the file at path to the file name, "Save as", in the same
// folder, over a file of that name. A browser sends a line break as CR LF; the file gets a line
// feed, and the text is measured after that. A path the editor's page could not open saves
// nothing.
func (manager *Manager) SaveText(ctx context.Context, username, path, name, text string, idleSeconds int) error {
	if path == "" || checkFolder(path) != nil {
		return notFound()
	}
	folder, _ := Split(path)
	if err := filerules.CheckFileName(name); err != nil {
		return refused(err.Error())
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if err := filerules.CheckEditorText(text); err != nil {
		return refused(err.Error())
	}
	// The name is saved beside the file at path, so that path is checked as the form's own page
	// checks it: a path through a link that leads out of the home must not name a folder to write in.
	if _, err := manager.ReadText(ctx, username, path, idleSeconds); err != nil && !errors.Is(err, ErrCannotEdit) {
		return err
	}
	err := manager.root.WriteFile(ctx, rootapi.WriteFileFields{
		Username: username, Folder: folder, Name: name, MaxBytes: filerules.MaxEditorBytes, IdleSeconds: idleSeconds,
	}, strings.NewReader(text))
	code, _ := codeOf(err)
	switch code {
	case rootapi.CodeMissing, rootapi.CodeNotFolder:
		return notFound()
	case rootapi.CodeNotFile:
		return refused(name + " is a folder or no regular file. Nothing was saved.")
	}
	return answerOf(err, name, "saved")
}
