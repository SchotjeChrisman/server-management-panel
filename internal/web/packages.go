package web

import (
	"cmp"
	"errors"
	"net/http"
	"net/url"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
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
	// The pages call the API, which writes the Activity log.
	at := func(handler levelHandler) http.Handler {
		return pages.site.through(pages.level, handler)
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

// apiPath is where the API has these packages, or the one of this name.
func (pages packagePages) apiPath(name ...string) string {
	path := api.PackagesPath(pages.kind)
	for _, part := range name {
		path += "/" + url.PathEscape(part)
	}
	return path
}

// listed returns the actor's packages of these pages' kind, as the API lists them.
func (pages packagePages) listed(r *http.Request) ([]api.Package, error) {
	var list api.PackageList
	err := pages.site.callAPI(r, http.MethodGet, pages.apiPath(), nil, &list)
	return list.Packages, err
}

const addPackageTitle = "Add package"

func (pages packagePages) showList(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showListWith(w, r, actor, http.StatusOK, nil, Alert{})
}

// showListWith shows the list. After a refused request, ticked holds the rows that were ticked
// and message says why nothing was deleted.
func (pages packagePages) showListWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert) {
	packages, err := pages.listed(r)
	if err != nil {
		answerServiceError(w, err)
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
func (pages packagePages) listView() list[api.Package] {
	name := func(pkg api.Package) Cell { return Cell{Text: pkg.Name, Path: pages.editPath(pkg.Name)} }
	return list[api.Package]{
		Path:        pages.list.Path,
		SearchLabel: "Find a package",
		SearchIn:    func(pkg api.Package) string { return pkg.Name },
		Columns: []listColumn[api.Package]{
			{Key: "name", Title: "Package", Cell: name},
			megabytesColumn("bandwidth", "Bandwidth", func(limits accounts.Limits) accounts.Limit { return limits.BandwidthMB }),
			megabytesColumn("disk_space", "Disk space", func(limits accounts.Limits) accounts.Limit { return limits.DiskSpaceMB }),
			limitColumn("domains", "Domains", func(limits accounts.Limits) accounts.Limit { return limits.Domains }),
			pages.lastColumn(),
		},
	}
}

// lastColumn is the one column that differs between the two kinds of package.
func (pages packagePages) lastColumn() listColumn[api.Package] {
	if pages.kind == accounts.KindReseller {
		return limitColumn("ips", "IPs", func(limits accounts.Limits) accounts.Limit { return limits.IPs })
	}
	return limitColumn("email_accounts", "E-mail accounts", func(limits accounts.Limits) accounts.Limit { return limits.EmailAccounts })
}

// limitColumn is a column that shows one limit of a package and sorts by its number.
func limitColumn(key, title string, limit func(accounts.Limits) accounts.Limit) listColumn[api.Package] {
	of := func(pkg api.Package) accounts.Limit { return limit(pkg.Limits.AccountLimits()) }
	return listColumn[api.Package]{
		Key: key, Title: title,
		Cell:    func(pkg api.Package) Cell { return Cell{Text: limitText(of(pkg))} },
		Compare: func(a, b api.Package) int { return compareLimits(of(a), of(b)) },
	}
}

// megabytesColumn is limitColumn for the two limits counted in megabytes.
func megabytesColumn(key, title string, limit func(accounts.Limits) accounts.Limit) listColumn[api.Package] {
	column := limitColumn(key, title, limit)
	column.Cell = func(pkg api.Package) Cell { return Cell{Text: megabytesText(limit(pkg.Limits.AccountLimits()))} }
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

// deletePackages deletes the ticked rows, one request each. A ticked name that is not on the list
// refuses the whole request before anything is sent; past that a row the API refuses stops the rest.
func (pages packagePages) deletePackages(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	listed, err := pages.listed(r)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	names := slices.Compact(slices.Sorted(slices.Values(ticked)))
	for _, name := range names {
		if !slices.ContainsFunc(listed, func(pkg api.Package) bool { return pkg.Name == name }) {
			refuse(w)
			return
		}
	}
	for _, name := range names {
		if err := pages.site.callAPI(r, http.MethodDelete, pages.apiPath(name), nil, nil); err != nil {
			if fieldError := errorForForm(w, err); fieldError != nil {
				pages.showListWith(w, r, actor, statusRefusedForm, ticked, refusalMessage(fieldError))
			}
			return
		}
	}
	if len(names) == 0 {
		// Nothing was ticked, so nothing happened that a notice could tell of.
		http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
		return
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
	err := pages.sendNewPackage(r, typed)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showAddForm(w, r, actor, statusRefusedForm, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.list.Path, noticePackageAdded)
}

// sendNewPackage sends the API the Add package form. The limits are read by the rule the API reads
// them by, so a field that is no number is refused with the API's sentence before anything is sent.
func (pages packagePages) sendNewPackage(r *http.Request, typed accounts.PackageForm) error {
	limits, err := accounts.ParseLimits(typed.Limits, pages.kind)
	if err != nil {
		return err
	}
	body := api.NewPackage{Name: typed.Name, Limits: api.LimitsOf(limits)}
	return onPackageNameField(pages.site.callAPI(r, http.MethodPost, pages.apiPath(), body, nil))
}

// onPackageNameField puts a refusal of the package's name under the form's field of the name.
func onPackageNameField(err error) error {
	var fieldError *accounts.FieldError
	if errors.As(err, &fieldError) && fieldError.Field == api.FieldPackageName {
		return &accounts.FieldError{Field: accounts.FieldPackageName, Message: fieldError.Message}
	}
	return err
}
