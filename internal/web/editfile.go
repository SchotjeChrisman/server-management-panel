package web

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/files"
)

// This file holds Edit a file of User level (095): the text of one file in a box, saved under the
// name in "Save as" in the same folder. Its address names the file by its path in the home.

const (
	editPath = filesPath + "/edit"

	fieldText   = "text"
	editorTitle = "Edit a file"
)

// editBodyBytes is the cap of a save in place of maxBodyBytes. A browser sends a line break as
// %0D%0A, six bytes for the one byte the file holds, and any other byte as three at most; the
// rest of the form takes formFieldBytes.
const editBodyBytes = 6*filerules.MaxEditorBytes + formFieldBytes

// editFormPath is Edit a file for the file at path.
func editFormPath(path string) string {
	return editPath + "?" + url.Values{fieldPath: {path}}.Encode()
}

// FileEditor is the data of the page "edit-file".
type FileEditor struct {
	Trail []Link
	// CannotEdit says why the file has no form; no Title: it has one.
	CannotEdit   Alert
	DownloadPath string
	// The form: where it posts, the file edited, the box with the text and the name to save as.
	Action string
	Path   string
	Text   Field
	SaveAs string
	// PreviewPath opens the saved file on its site in a new tab; empty: the file is in no site.
	PreviewPath string
	CancelPath  string
}

func (site *site) editForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	path := r.URL.Query().Get(fieldPath)
	text, err := site.files.ReadText(r.Context(), actor.Username, path, site.idleSeconds())
	if errors.Is(err, files.ErrCannotEdit) {
		site.showCannotEdit(w, r, actor, path)
		return
	}
	if err != nil {
		answerFilesError(w, err)
		return
	}
	_, name := files.Split(path)
	site.showFileEditor(w, r, actor, http.StatusOK, path, text, name, Alert{})
}

// saveFile handles "Save as" and leads to the file saved. A text that is refused comes back in
// the box as it was typed.
func (site *site) saveFile(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	path, saveAs, text := r.PostFormValue(fieldPath), r.PostFormValue(fieldName), r.PostFormValue(fieldText)
	err := site.files.SaveText(r.Context(), actor.Username, path, saveAs, text, site.idleSeconds())
	var refused *files.RefusedError
	switch {
	case err == nil:
		folder, _ := files.Split(path)
		sendOnWithNotice(w, r, editFormPath(files.Join(folder, saveAs)), noticeFileSaved)
	case errors.As(err, &refused):
		site.showFileEditor(w, r, actor, statusRefusedForm, path, text, saveAs, Alert{Kind: Failure, Title: refused.Sentence})
	case errors.Is(err, files.ErrStopped):
		site.showFileEditor(w, r, actor, http.StatusInternalServerError, path, text, saveAs, Alert{Kind: Failure, Title: err.Error()})
	default:
		answerFilesError(w, err)
	}
}

// showFileEditor shows the file at path with the text in its box and the name to save it as.
func (site *site) showFileEditor(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, path, text, saveAs string, message Alert) {
	own, err := site.sites.Of(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	folder, _ := files.Split(path)
	site.showEditorPage(w, r, actor, status, path, message, FileEditor{
		Action: editPath,
		Path:   path,
		Text: Field{
			Kind: Textarea, Name: fieldText, Label: "Text of the file", HidesLabel: true, Value: text, Rows: 20, IsFileText: true,
			Help: "Line ends are saved as line feeds, so a file with CR LF line ends loses the CR at its first save.",
		},
		SaveAs:      saveAs,
		PreviewPath: previewAddress(path, finishedDomainNames(own)),
		CancelPath:  folderPath(folder),
	})
}

// showCannotEdit shows a file the editor does not take, with no form.
func (site *site) showCannotEdit(w http.ResponseWriter, r *http.Request, actor accounts.Account, path string) {
	site.showEditorPage(w, r, actor, http.StatusOK, path, Alert{}, FileEditor{
		CannotEdit:   Alert{Kind: Warning, Title: files.ErrCannotEdit.Error()},
		DownloadPath: downloadFilePath(path),
	})
}

func (site *site) showEditorPage(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, path string, message Alert, editor FileEditor) {
	folder, _ := files.Split(path)
	editor.Trail = fileTrail(path)
	showInFrame(w, r, status, actor, accounts.LevelUser, "edit-file", Page{
		Title:      editorTitle,
		Breadcrumb: []Link{UserLevel, {Name: fileManagerTitle, Path: folderPath(folder)}},
		Message:    message,
		Content:    editor,
	})
}

// previewAddress is the file at path on its site, http://<domain>/<path below public_html>, when
// it lies in the public_html of one of the finished domains; otherwise empty.
func previewAddress(path string, finished []string) string {
	names := strings.Split(path, "/")
	const inSiteDepth = 4
	if len(names) < inSiteDepth || names[0] != "domains" || names[2] != "public_html" || !slices.Contains(finished, names[1]) {
		return ""
	}
	address := url.URL{Scheme: "http", Host: names[1], Path: "/" + strings.Join(names[inSiteDepth-1:], "/")}
	return address.String()
}
