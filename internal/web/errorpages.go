package web

import (
	"net/http"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// This file holds Error pages of User level (101) and the page that edits one (102): what the
// chosen domain's site shows on an error. A page of the account's own is a file in the site's
// folder, so nothing of it is stored in the panel: both pages ask the server what is there.

const errorPagesTitle = "Error pages"

// errorPageKind is one of the errors a site can show a page of the account's own for.
type errorPageKind struct {
	code      int
	name      string
	shownWhen string
}

var errorPageKinds = []errorPageKind{
	{401, "401 Unauthorized", "A password was needed and was missing or wrong"},
	{403, "403 Forbidden", "The visitor may not see this address"},
	{404, "404 Not found", "The address does not exist"},
	{500, "500 Internal server error", "A script failed"},
}

// fileName is the file in the site's folder that is the account's own page: "404.shtml".
func (kind errorPageKind) fileName() string {
	return strconv.Itoa(kind.code) + ".shtml"
}

// viewPath is where the site itself serves the file of the account's own page.
func (kind errorPageKind) viewPath(domain string) string {
	return "http://" + domain + "/" + kind.fileName()
}

func errorPagesPath(domain string) string {
	return "/user/domains/" + domain + "/error-pages"
}

func (kind errorPageKind) path(domain string) string {
	return errorPagesPath(domain) + "/" + strconv.Itoa(kind.code)
}

func (site *site) addErrorPageRoutes(mux *http.ServeMux) {
	const pages = domainPagesPath + "error-pages"
	mux.Handle("GET "+pages, site.atDomain(site.showErrorPages))
	mux.Handle("GET "+pages+"/{code}", site.atDomain(site.errorPageForm))
	mux.Handle("POST "+pages+"/{code}", site.atDomain(site.saveErrorPage))
	mux.Handle("POST "+pages+"/{code}/reset", site.atDomain(site.resetErrorPage))
}

// errorPageInAddress returns the error page the {code} of a route names. Anything but one of
// the four codes, written as the list writes it, is an address that is no page.
func errorPageInAddress(w http.ResponseWriter, r *http.Request) (kind errorPageKind, isKind bool) {
	position := slices.IndexFunc(errorPageKinds, func(kind errorPageKind) bool { return strconv.Itoa(kind.code) == r.PathValue("code") })
	if position < 0 {
		http.NotFound(w, r)
		return errorPageKind{}, false
	}
	return errorPageKinds[position], true
}

func (site *site) showErrorPages(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showErrorPagesWith(w, r, actor, domain, http.StatusOK, Alert{})
}

// showErrorPagesWith shows the list; message is why a request from it was not done, if one was.
func (site *site) showErrorPagesWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, status int, message Alert) {
	own, err := site.sites.OwnErrorPages(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	table := Table{Label: errorPagesTitle, Columns: []Column{{Title: "Page"}, {Title: "Shown when"}, {Title: "Now shows"}, {Title: "Action"}}}
	for _, kind := range errorPageKinds {
		shows := ServersPage
		if slices.Contains(own, kind.code) {
			shows = YourPage
		}
		actions := []CellLink{{Name: "Edit", Path: kind.path(domain.Name)}, {Name: "View", Path: kind.viewPath(domain.Name), IsOutside: true}}
		table.Rows = append(table.Rows, Row{Cells: []Cell{{Text: kind.name}, {Text: kind.shownWhen}, {Status: shows}, {Links: actions}}})
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "plain-list", Page{
		Title:      errorPagesTitle,
		Breadcrumb: domainBreadcrumb(domain.Name),
		Message:    message,
		Content:    PlainList{Table: table},
	})
}

// ErrorPageEditor is the data of the page "error-page".
type ErrorPageEditor struct {
	// Form has the Action, the one box that holds the text, the Submit and the Error.
	Form Form
	// Replaces warns that a file is there which was not made on this page; no Title: none.
	Replaces Alert
	// ViewPath is the file on the site itself, and ResetPath where "Use the server's page
	// again" posts.
	ViewPath  string
	ResetPath string
}

// errorPageForm shows the text of the account's own page, or an empty box when there is none
// or the file that is there was not made on this page.
func (site *site) errorPageForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	kind, isKind := errorPageInAddress(w, r)
	if !isKind {
		return
	}
	page, err := site.sites.ErrorPage(r.Context(), domain, kind.code)
	if err != nil {
		fail(w, err)
		return
	}
	editor := newErrorPageEditor(domain.Name, kind, "")
	switch {
	case page.IsEditable:
		editor.Form.Fields[0].Value = page.Text
	case page.Exists:
		editor.Replaces = Alert{
			Kind:  Warning,
			Title: "The file public_html/" + kind.fileName() + " was not made on this page",
			Text:  "The site shows it as it is. Saving a text here replaces it.",
		}
	}
	showErrorPageEditor(w, r, actor, domain, kind, editor, notDone{status: http.StatusOK})
}

func newErrorPageEditor(domain string, kind errorPageKind, text string) ErrorPageEditor {
	return ErrorPageEditor{
		Form: Form{
			Action: kind.path(domain),
			Submit: "Save",
			Fields: []Field{{
				Kind: Textarea, Name: sites.FieldErrorPageText, Label: "Text of the page", HidesLabel: true,
				Value: text, Rows: 14, Required: true,
			}},
		},
		ViewPath:  kind.viewPath(domain),
		ResetPath: kind.path(domain) + "/reset",
	}
}

// showErrorPageEditor shows the page; why is the answer's status and, after a request that
// was refused or failed, the reason.
func showErrorPageEditor(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, kind errorPageKind, editor ErrorPageEditor, why notDone) {
	if why.fieldError != nil {
		editor.Form = editor.Form.withError(why.fieldError)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "error-page", Page{
		Title:       kind.fileName(),
		Description: "Saved as public_html/" + kind.fileName() + ". Uploading a file with that name does the same.",
		Breadcrumb:  domainBreadcrumb(domain.Name, Link{Name: errorPagesTitle, Path: errorPagesPath(domain.Name)}),
		Message:     why.message,
		Content:     editor,
	})
}

// saveErrorPage handles Save. A text that is refused or that the server did not take is shown
// again as it was typed.
func (site *site) saveErrorPage(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	kind, isKind := errorPageInAddress(w, r)
	if !isKind {
		return
	}
	typed := r.PostFormValue(sites.FieldErrorPageText)
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Save error page " + strconv.Itoa(kind.code) + " of " + domain })
	err := site.sites.SaveErrorPage(r.Context(), actor, domain.Name, kind.code, typed, watcher)
	if err == nil {
		sendOnWithNotice(w, r, kind.path(domain.Name), noticeErrorPageSaved)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		showErrorPageEditor(w, r, actor, domain, kind, newErrorPageEditor(domain.Name, kind, typed), why)
	}
}

// resetErrorPage handles "Use the server's page again" and leads back to the list, which says
// what the site shows now.
func (site *site) resetErrorPage(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	kind, isKind := errorPageInAddress(w, r)
	if !isKind {
		return
	}
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Reset error page " + strconv.Itoa(kind.code) + " of " + domain })
	err := site.sites.ResetErrorPage(r.Context(), actor, domain.Name, kind.code, watcher)
	if err == nil {
		sendOnWithNotice(w, r, errorPagesPath(domain.Name), noticeErrorPageReset)
		return
	}
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	message := why.message
	if why.fieldError != nil {
		message = refusalMessage(why.fieldError)
	}
	site.showErrorPagesWith(w, r, actor, domain, why.status, message)
}
