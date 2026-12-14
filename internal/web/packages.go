package web

import (
	"cmp"
	"net/http"
	"slices"

	"serverpanel/internal/accounts"
)

// packagePages is the pages about the signed-in account's own packages of one kind: the list
// with its delete button, the Add package form, and the form that edits a package (in
// editpackage.go). Admin level has them for reseller packages and Reseller level for user
// packages.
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
//	GET  /admin/reseller-packages/edit/{name}   the form that edits one package
//	POST /admin/reseller-packages/edit/{name}   save its limits
func (pages packagePages) addRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler {
		return pages.site.at(pages.level, handler)
	}
	mux.Handle("GET "+pages.list.Path, at(pages.showList))
	mux.Handle("GET "+pages.addPath(), at(pages.addForm))
	mux.Handle("POST "+pages.addPath(), at(pages.addPackage))
	mux.Handle("POST "+pages.deletePath(), at(pages.deletePackages))
	mux.Handle("GET "+pages.editPath("{name}"), at(pages.editForm))
	mux.Handle("POST "+pages.editPath("{name}"), at(pages.editPackage))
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
	list := pages.listView()
	shown := list.show(list.query(r), packages)
	var rows []Row
	for _, pkg := range shown.Items {
		rows = append(rows, Row{Key: pkg.Name, Ticked: slices.Contains(ticked, pkg.Name), Cells: list.cells(pkg)})
	}
	table := Table{Label: pages.list.Name, Columns: shown.Columns, Rows: rows}
	toolbar := Toolbar{
		Search:  shown.Search,
		Buttons: []ToolbarButton{{Label: addPackageTitle, Path: pages.addPath()}},
		Paging:  shown.Paging,
	}
	question := ConfirmDialog{
		Title:   "Delete the ticked packages?",
		Text:    "Accounts keep the limits they have. This cannot be undone.",
		Confirm: "Delete selected",
		PostsTo: pages.deletePath(),
	}
	showInFrame(w, r, status, actor, pages.level, "ticked-list", Page{
		Title:       pages.list.Name,
		Description: "A package that an account still has cannot be deleted.",
		Breadcrumb:  []Link{levelLink(pages.level)},
		Message:     message,
		Content:     newTickedList(table, toolbar, question),
	})
}

// listView describes the list to the list view. The name leads to the form that edits the
// package, and the search looks at it.
func (pages packagePages) listView() list[accounts.Package] {
	name := func(pkg accounts.Package) Cell { return Cell{Text: pkg.Name, Path: pages.editPath(pkg.Name)} }
	return list[accounts.Package]{
		Path:        pages.list.Path,
		SearchLabel: "Find a package",
		SearchIn:    func(pkg accounts.Package) string { return pkg.Name },
		Columns: []listColumn[accounts.Package]{
			{Key: "name", Title: "Package", Cell: name},
			megabytesColumn("bandwidth", "Bandwidth", func(limits accounts.Limits) accounts.Limit { return limits.BandwidthMB }),
			megabytesColumn("disk_space", "Disk space", func(limits accounts.Limits) accounts.Limit { return limits.DiskSpaceMB }),
			limitColumn("domains", "Domains", func(limits accounts.Limits) accounts.Limit { return limits.Domains }),
			pages.lastColumn(),
		},
	}
}

// lastColumn is the one column that differs between the two kinds of package.
func (pages packagePages) lastColumn() listColumn[accounts.Package] {
	if pages.kind == accounts.KindReseller {
		return limitColumn("ips", "IPs", func(limits accounts.Limits) accounts.Limit { return limits.IPs })
	}
	return limitColumn("email_accounts", "E-mail accounts", func(limits accounts.Limits) accounts.Limit { return limits.EmailAccounts })
}

// limitColumn is a column that shows one limit of a package and sorts by its number.
func limitColumn(key, title string, limit func(accounts.Limits) accounts.Limit) listColumn[accounts.Package] {
	return listColumn[accounts.Package]{
		Key: key, Title: title,
		Cell:    func(pkg accounts.Package) Cell { return Cell{Text: limitText(limit(pkg.Limits))} },
		Compare: func(a, b accounts.Package) int { return compareLimits(limit(a.Limits), limit(b.Limits)) },
	}
}

// megabytesColumn is limitColumn for the two limits counted in megabytes.
func megabytesColumn(key, title string, limit func(accounts.Limits) accounts.Limit) listColumn[accounts.Package] {
	column := limitColumn(key, title, limit)
	column.Cell = func(pkg accounts.Package) Cell { return Cell{Text: megabytesText(limit(pkg.Limits))} }
	return column
}

// compareLimits orders limits by their number, with unlimited above every number.
func compareLimits(a, b accounts.Limit) int {
	if a.Unlimited != b.Unlimited {
		if a.Unlimited {
			return 1
		}
		return -1
	}
	return cmp.Compare(a.Value, b.Value)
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
	if len(ticked) == 0 {
		// Nothing was ticked, so nothing happened that a notice could tell of.
		http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
		return
	}
	// The account service found every ticked name among the actor's packages.
	for _, name := range slices.Compact(slices.Sorted(slices.Values(ticked))) {
		noteActivity(r, "Delete "+string(pages.kind)+" package "+name, actor.Username)
	}
	sendOnWithNotice(w, r, pages.list.Path, noticePackagesDeleted)
}

func (pages packagePages) addForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showAddForm(w, r, actor, http.StatusOK, accounts.PackageForm{}, nil)
}

// showAddForm shows the Add package form. After a refused request, typed holds what was typed
// and fieldError what was wrong with it.
func (pages packagePages) showAddForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, typed accounts.PackageForm, fieldError *accounts.FieldError) {
	name := Field{
		Kind: Text, Name: accounts.FieldPackageName, Label: "Package name", Value: typed.Name, Required: true, Wide: true,
		Help: "1 to 32 letters, digits, _ or -.",
	}
	pages.showPackageForm(w, r, actor, status, addPackageTitle, pages.packageForm(pages.addPath(), name, typed.Limits), fieldError)
}

// packageForm builds the form of a package: its name, then its limits as typed holds them.
func (pages packagePages) packageForm(action string, name Field, typed accounts.LimitsForm) Form {
	return Form{
		Action:     action,
		Columns:    3,
		Submit:     "Save",
		CancelPath: pages.list.Path,
		Fields:     append([]Field{name}, limitFields(typed, pages.kind)...),
	}
}

// showPackageForm shows the page of a package form under this title. After a refused request,
// fieldError says what was wrong.
func (pages packagePages) showPackageForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, title string, form Form, fieldError *accounts.FieldError) {
	if fieldError != nil {
		form = form.withError(fieldError)
	}
	showInFrame(w, r, status, actor, pages.level, "one-form", Page{
		Title:       title,
		Description: limitsDescription,
		Breadcrumb:  []Link{levelLink(pages.level), pages.list},
		Content:     form,
	})
}

func (pages packagePages) addPackage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := accounts.PackageForm{Name: r.PostFormValue(accounts.FieldPackageName), Limits: readLimits(r)}
	// The kind is the one of these pages and the owner is the session's account.
	added, err := pages.site.accounts.AddPackage(r.Context(), actor, pages.kind, typed)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showAddForm(w, r, actor, statusRefusedForm, typed, fieldError)
		}
		return
	}
	noteActivity(r, "Add "+string(pages.kind)+" package "+added.Name, actor.Username)
	sendOnWithNotice(w, r, pages.list.Path, noticePackageAdded)
}
