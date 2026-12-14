package web

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// This file holds Directory password protection of User level (098), the list of the chosen
// domain's protected folders, and Find a directory to password protect (099), which walks the
// folders of the domain's site. Protect a directory (100) is in protectdirectory.go.

const (
	protectedDirectoriesTitle = "Directory password protection"
	findDirectoryTitle        = "Find a directory to password protect"
)

func protectedDirectoriesPath(domain string) string {
	return "/user/domains/" + domain + "/protected-directories"
}

// findDirectoryPath is Find a directory for one folder of a domain's site; folder is its path
// under public_html, empty for public_html itself.
func findDirectoryPath(domain, folder string) string {
	return protectedDirectoriesPath(domain) + "/find?" + folderQuery(folder)
}

// protectPath is Protect a directory for one folder of a domain's site.
func protectPath(domain, folder string) string {
	return protectedDirectoriesPath(domain) + "/protect?" + folderQuery(folder)
}

func folderQuery(folder string) string {
	return url.Values{sites.FieldPath: {folder}}.Encode()
}

func (site *site) addProtectedDirectoryRoutes(mux *http.ServeMux) {
	const pages = domainPagesPath + "protected-directories"
	mux.Handle("GET "+pages, site.atDomain(site.showProtectedDirectories))
	mux.Handle("GET "+pages+"/find", site.atDomain(site.findDirectory))
	mux.Handle("GET "+pages+"/protect", site.atDomain(site.protectDirectoryForm))
	mux.Handle("POST "+pages+"/protect", site.atDomain(site.saveProtection))
	mux.Handle("POST "+pages+"/users/delete", site.atDomain(site.deleteDirectoryUsers))
}

func (site *site) showProtectedDirectories(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	folders, err := site.sites.ProtectedFolders(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	list := list[sites.ProtectedFolder]{
		Path:     protectedDirectoriesPath(domain.Name),
		SearchIn: func(folder sites.ProtectedFolder) string { return folder.Path },
		Columns: []listColumn[sites.ProtectedFolder]{
			{Key: "directory", Title: "Current protected directories", Cell: func(folder sites.ProtectedFolder) Cell {
				return Cell{Text: sites.ShownFolder(domain.Name, folder.Path), Path: protectPath(domain.Name, folder.Path)}
			}},
			{Key: "prompt", Title: "Prompt", Cell: func(folder sites.ProtectedFolder) Cell { return Cell{Text: folder.Prompt} }},
			{
				Key: "users", Title: "Users",
				Cell:    func(folder sites.ProtectedFolder) Cell { return Cell{Text: strconv.Itoa(len(folder.Users))} },
				Compare: func(a, b sites.ProtectedFolder) int { return cmp.Compare(len(a.Users), len(b.Users)) },
			},
		},
	}
	shown := list.show(list.query(r), folders)
	table := Table{Label: protectedDirectoriesTitle, Columns: shown.Columns}
	for _, folder := range shown.Items {
		table.Rows = append(table.Rows, Row{Cells: list.cells(folder)})
	}
	toolbar := Toolbar{
		Buttons: []ToolbarButton{{Label: findDirectoryTitle, Path: findDirectoryPath(domain.Name, "")}},
		Paging:  shown.Paging,
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "plain-list", Page{
		Title:      protectedDirectoriesTitle,
		Breadcrumb: domainBreadcrumb(domain.Name),
		Content:    PlainList{Toolbar: toolbar, Table: table},
	})
}

// FindDirectory is the data of the page "find-directory".
type FindDirectory struct {
	// Trail is the folder shown, from the account's home folder down to it. A part without a
	// Path is text: browsing stays inside the site's folder.
	Trail []Link
	Table Table
	// Notes are lines under the table about the folders it does not list.
	Notes []string
}

// findDirectory shows the folders inside one folder of the domain's site. A path that is no
// folder of the site is an address that is no page.
func (site *site) findDirectory(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	path := r.URL.Query().Get(sites.FieldPath)
	list, err := site.sites.Folders(r.Context(), domain, path)
	var brokenRule *accounts.FieldError
	if errors.As(err, &brokenRule) || (err == nil && !list.Exists) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	table := Table{Label: findDirectoryTitle, Columns: []Column{{Title: "Name"}, {Title: "Perm."}, {Title: "Date"}, {Title: "Action"}}}
	if path != "" {
		const none = "-"
		upALevel := Cell{Text: "../ Up a level", Path: findDirectoryPath(domain.Name, parentFolder(path))}
		table.Rows = append(table.Rows, Row{Cells: []Cell{upALevel, {Text: none}, {Text: none}, {Text: none}}})
	}
	for _, folder := range list.Folders {
		table.Rows = append(table.Rows, folderRow(domain.Name, path, folder))
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "find-directory", Page{
		Title:      findDirectoryTitle,
		Breadcrumb: domainBreadcrumb(domain.Name, Link{Name: protectedDirectoriesTitle, Path: protectedDirectoriesPath(domain.Name)}),
		Actions:    []Link{{Name: "Protect this directory", Path: protectPath(domain.Name, path)}},
		Content:    FindDirectory{Trail: folderTrail(domain.Name, path), Table: table, Notes: notesOnFolders(list)},
	})
}

// folderRow is the row of one folder inside the folder at path: its name leads deeper, "Protect"
// to Protect a directory for it and "Rename" to the file manager's Rename. A folder that lies
// deeper than a path can name is listed without any of them.
func folderRow(domain, path string, folder sites.Folder) Row {
	name, action := Cell{Text: folder.Name}, Cell{Text: "-"}
	if inside := childFolder(path, folder.Name); sites.CanBeProtected(inside) {
		name.Path = findDirectoryPath(domain, inside)
		action = Cell{Links: []CellLink{
			{Name: "Protect", Path: protectPath(domain, inside)},
			{Name: "Rename", Path: renameFormPath(siteFolder(domain) + "/" + inside)},
		}}
	}
	modified := time.Unix(folder.ModifiedUnix, 0).In(time.Local).Format(dateLayout)
	return Row{Cells: []Cell{name, {Text: fmt.Sprintf("%o", folder.Mode)}, {Text: modified}, action}}
}

func childFolder(path, name string) string {
	if path == "" {
		return name
	}
	return path + "/" + name
}

// parentFolder is the folder a folder lies in; for a folder of public_html, public_html itself.
func parentFolder(path string) string {
	lastSlash := strings.LastIndexByte(path, '/')
	if lastSlash < 0 {
		return ""
	}
	return path[:lastSlash]
}

// folderTrail names the folder at path from the account's home folder down. The parts above
// public_html are text, public_html and the folders under it lead to themselves, and the last
// part is the folder shown.
func folderTrail(domain, path string) []Link {
	trail := []Link{{Name: "/"}, {Name: "domains"}, {Name: domain}, {Name: "public_html", Path: findDirectoryPath(domain, "")}}
	if path != "" {
		walked := ""
		for _, name := range strings.Split(path, "/") {
			walked = childFolder(walked, name)
			trail = append(trail, Link{Name: name, Path: findDirectoryPath(domain, walked)})
		}
	}
	trail[len(trail)-1].Path = ""
	return trail
}

// notesOnFolders says what a listing leaves out.
func notesOnFolders(list sites.FolderList) []string {
	var notes []string
	if list.Unprotectable > 0 {
		notes = append(notes, "and "+counted(list.Unprotectable, "folder")+" with names the panel cannot protect")
	}
	if list.IsCut {
		notes = append(notes, "This folder holds more than is listed here.")
	}
	return notes
}
