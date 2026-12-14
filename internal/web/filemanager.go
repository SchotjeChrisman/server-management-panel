package web

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
	"serverpanel/internal/files"
	"serverpanel/internal/sites"
)

// This file holds the file manager of User level (094): one folder of the account's home with its
// rows, and the routes of the file manager. What the forms under the rows do is in filerows.go,
// Rename in renamefile.go, Edit a file in editfile.go, Upload files in uploadfiles.go and the
// download in downloadfile.go. The home worked in is always that of the session's account; a
// reseller or an admin reaches it by signing in as the account.

const (
	fileManagerTitle = "File manager"
	filesPath        = "/user/files"

	makeFolderPath  = filesPath + "/folder"
	makeFilePath    = filesPath + "/file"
	duplicatePath   = filesPath + "/duplicate"
	permissionPath  = filesPath + "/permission"
	movePath        = filesPath + "/move"
	copyPath        = filesPath + "/copy"
	deleteFilesPath = filesPath + "/delete"
	renamePath      = filesPath + "/rename"
)

// The fields of the file manager's forms.
const (
	// fieldPath is the folder shown, which every form posts along, or the entry a page is about.
	fieldPath        = "path"
	fieldName        = "name"
	fieldMode        = "mode"
	fieldDestination = "to"
	fieldTemplate    = "template"
)

const (
	// defaultPermission is what the permission box holds at first, as drawn.
	defaultPermission = "644"
	// fileRoomRetrySeconds is how long a browser waits before it asks again when the root service
	// had no room for one more file operation.
	fileRoomRetrySeconds = 10
	// noValue stands in a cell that has nothing to show.
	noValue = "-"
)

func (site *site) addFileRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+filesPath, site.at(accounts.LevelUser, site.showFolder))
	mux.Handle("GET "+renamePath, site.at(accounts.LevelUser, site.renameForm))
	mux.Handle("GET "+downloadPath, site.at(accounts.LevelUser, site.downloadFile))
	mux.Handle("GET "+editPath, site.at(accounts.LevelUser, site.editForm))
	mux.Handle("GET "+uploadPath, site.at(accounts.LevelUser, site.uploadForm))
	posts := map[string]levelHandler{
		makeFolderPath:  site.makeFolder,
		makeFilePath:    site.makeFile,
		duplicatePath:   site.duplicateFile,
		permissionPath:  site.setPermission,
		movePath:        site.moveFiles,
		copyPath:        site.copyFiles,
		deleteFilesPath: site.deleteFiles,
		renamePath:      site.renameEntry,
		editPath:        site.saveFile,
		uploadPath:      site.uploadFiles,
	}
	for path, handler := range posts {
		mux.Handle("POST "+path, site.at(accounts.LevelUser, handler))
	}
}

// folderPath is the file manager for one folder of the home; for the home folder itself, the
// plain address.
func folderPath(path string) string {
	if path == "" {
		return filesPath
	}
	return filesPath + "?" + url.Values{fieldPath: {path}}.Encode()
}

// siteFolder is the folder of a domain's site in the home, where the home page's link to the file
// manager leads; for an account without a domain, the home folder.
func siteFolder(domain string) string {
	if domain == "" {
		return ""
	}
	return "domains/" + domain + "/public_html"
}

// FileManager is the data of the page "file-manager".
type FileManager struct {
	// Path is the folder shown, which every form posts along.
	Path    string
	Trail   []Link
	Toolbar Toolbar
	Table   Table
	// Notes are lines under the table about the entries it does not list.
	Notes []string
	// Mode and Destination are what the boxes under the rows hold, and Destinations what the
	// destination box suggests.
	Mode         string
	Destination  string
	Destinations []string
	// FolderName, FileName and WithTemplate are what the two forms that make an entry hold.
	FolderName   string
	FileName     string
	WithTemplate bool
	// Asking is the question of Delete while it is asked; no Title: it is not.
	Asking TypedConfirm
	// Where the forms post to.
	PermissionPath, MovePath, CopyPath, DeletePath, MakeFolderPath, MakeFilePath string
}

func (site *site) showFolder(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showFileManager(w, r, actor, http.StatusOK, r.URL.Query().Get(fieldPath), Alert{}, TypedConfirm{})
}

// showFileManager shows the folder at path. After a POST the page holds what was ticked and
// typed, and message says how it went; in answer to Delete, asking is the question.
func (site *site) showFileManager(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, path string, message Alert, asking TypedConfirm) {
	listed, err := site.files.List(r.Context(), actor.Username, path)
	if err != nil {
		answerFilesError(w, err)
		return
	}
	own, err := site.sites.Of(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	view := folderView{path: path, finished: finishedDomainNames(own)}
	list := view.list()
	shown := list.show(list.query(r), byKindAndName(listed.Entries))
	table := Table{Label: fileManagerTitle, Form: tickedRowsForm, Columns: append(shown.Columns, Column{Title: "Action"})}
	if path != "" {
		table.Rows = append(table.Rows, view.upALevel())
	}
	ticked := r.PostForm[TickedField]
	for _, entry := range shown.Items {
		cells := append(list.cells(entry), view.actions(entry))
		table.Rows = append(table.Rows, Row{Key: entry.Name, Ticked: slices.Contains(ticked, entry.Name), Cells: cells})
	}
	paging := shown.Paging
	if paging.Previous == "" && paging.Next == "" {
		paging.Count = counted(len(shown.Items), "item")
	}
	mode := defaultPermission
	if r.PostForm.Has(fieldMode) {
		mode = r.PostFormValue(fieldMode)
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "file-manager", Page{
		Title:      fileManagerTitle,
		Breadcrumb: []Link{UserLevel},
		Message:    message,
		Content: FileManager{
			Path:  path,
			Trail: fileTrail(path),
			Toolbar: Toolbar{
				Form: tickedRowsForm, Search: shown.Search, Paging: paging,
				Buttons: []ToolbarButton{{Label: "Upload files to current directory", Path: uploadFormPath(path)}},
			},
			Table:        table,
			Notes:        notesOnListing(listed),
			Mode:         mode,
			Destination:  r.PostFormValue(fieldDestination),
			Destinations: view.destinations(own, shown.Items),
			FolderName:   typedInto(r, makeFolderPath),
			FileName:     typedInto(r, makeFilePath),
			WithTemplate: r.URL.Path == makeFilePath && r.PostFormValue(fieldTemplate) == "on",
			Asking:       asking,

			PermissionPath: permissionPath, MovePath: movePath, CopyPath: copyPath, DeletePath: deleteFilesPath,
			MakeFolderPath: makeFolderPath, MakeFilePath: makeFilePath,
		},
	})
}

// typedInto is the name a request typed when it was posted to the form of path, to show again.
func typedInto(r *http.Request, path string) string {
	if r.URL.Path != path {
		return ""
	}
	return r.PostFormValue(fieldName)
}

// folderView is what the rows of one folder are made from.
type folderView struct {
	path string
	// finished are the account's finished domains, whose site folders can be protected.
	finished []string
}

func finishedDomainNames(own []sites.Domain) []string {
	var names []string
	for _, domain := range own {
		if !domain.NotFinished {
			names = append(names, domain.Name)
		}
	}
	return names
}

// list describes the table of the folder. Its address keeps the folder when it sorts, searches
// and pages.
func (view folderView) list() list[files.Entry] {
	var always []HiddenField
	if view.path != "" {
		always = []HiddenField{{Name: fieldPath, Value: view.path}}
	}
	return list[files.Entry]{
		Path:        filesPath,
		Always:      always,
		SearchLabel: "Find a file",
		SearchIn:    func(entry files.Entry) string { return entry.Name },
		Columns: []listColumn[files.Entry]{
			{Key: "name", Title: "Name", Cell: view.nameCell},
			{
				Key: "size", Title: "Size", Cell: sizeCell,
				Compare: func(a, b files.Entry) int { return cmp.Compare(a.Size, b.Size) },
			},
			{Key: "permission", Title: "Perm.", Cell: func(entry files.Entry) Cell { return Cell{Text: entry.Mode} }},
			{
				Key: "date", Title: "Date", Cell: func(entry files.Entry) Cell { return Cell{Text: momentText(time.Unix(entry.ModifiedUnix, 0))} },
				Compare: func(a, b files.Entry) int { return cmp.Compare(a.ModifiedUnix, b.ModifiedUnix) },
			},
		},
	}
}

// byKindAndName puts a folder's entries in the order the page lists them at first: folders,
// then the rest, each by name.
func byKindAndName(entries []files.Entry) []files.Entry {
	isNotFolder := func(entry files.Entry) bool { return entry.Kind != files.KindFolder }
	slices.SortFunc(entries, func(a, b files.Entry) int {
		if isNotFolder(a) != isNotFolder(b) {
			if isNotFolder(a) {
				return 1
			}
			return -1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return entries
}

// nameCell is an entry's name. A folder's opens it, and a file's downloads it.
func (view folderView) nameCell(entry files.Entry) Cell {
	inside := files.Join(view.path, entry.Name)
	switch entry.Kind {
	case files.KindFolder:
		cell := Cell{Icon: "folder", Text: entry.Name}
		if files.CanOpen(inside) {
			cell.Path = folderPath(inside)
		}
		return cell
	case files.KindLink:
		return Cell{Icon: "link", Text: entry.Name}
	}
	cell := Cell{Icon: "file", Text: entry.Name}
	if entry.Kind == files.KindFile && files.CanOpen(inside) {
		cell.Path = downloadFilePath(inside)
	}
	return cell
}

func sizeCell(entry files.Entry) Cell {
	if entry.Kind != files.KindFile {
		return Cell{Text: noValue}
	}
	return Cell{Text: files.SizeText(entry.Size)}
}

// actions is what can be done with one entry by itself: "Protect" for a folder of a site that
// can be protected, "Edit" for a file up to the editor's size, "Rename" for every entry, "Copy"
// for a file.
func (view folderView) actions(entry files.Entry) Cell {
	inside := files.Join(view.path, entry.Name)
	if !files.CanOpen(inside) {
		return Cell{Text: noValue}
	}
	var links []CellLink
	if protection, canBeProtected := view.protection(inside); entry.Kind == files.KindFolder && canBeProtected {
		links = append(links, CellLink{Name: "Protect", Path: protection})
	}
	if entry.Kind == files.KindFile && entry.Size <= filerules.MaxEditorBytes {
		links = append(links, CellLink{Name: "Edit", Path: editFormPath(inside)})
	}
	links = append(links, CellLink{Name: "Rename", Path: renameFormPath(inside)})
	if entry.Kind == files.KindFile {
		links = append(links, CellLink{Name: "Copy", PostsTo: duplicatePath, Fields: []HiddenField{
			{Name: fieldPath, Value: view.path}, {Name: fieldName, Value: entry.Name},
		}})
	}
	return Cell{Links: links}
}

// protection is Protect a directory for a folder of the home, when the folder is the public_html
// of a finished domain of the account or lies in it, at a path milestone 3's rule takes.
func (view folderView) protection(path string) (string, bool) {
	names := strings.Split(path, "/")
	const publicHTMLDepth = 3
	if len(names) < publicHTMLDepth || names[0] != "domains" || names[2] != "public_html" || !slices.Contains(view.finished, names[1]) {
		return "", false
	}
	inSite := strings.Join(names[publicHTMLDepth:], "/")
	if !sites.CanBeProtected(inSite) {
		return "", false
	}
	return protectPath(names[1], inSite), true
}

func (view folderView) upALevel() Row {
	parent, _ := files.Split(view.path)
	up := Cell{Text: "../ Up a level", Path: folderPath(parent)}
	return Row{CannotBeTicked: true, Cells: []Cell{up, {Text: noValue}, {Text: noValue}, {Text: noValue}, {Text: noValue}}}
}

// destinations are the folders the destination box suggests: the home folder, each domain's
// folder and its public_html, and the folders listed on the page.
func (view folderView) destinations(own []sites.Domain, listed []files.Entry) []string {
	suggested := []string{files.Shown("")}
	for _, domain := range own {
		suggested = append(suggested, files.Shown("domains/"+domain.Name), files.Shown(siteFolder(domain.Name)))
	}
	for _, entry := range listed {
		if inside := files.Join(view.path, entry.Name); entry.Kind == files.KindFolder && files.CanOpen(inside) {
			suggested = append(suggested, files.Shown(inside))
		}
	}
	slices.Sort(suggested)
	return slices.Compact(suggested)
}

// fileTrail names the folder at path from the home folder down; the last part is the folder
// shown.
func fileTrail(path string) []Link {
	var trail []Link
	for _, step := range files.Trail(path) {
		trail = append(trail, Link{Name: step.Name, Path: folderPath(step.Path)})
	}
	trail[len(trail)-1].Path = ""
	return trail
}

// notesOnListing says what a listing leaves out.
func notesOnListing(listed files.Folder) []string {
	var notes []string
	switch {
	case listed.Unshown == 1:
		notes = append(notes, "and 1 entry with a name the panel cannot show. Delete this folder to remove it.")
	case listed.Unshown > 1:
		notes = append(notes, "and "+strconv.Itoa(listed.Unshown)+" entries with names the panel cannot show. Delete this folder to remove them.")
	}
	if listed.IsCut {
		notes = append(notes, "This folder holds more than the file manager lists. The rest is not shown.")
	}
	return notes
}

// answerFilesError answers a request of the file manager that leaves no page of its own to show:
// a path that is no page, a request that was refused, a root service without room, or a failure.
func answerFilesError(w http.ResponseWriter, err error) {
	var notFound *files.NotFoundError
	var refused *files.RefusedError
	switch {
	case errors.As(err, &refused):
		showProblem(w, statusRefusedForm, Problem{
			Title: "Not done", Text: refused.Sentence, Back: Link{Name: "Open the home folder", Path: filesPath},
		})
	case errors.As(err, &notFound):
		showProblem(w, http.StatusNotFound, Problem{
			Title: "Not found", Text: notFound.Sentence, Back: Link{Name: "Open the home folder", Path: filesPath},
		})
	case errors.Is(err, files.ErrBusy):
		w.Header().Set("Retry-After", strconv.Itoa(fileRoomRetrySeconds))
		showProblem(w, http.StatusServiceUnavailable, Problem{Title: "The server is busy", Text: err.Error()})
	default:
		fail(w, err)
	}
}
