package web

import (
	"errors"
	"net/http"
	"net/url"

	"serverpanel/internal/accounts"
	"serverpanel/internal/files"
)

// This file holds Rename of User level (097): a new name for one file or folder, in the folder it
// lies in. Its address names the entry by its path in the home.

const (
	fieldNewName   = "new_name"
	fieldOverwrite = "overwrite"
)

// renameFormPath is Rename for the entry at path.
func renameFormPath(path string) string {
	return renamePath + "?" + url.Values{fieldPath: {path}}.Encode()
}

// FolderForm is the data of the page "folder-form": a form about the folder named by the trail.
type FolderForm struct {
	Trail []Link
	Form  Form
}

func (site *site) renameForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	path := r.URL.Query().Get(fieldPath)
	entry, err := site.files.Entry(r.Context(), actor.Username, path)
	if err != nil {
		answerFilesError(w, err)
		return
	}
	site.showRenameForm(w, r, actor, http.StatusOK, path, entry, "")
}

// showRenameForm shows Rename for the entry at path. After a refused request the form holds what
// was typed and ticked, and problem says why; at first it holds the entry's own name.
func (site *site) showRenameForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, path string, entry files.Entry, problem string) {
	folder, _ := files.Split(path)
	newName := entry.Name
	if r.PostForm.Has(fieldNewName) {
		newName = r.PostFormValue(fieldNewName)
	}
	kind := "file"
	if entry.Kind == files.KindFolder {
		kind = "folder"
	}
	form := Form{
		Action:     renamePath,
		Submit:     "Rename",
		CancelPath: folderPath(folder),
		Hidden:     []HiddenField{{Name: fieldPath, Value: path}},
		Fields: []Field{
			{
				Kind: Text, Name: fieldNewName, Label: "Rename the " + kind + " " + entry.Name + " to", Value: newName,
				Error: problem, Required: true, Autocomplete: "off", Autofocus: true,
			},
			{Kind: Checkbox, Name: fieldOverwrite, Label: "Overwrite if a file with that name exists", Checked: r.PostFormValue(fieldOverwrite) == "on"},
		},
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "folder-form", Page{
		Title:      "Rename",
		Breadcrumb: []Link{UserLevel, {Name: fileManagerTitle, Path: folderPath(folder)}},
		Content:    FolderForm{Trail: fileTrail(folder), Form: form},
	})
}

func (site *site) renameEntry(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	path := r.PostFormValue(fieldPath)
	entry, err := site.files.Entry(r.Context(), actor.Username, path)
	if err != nil {
		answerFilesError(w, err)
		return
	}
	err = site.files.Rename(r.Context(), actor.Username, path, r.PostFormValue(fieldNewName), r.PostFormValue(fieldOverwrite) == "on")
	var refused *files.RefusedError
	switch {
	case err == nil:
		folder, _ := files.Split(path)
		sendOnWithNotice(w, r, folderPath(folder), noticeEntryRenamed)
	case errors.As(err, &refused):
		site.showRenameForm(w, r, actor, statusRefusedForm, path, entry, refused.Sentence)
	default:
		answerFilesError(w, err)
	}
}
