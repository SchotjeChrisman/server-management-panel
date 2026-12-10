package web

import (
	"net/http"
	"slices"

	"serverpanel/internal/accounts"
)

// packagePages is the pages about the signed-in account's own packages of one kind: the list
// with its delete button, and the Add package form. Admin level has them for reseller packages
// and Reseller level for user packages.
type packagePages struct {
	site  *site
	level accounts.Level
	kind  accounts.PackageKind
	list  Link // the list; the Add package form and the delete route are below its path
}

// addRoutes registers the pages. With a list at /admin/reseller-packages they are:
//
//	GET  /admin/reseller-packages          the list
//	GET  /admin/reseller-packages/add      the Add package form
//	POST /admin/reseller-packages/add      add the package
//	POST /admin/reseller-packages/delete   delete the ticked rows
func (pages packagePages) addRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler {
		return pages.site.at(pages.level, handler)
	}
	mux.Handle("GET "+pages.list.Path, at(pages.showList))
	mux.Handle("GET "+pages.addPath(), at(pages.addForm))
	mux.Handle("POST "+pages.addPath(), at(pages.addPackage))
	mux.Handle("POST "+pages.deletePath(), at(pages.deletePackages))
}

func (pages packagePages) addPath() string {
	return pages.list.Path + "/add"
}

func (pages packagePages) deletePath() string {
	return pages.list.Path + "/delete"
}

const addPackageTitle = "Add package"

func (pages packagePages) showList(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showListWith(w, r, actor, http.StatusOK, nil, Alert{})
}

// showListWith shows the list. After a refused request, ticked holds the rows that were ticked
// and message says why nothing was deleted.
func (pages packagePages) showListWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert) {
	packages, err := pages.site.accounts.Packages(r.Context(), actor, pages.kind)
	if err != nil {
		fail(w, err)
		return
	}
	table := Table{
		Label:   pages.list.Name,
		Columns: []string{"Package", "Bandwidth", "Disk space", "Domains", pages.lastColumn()},
		Rows:    pages.rows(packages, ticked),
	}
	buttons := []ToolbarButton{{Label: addPackageTitle, Path: pages.addPath()}}
	question := ConfirmDialog{
		Title:   "Delete the ticked packages?",
		Text:    "Accounts keep the limits they have. This cannot be undone.",
		Confirm: "Delete selected",
		PostsTo: pages.deletePath(),
	}
	showInFrame(w, status, actor, pages.level, "ticked-list", Page{
		Title:       pages.list.Name,
		Description: "A package that an account still has cannot be deleted.",
		Breadcrumb:  []Link{levelLink(pages.level)},
		Message:     message,
		Content:     newTickedList(table, buttons, question),
	})
}

// lastColumn is the one column that differs between the two kinds of package.
func (pages packagePages) lastColumn() string {
	if pages.kind == accounts.KindReseller {
		return "IPs"
	}
	return "E-mail accounts"
}

func (pages packagePages) rows(packages []accounts.Package, ticked []string) []Row {
	var rows []Row
	for _, pkg := range packages {
		last := pkg.Limits.EmailAccounts
		if pages.kind == accounts.KindReseller {
			last = pkg.Limits.IPs
		}
		rows = append(rows, Row{
			Key:    pkg.Name,
			Ticked: slices.Contains(ticked, pkg.Name),
			Cells: []Cell{
				{Text: pkg.Name},
				{Text: megabytesText(pkg.Limits.BandwidthMB)},
				{Text: megabytesText(pkg.Limits.DiskSpaceMB)},
				{Text: limitText(pkg.Limits.Domains)},
				{Text: limitText(last)},
			},
		})
	}
	return rows
}

func (pages packagePages) deletePackages(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	err := pages.site.accounts.DeletePackages(r.Context(), actor, pages.kind, ticked)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showListWith(w, r, actor, statusRefusedForm, ticked, refusalMessage(fieldError))
		}
		return
	}
	http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
}

func (pages packagePages) addForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showAddForm(w, actor, http.StatusOK, accounts.PackageForm{}, nil)
}

// showAddForm shows the Add package form. After a refused request, typed holds what was typed
// and fieldError what was wrong with it.
func (pages packagePages) showAddForm(w http.ResponseWriter, actor accounts.Account, status int, typed accounts.PackageForm, fieldError *accounts.FieldError) {
	name := Field{
		Kind: Text, Name: accounts.FieldPackageName, Label: "Package name", Value: typed.Name, Required: true, Wide: true,
		Help: "1 to 32 letters, digits, _ or -.",
	}
	form := Form{
		Action:     pages.addPath(),
		Columns:    3,
		Submit:     "Save",
		CancelPath: pages.list.Path,
		Fields:     append([]Field{name}, limitFields(typed.Limits, pages.kind)...),
	}
	if fieldError != nil {
		form = form.withError(fieldError)
	}
	showInFrame(w, status, actor, pages.level, "one-form", Page{
		Title:       addPackageTitle,
		Description: limitsDescription,
		Breadcrumb:  []Link{levelLink(pages.level), pages.list},
		Content:     form,
	})
}

func (pages packagePages) addPackage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := accounts.PackageForm{Name: r.PostFormValue(accounts.FieldPackageName), Limits: readLimits(r)}
	// The kind is the one of these pages and the owner is the session's account.
	_, err := pages.site.accounts.AddPackage(r.Context(), actor, pages.kind, typed)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showAddForm(w, actor, statusRefusedForm, typed, fieldError)
		}
		return
	}
	http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
}
