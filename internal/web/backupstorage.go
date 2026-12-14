package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/serverbackups"
)

// This file holds Backup storage of Admin level (038): "This server" and the SFTP servers backups
// are sent to, the page of one with the public half of its key, and its add, edit, check and
// delete. No password is asked for or stored: the panel signs in with a key of its own.

var backupStoragePage = Link{Name: "Backup storage", Path: "/admin/backup-storage"}

const addStorageTitle = "Add storage"

// storageBusyRetrySeconds is when the browser may ask again after a check was refused because
// another transfer runs.
const storageBusyRetrySeconds = "10"

func storagePath(number int64) string {
	return backupStoragePage.Path + "/" + strconv.FormatInt(number, 10)
}

func (site *site) addBackupStorageRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler { return site.at(accounts.LevelAdmin, handler) }
	mux.Handle("GET "+backupStoragePage.Path, at(site.showBackupStorage))
	mux.Handle("GET "+backupStoragePage.Path+"/add", at(site.showAddStorage))
	mux.Handle("POST "+backupStoragePage.Path+"/add", at(site.addStorage))
	mux.Handle("GET "+backupStoragePage.Path+"/{number}", at(site.showStorage))
	mux.Handle("GET "+backupStoragePage.Path+"/{number}/edit", at(site.showEditStorage))
	mux.Handle("POST "+backupStoragePage.Path+"/{number}/edit", at(site.editStorage))
	mux.Handle("POST "+backupStoragePage.Path+"/{number}/check", at(site.checkStorage))
	mux.Handle("POST "+backupStoragePage.Path+"/{number}/delete", at(site.deleteStorage))
}

func (site *site) showBackupStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	storages, err := site.serverBackups.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	table := Table{Label: backupStoragePage.Name, Columns: []Column{{Title: "Name"}, {Title: "Kind"}, {Title: "Address"}, {Title: "Used"}, {Title: "Status"}}}
	for _, storage := range storages {
		table.Rows = append(table.Rows, storageRow(storage))
	}
	count := strconv.Itoa(len(storages))
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "plain-list", Page{
		Title:       backupStoragePage.Name,
		Description: "Places backups can be sent to. The panel signs in there with a key of its own; the private half stays on this server and is never shown.",
		Breadcrumb:  []Link{levelLink(accounts.LevelAdmin)},
		Content: PlainList{
			Toolbar: Toolbar{Buttons: []ToolbarButton{{Label: addStorageTitle, Path: backupStoragePage.Path + "/add"}}, Paging: Paging{Count: "1 - " + count + " of " + count}},
			Table:   table,
		},
	})
}

// storageRow is a storage's row of the list. "This server" has no page and no menu.
func storageRow(storage serverbackups.Storage) Row {
	used := Cell{Text: sizeText(storage.Used)}
	if storage.Kind == serverbackups.KindThisServer {
		return Row{Cells: []Cell{{Text: storage.Name}, {Text: "This server"}, {Text: "This server's disk"}, used, {Status: Reachable}}}
	}
	path := storagePath(storage.Number)
	return Row{
		Cells: []Cell{{Text: storage.Name, Path: path}, {Text: "SFTP"}, {Text: storageAddress(storage)}, used, {Status: reachStatus(storage.Reach)}},
		Menu: RowMenu{ID: "row-menu-" + strconv.FormatInt(storage.Number, 10), Label: "Actions for " + storage.Name, Items: []MenuItem{
			{Label: "Check", PostsTo: path + "/check"},
			{Label: "Edit", Path: path + "/edit"},
			{Label: "Delete", PostsTo: path + "/delete", IsDanger: true},
		}},
	}
}

// storageAddress is where a storage is: its host, with the port when it is not SSH's.
func storageAddress(storage serverbackups.Storage) string {
	if storage.Port == 22 {
		return storage.Host
	}
	return storage.Host + ":" + strconv.Itoa(storage.Port)
}

func reachStatus(reach serverbackups.Reach) Status {
	switch reach {
	case serverbackups.Reachable:
		return Reachable
	case serverbackups.NotReachable:
		return NotReachable
	}
	return NotCheckedYet
}

// BackupStoragePage is the data of the page "backup-storage".
type BackupStoragePage struct {
	Details   []Detail
	EditPath  string
	CheckPath string
	Delete    ConfirmDialog
	// KeyLine is the public half of the storage's key as authorized_keys takes it, with the
	// panel's comment, and KeyHint where it goes.
	KeyLine string
	KeyHint string
	// CheckOutput is what sftp said when the check just made found the storage not reachable.
	CheckOutput string
}

func (site *site) showStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	storage, err := site.serverBackups.SFTPNumbered(r.Context(), r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	showStoragePage(w, r, actor, storage, notDone{status: http.StatusOK}, "")
}

// showStoragePage shows the page of a storage; why is the answer's status and what was not done.
func showStoragePage(w http.ResponseWriter, r *http.Request, actor accounts.Account, storage serverbackups.Storage, why notDone, checkOutput string) {
	path := storagePath(storage.Number)
	fingerprints := make([]string, len(storage.Keys))
	for position, key := range storage.Keys {
		fingerprints[position] = key.Fingerprint()
	}
	status := string(reachStatus(storage.Reach))
	if !storage.Checked.IsZero() {
		status += ", " + momentText(storage.Checked)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelAdmin, "backup-storage", Page{
		Title:      storage.Name,
		Breadcrumb: []Link{levelLink(accounts.LevelAdmin), backupStoragePage},
		Message:    why.message,
		Content: BackupStoragePage{
			Details: []Detail{
				{Term: "Host", Value: Cell{Text: storage.Host}},
				{Term: "Port", Value: Cell{Text: strconv.Itoa(storage.Port)}},
				{Term: "User", Value: Cell{Text: storage.User}},
				{Term: "Folder", Value: Cell{Text: storage.Folder}},
				{Term: "Host key fingerprints", Value: Cell{Text: strings.Join(fingerprints, " ")}},
				{Term: "Status", Value: Cell{Text: status}},
			},
			EditPath:  path + "/edit",
			CheckPath: path + "/check",
			Delete: ConfirmDialog{
				ID: "confirm-delete", Form: "delete-storage", PostsTo: path + "/delete", Confirm: "Delete",
				Title: "Delete " + storage.Name + "?",
				Text:  "Its key is removed from this server. Files that were sent there stay.",
			},
			KeyLine:     fmt.Sprintf("ssh-ed25519 %s server-panel backup storage %d", storage.PublicKey, storage.Number),
			KeyHint:     "Add this line to the authorized keys of " + storage.User + " at " + storage.Host + ", then press Check.",
			CheckOutput: checkOutput,
		},
	})
}

// storageForm is Add storage or Edit storage, holding what typed holds.
func storageForm(action, submit, cancelPath string, typed serverbackups.TypedStorage) Form {
	return Form{
		Action: action, Submit: submit, CancelPath: cancelPath, IsCode: true,
		Fields: []Field{
			{Kind: Text, Name: serverbackups.FieldName, Label: "Name", Value: typed.Name, Required: true, Autocomplete: "off", Help: "Up to 50 characters."},
			{Kind: Text, Name: serverbackups.FieldHost, Label: "Host", Value: typed.Host, Required: true, IsCode: true, Autocomplete: "off", Placeholder: "u123456.your-storagebox.de"},
			{Kind: Text, Name: serverbackups.FieldPort, Label: "Port", Value: typed.Port, IsCode: true, Autocomplete: "off", Placeholder: "22", Help: "Empty for 22."},
			{Kind: Text, Name: serverbackups.FieldUser, Label: "User", Value: typed.User, Required: true, IsCode: true, Autocomplete: "off"},
			{
				Kind: Text, Name: serverbackups.FieldFolder, Label: "Folder", Value: typed.Folder, IsCode: true, Autocomplete: "off",
				Placeholder: backuprules.DefaultStorageFolder, Help: "Empty for " + backuprules.DefaultStorageFolder + ". The panel makes it when it is missing.",
			},
			{
				Kind: Textarea, Name: serverbackups.FieldKeys, Label: "Host key lines", Value: typed.Keys, Rows: 5, IsCode: true, Required: true,
				Help: "What ssh-keyscan <host> prints, without the host in front: one line per key, such as ssh-ed25519 AAAA... " +
					"Compare the fingerprints on the storage's page with the ones the provider publishes.",
			},
		},
	}
}

func typedStorageOf(r *http.Request) serverbackups.TypedStorage {
	return serverbackups.TypedStorage{
		Name: r.PostFormValue(serverbackups.FieldName), Host: r.PostFormValue(serverbackups.FieldHost), Port: r.PostFormValue(serverbackups.FieldPort),
		User: r.PostFormValue(serverbackups.FieldUser), Folder: r.PostFormValue(serverbackups.FieldFolder), Keys: r.PostFormValue(serverbackups.FieldKeys),
	}
}

func showStorageForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, title, description string, form Form, why notDone) {
	if why.fieldError != nil {
		form = form.withError(why.fieldError)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelAdmin, "one-form", Page{
		Title:       title,
		Description: description,
		Breadcrumb:  []Link{levelLink(accounts.LevelAdmin), backupStoragePage},
		Message:     why.message,
		Content:     form,
	})
}

const addStorageDescription = "An SFTP server backups are sent to. Saving makes a key the panel signs in there with; no password is asked for."

func (site *site) showAddStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	form := storageForm(backupStoragePage.Path+"/add", "Add", backupStoragePage.Path, serverbackups.TypedStorage{})
	showStorageForm(w, r, actor, addStorageTitle, addStorageDescription, form, notDone{status: http.StatusOK})
}

func (site *site) addStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := typedStorageOf(r)
	number, err := site.serverBackups.Add(r.Context(), typed)
	if err == nil {
		sendOnWithNotice(w, r, storagePath(number), noticeStorageAdded)
		return
	}
	if why, isForPage := whyServerChangeNotDone(w, err); isForPage {
		form := storageForm(backupStoragePage.Path+"/add", "Add", backupStoragePage.Path, typed)
		showStorageForm(w, r, actor, addStorageTitle, addStorageDescription, form, why)
	}
}

// editStorageForm takes the fields of Add storage again; the number and the key stay.
func editStorageForm(storage serverbackups.Storage, typed serverbackups.TypedStorage) (title, description string, form Form) {
	path := storagePath(storage.Number)
	return "Edit " + storage.Name, "Files that were sent before stay where they were sent. The key stays; the status goes back to Not checked yet.",
		storageForm(path+"/edit", "Save", path, typed)
}

func (site *site) showEditStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	storage, err := site.serverBackups.SFTPNumbered(r.Context(), r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	typed := serverbackups.TypedStorage{
		Name: storage.Name, Host: storage.Host, Port: strconv.Itoa(storage.Port), User: storage.User, Folder: storage.Folder, Keys: storage.KeyLines(),
	}
	title, description, form := editStorageForm(storage, typed)
	showStorageForm(w, r, actor, title, description, form, notDone{status: http.StatusOK})
}

func (site *site) editStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	storage, err := site.serverBackups.SFTPNumbered(r.Context(), r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	typed := typedStorageOf(r)
	err = site.serverBackups.Edit(r.Context(), storage.Number, typed)
	if err == nil {
		sendOnWithNotice(w, r, storagePath(storage.Number), noticeStorageSaved)
		return
	}
	if why, isForPage := whyServerChangeNotDone(w, err); isForPage {
		title, description, form := editStorageForm(storage, typed)
		showStorageForm(w, r, actor, title, description, form, why)
	}
}

// checkStorage answers "Check". A storage that is reachable leads back to its page with the
// notice; one that is not is shown at once with what sftp said, which no page keeps.
func (site *site) checkStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	storage, err := site.serverBackups.SFTPNumbered(r.Context(), r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	result, err := site.serverBackups.Check(r.Context(), storage.Number)
	switch {
	case err == nil && result.IsReachable:
		sendOnWithNotice(w, r, storagePath(storage.Number), noticeStorageChecked)
	case err == nil:
		site.showCheckedStorage(w, r, actor, storage.Number, result.Lines)
	case errors.Is(err, serverbackups.ErrBusy):
		w.Header().Set("Retry-After", storageBusyRetrySeconds)
		showProblem(w, http.StatusServiceUnavailable, Problem{
			Title: "The server is busy", Text: err.Error(), Back: Link{Name: "Back to " + storage.Name, Path: storagePath(storage.Number)},
		})
	default:
		if why, isForPage := whyServerChangeNotDone(w, err); isForPage {
			showStoragePage(w, r, actor, storage, why, "")
		}
	}
}

// showCheckedStorage shows the page of a storage the check found not reachable, each byte of
// sftp's lines outside the printable ones written '?'.
func (site *site) showCheckedStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account, number int64, lines []string) {
	storage, err := site.serverBackups.SFTPNumbered(r.Context(), strconv.FormatInt(number, 10))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	shown := make([]string, len(lines))
	for position, line := range lines {
		shown[position] = backuprules.ShownLine(line)
	}
	message := Alert{Kind: Warning, Title: "Not reachable", Text: "The panel could not sign in to " + storage.Host + " or use the folder there."}
	showStoragePage(w, r, actor, storage, notDone{status: http.StatusOK, message: message}, strings.Join(shown, "\n"))
}

func (site *site) deleteStorage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	storage, err := site.serverBackups.SFTPNumbered(r.Context(), r.PathValue("number"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	err = site.serverBackups.Delete(r.Context(), storage.Number)
	if err == nil {
		sendOnWithNotice(w, r, backupStoragePage.Path, noticeStorageDeleted)
		return
	}
	why, isForPage := whyServerChangeNotDone(w, err)
	if !isForPage {
		return
	}
	// The refusals of a delete name no field: the schedule or a run still names the storage.
	if why.fieldError != nil {
		why.message = Alert{Kind: Failure, Title: why.fieldError.Message}
	}
	showStoragePage(w, r, actor, storage, why, "")
}
