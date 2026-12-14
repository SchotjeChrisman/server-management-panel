package web

import (
	"errors"
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/files"
)

// This file holds what the forms of the file manager do: make a folder or a file, copy a file
// beside itself, and set the permission of, move, copy or delete the ticked rows. Each form posts
// the folder shown along. After a request that worked the browser goes back to that folder with
// a notice; after one that was refused the folder is shown again with what was ticked and typed.

// deleteFilesPhrase is what the Activity log says about Delete, which writes it itself: its
// first request only asks for the word.
const deleteFilesPhrase = "Delete files"

func (site *site) makeFolder(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	folder := r.PostFormValue(fieldPath)
	err := site.files.MakeFolder(r.Context(), actor.Username, folder, r.PostFormValue(fieldName))
	site.answerFileChange(w, r, actor, folder, err, noticeFolderCreated)
}

// makeFile leads to Edit a file for the new file, so a template is seen at once.
func (site *site) makeFile(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	folder, name := r.PostFormValue(fieldPath), r.PostFormValue(fieldName)
	withTemplate := r.PostFormValue(fieldTemplate) == "on"
	err := site.files.MakeFile(r.Context(), actor.Username, folder, name, withTemplate)
	if err == nil {
		sendOnWithNotice(w, r, editFormPath(files.Join(folder, name)), noticeFileSaved)
		return
	}
	site.answerFileChange(w, r, actor, folder, err, "")
}

// duplicateFile is the row's "Copy".
func (site *site) duplicateFile(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	folder := r.PostFormValue(fieldPath)
	err := site.files.Duplicate(r.Context(), actor.Username, folder, r.PostFormValue(fieldName))
	site.answerFileChange(w, r, actor, folder, err, noticeFileCopied)
}

func (site *site) setPermission(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	folder := r.PostFormValue(fieldPath)
	report, err := site.files.SetPermission(r.Context(), actor.Username, folder, r.PostForm[TickedField], r.PostFormValue(fieldMode))
	site.answerRowsChange(w, r, actor, folder, report, err, noticePermissionSet)
}

func (site *site) moveFiles(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	folder := r.PostFormValue(fieldPath)
	report, err := site.files.Move(r.Context(), actor.Username, folder, r.PostForm[TickedField], r.PostFormValue(fieldDestination))
	site.answerRowsChange(w, r, actor, folder, report, err, noticeFilesMoved)
}

func (site *site) copyFiles(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	folder := r.PostFormValue(fieldPath)
	report, err := site.files.Copy(r.Context(), actor.Username, folder, r.PostForm[TickedField], r.PostFormValue(fieldDestination))
	site.answerRowsChange(w, r, actor, folder, report, err, noticeFilesCopied)
}

// deleteFiles answers Delete with the question about the ticked rows, and deletes them when the
// request carries the word the question asks for.
func (site *site) deleteFiles(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	folder, ticked := r.PostFormValue(fieldPath), r.PostForm[TickedField]
	if err := files.CheckRows(folder, ticked); err != nil {
		site.answerFileChange(w, r, actor, folder, err, "")
		return
	}
	isConfirmed, question, status := deleteFilesQuestion(folder, ticked).answeredBy(r)
	if !isConfirmed {
		site.showFileManager(w, r, actor, status, folder, Alert{}, question)
		return
	}
	report, err := site.files.Delete(r.Context(), actor.Username, folder, ticked)
	if err == nil {
		noteActivity(r, deleteFilesPhrase, actor.Username)
	}
	site.answerRowsChange(w, r, actor, folder, report, err, noticeFilesDeleted)
}

// deleteFilesQuestion is the question asked before the ticked rows of a folder are deleted: the
// name of one is the word to type, and "delete" that of several.
func deleteFilesQuestion(folder string, names []string) TypedConfirm {
	question := TypedConfirm{
		Title:    "Delete " + names[0] + "?",
		Text:     "Folders go with everything in them. This cannot be undone.",
		Word:     accounts.ConfirmationWord(names),
		Confirm:  "Delete",
		PostsTo:  deleteFilesPath,
		Ticked:   names,
		Kept:     []HiddenField{{Name: fieldPath, Value: folder}},
		ListPath: folderPath(folder),
	}
	if len(names) > 1 {
		question.Title = "Delete " + strconv.Itoa(len(names)) + " files and folders?"
	}
	return question
}

// answerFileChange answers a request of the file manager that changed one entry, or was refused
// as a whole: back to the folder with the notice when it worked, the folder again with the
// reason when it was refused or stopped.
func (site *site) answerFileChange(w http.ResponseWriter, r *http.Request, actor accounts.Account, folder string, err error, notice string) {
	var refused *files.RefusedError
	switch {
	case err == nil:
		sendOnWithNotice(w, r, folderPath(folder), notice)
	case errors.As(err, &refused):
		site.showFileManager(w, r, actor, statusRefusedForm, folder, Alert{Kind: Failure, Title: refused.Sentence}, TypedConfirm{})
	case errors.Is(err, files.ErrStopped):
		site.showFileManager(w, r, actor, http.StatusInternalServerError, folder, Alert{Kind: Failure, Title: err.Error()}, TypedConfirm{})
	default:
		answerFilesError(w, err)
	}
}

// answerRowsChange answers a request about ticked rows. When some were not done the folder is
// shown with what was and why the others were not.
func (site *site) answerRowsChange(w http.ResponseWriter, r *http.Request, actor accounts.Account, folder string, report files.Report, err error, notice string) {
	if err == nil && !report.IsWhole {
		site.showFileManager(w, r, actor, http.StatusOK, folder, Alert{Kind: Warning, Title: "Not everything was done", Text: report.Text}, TypedConfirm{})
		return
	}
	site.answerFileChange(w, r, actor, folder, err, notice)
}
