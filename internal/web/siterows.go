package web

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what the pages share that list rows hanging on one domain, with a short form
// above them that adds a row and a button under them that deletes the ticked ones: Subdomains,
// Domain pointers, Site redirection, Mime types, Apache handlers, Cron jobs, DNS records and MX
// records of User level, under /user/domains/{domain}/ for a domain of the session's account,
// and the zone of a domain under DNS administration of Admin level. Each page describes itself
// as a rowsPage in its own file.

// domainPagesPath is where the pages of one domain are.
const domainPagesPath = "/user/domains/{domain}/"

// SiteRows is the data of the page "site-rows".
type SiteRows struct {
	// Add is the form that adds a row: its Action, Fields, Submit and Error.
	Add Form
	// Suffix are words behind the form's first box, such as ".example.com" behind the label of
	// a subdomain; empty: none.
	Suffix string
	// HasLabels says the boxes of the form have their labels above them. Without it the labels
	// are for screen readers and the boxes say themselves what they take.
	HasLabels bool
	// Setting is a form of its own between the one that adds and the rows, such as the switch of
	// the adult filter on Spam filters; no Action: none.
	Setting Form
	Table   Table
	// Below is a sentence under the table; empty: none.
	Below string
	// DeletePath is where "Delete selected" posts the ticked rows.
	DeletePath     string
	DeleteIsDanger bool
	// DeleteTick is a tick box that is posted along with the ticked rows; no Name: none.
	DeleteTick Field
	// Confirm is the question "Delete selected" opens, whose button posts the ticked rows; no
	// ID: the button posts them itself.
	Confirm ConfirmDialog
}

// rowsPage describes one of the pages.
type rowsPage struct {
	name string // the title, and what the home page calls the link
	// segment is the page's part of the address behind the domain, such as "subdomains", and
	// addSegment that of the route that adds a row behind it, such as "create".
	segment     string
	addSegment  string
	description string
	// describe returns the description of a page whose description names the domain's account;
	// nil: description.
	describe func(domain sites.Domain) string
	// form returns the form that adds a row: the Fields and Submit of Add, Suffix and
	// HasLabels. typed is what a refused request carried; nil on a first view.
	form func(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows
	// table lists the rows of the domain, each with the name a delete request calls it as its Key.
	table func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error)
	// below returns the sentence under the table; nil: none.
	below func(ctx context.Context, site *site, domain sites.Domain) (string, error)
	// add adds the row the form describes, and remove deletes the ticked rows; form is the
	// request's, for what is posted along. notice is a sentence about the change that the
	// page's notice says instead of its own text; empty: its own.
	add    func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error)
	remove func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error)
	// whatAdds and whatDeletes name the Activity entries of the two jobs. The log asks for
	// them when the job begins, and so after everything in the form passed its rule.
	whatAdds    func(domain string, form url.Values) string
	whatDeletes func(domain string) string
	// noticeAdded and noticeDeleted are the keys of the notices after the two.
	noticeAdded    string
	noticeDeleted  string
	deleteIsDanger bool
	deleteTick     Field
	// deleteQuestion is asked before the ticked rows are deleted: its Title, Text and Confirm.
	// No Title: none is asked.
	deleteQuestion ConfirmDialog
	// isOpenTo says whether an account may use the page for one of its domains; nil: every
	// account may. A domain the page is not open for is refused like another account's.
	isOpenTo func(actor accounts.Account, domain sites.Domain) bool
	// adminList, when it has a Path, puts the page at Admin level under that list, for any
	// finished domain of the server, at the list's address with the domain behind it and with
	// the domain as its title. Without one the page is of User level under domainPagesPath, for
	// a domain of the session's account.
	adminList Link
}

// link returns the page for one domain, as the home page of User level leads to it.
func (page rowsPage) link(domain string) Link {
	return Link{Name: page.name, Path: page.path(domain)}
}

func (page rowsPage) path(domain string) string {
	if page.isAtAdminLevel() {
		return page.adminList.Path + "/" + domain
	}
	return "/user/domains/" + domain + "/" + page.segment
}

func (page rowsPage) isAtAdminLevel() bool {
	return page.adminList.Path != ""
}

// frame returns what the frame of the page shows for a domain.
func (page rowsPage) frame(domain string) (level accounts.Level, title string, breadcrumb []Link) {
	if page.isAtAdminLevel() {
		return accounts.LevelAdmin, domain, []Link{AdminLevel, page.adminList}
	}
	return accounts.LevelUser, page.name, domainBreadcrumb(domain)
}

func (site *site) addRowsPageRoutes(mux *http.ServeMux, page rowsPage) {
	guard := site.atDomain
	if page.isAtAdminLevel() {
		guard = site.atAnyFinishedDomain
	}
	forDomain := func(handler func(w http.ResponseWriter, r *http.Request, actor accounts.Account, page rowsPage, domain sites.Domain)) http.Handler {
		return guard(func(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
			if page.isOpenTo != nil && !page.isOpenTo(actor, domain) {
				refuse(w)
				return
			}
			handler(w, r, actor, page, domain)
		})
	}
	pagePath := page.path(pathDomain)
	mux.Handle("GET "+pagePath, forDomain(site.showRows))
	mux.Handle("POST "+pagePath+"/"+page.addSegment, forDomain(site.addRow))
	mux.Handle("POST "+pagePath+"/delete", forDomain(site.deleteRows))
}

// pathDomain stands for the domain in the pattern of a route.
const pathDomain = "{domain}"

// domainHandler handles a request of User level about one domain of the session's account.
type domainHandler func(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain)

// atDomain guards a route under domainPagesPath: a session of User level, and in the address a
// domain of its account.
func (site *site) atDomain(handler domainHandler) http.Handler {
	return site.at(accounts.LevelUser, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		domain, isOwn := site.domainInAddress(w, r, actor)
		if isOwn {
			handler(w, r, actor, domain)
		}
	})
}

// atAnyFinishedDomain guards a route of Admin level about one domain: a session of Admin level,
// and in the address a finished domain of any account. Any other name is refused.
func (site *site) atAnyFinishedDomain(handler domainHandler) http.Handler {
	return site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		all, err := site.sites.All(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		position := slices.IndexFunc(all, func(domain sites.Domain) bool {
			return domain.Name == r.PathValue("domain") && !domain.NotFinished
		})
		if position < 0 {
			refuse(w)
			return
		}
		handler(w, r, actor, all[position])
	})
}

// domainPage is a page about one domain that is under domainPagesPath and lists no rows of
// the kind a rowsPage does.
type domainPage struct {
	name    string // the title, and what the home page calls the link
	segment string // the page's part of the address behind the domain
}

func (page domainPage) path(domain string) string {
	return "/user/domains/" + domain + "/" + page.segment
}

// link returns the page for one domain, as the home page and a breadcrumb lead to it.
func (page domainPage) link(domain string) Link {
	return Link{Name: page.name, Path: page.path(domain)}
}

// domainBreadcrumb is the breadcrumb of a page about one domain: the level, the domain, and
// the pages of the domain the page lies under.
func domainBreadcrumb(domain string, under ...Link) []Link {
	return append([]Link{UserLevel, {Name: domain, Path: chosenDomainPath(domain)}}, under...)
}

// domainInAddress returns the domain the address of a request names. It must be a domain of
// the session's account; any other is refused here, like one that does not exist.
func (site *site) domainInAddress(w http.ResponseWriter, r *http.Request, actor accounts.Account) (domain sites.Domain, isOwn bool) {
	named, err := site.sites.Named(r.Context(), actor, []string{r.PathValue("domain")})
	if err != nil {
		answerServiceError(w, err)
		return sites.Domain{}, false
	}
	return named[0], true
}

// rowsState is what a page shows beside the rows as they are stored. After a request that was
// refused or failed it holds what was typed and ticked and why nothing was done.
type rowsState struct {
	status   int
	typed    url.Values
	addError *accounts.FieldError
	ticked   []string
	message  Alert
}

func (site *site) showRows(w http.ResponseWriter, r *http.Request, actor accounts.Account, page rowsPage, domain sites.Domain) {
	site.showRowsWith(w, r, actor, page, domain, rowsState{status: http.StatusOK})
}

func (site *site) showRowsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, page rowsPage, domain sites.Domain, state rowsState) {
	table, err := page.table(r.Context(), site, actor, domain)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	table.Label = page.name
	table.Form = tickedRowsForm
	for position := range table.Rows {
		table.Rows[position].Ticked = slices.Contains(state.ticked, table.Rows[position].Key)
	}
	content := page.form(actor, domain, state.typed)
	content.Add.Action = page.path(domain.Name) + "/" + page.addSegment
	if state.addError != nil {
		content.Add = content.Add.withError(state.addError)
	}
	content.Table = table
	if page.below != nil {
		if content.Below, err = page.below(r.Context(), site, domain); err != nil {
			fail(w, err)
			return
		}
	}
	content.DeletePath = page.path(domain.Name) + "/delete"
	content.DeleteIsDanger = page.deleteIsDanger
	content.DeleteTick = page.deleteTick
	content.DeleteTick.Checked = state.typed.Has(page.deleteTick.Name)
	if page.deleteQuestion.Title != "" {
		content.Confirm = page.deleteQuestion
		content.Confirm.ID, content.Confirm.Form, content.Confirm.PostsTo = confirmDelete, tickedRowsForm, content.DeletePath
	}
	description := page.description
	if page.describe != nil {
		description = page.describe(domain)
	}
	level, title, breadcrumb := page.frame(domain.Name)
	showInFrame(w, r, state.status, actor, level, "site-rows", Page{
		Title:       title,
		Description: description,
		Breadcrumb:  breadcrumb,
		Message:     state.message,
		Content:     content,
	})
}

func (site *site) addRow(w http.ResponseWriter, r *http.Request, actor accounts.Account, page rowsPage, domain sites.Domain) {
	watcher := site.watchJobs(r, domain.Username, func(domain string) string { return page.whatAdds(domain, r.PostForm) })
	notice, err := page.add(r.Context(), site, actor, domain, r.PostForm, watcher)
	site.answerRowChange(w, r, actor, page, domain, err, rowsState{typed: r.PostForm}, page.noticeAdded, notice)
}

func (site *site) deleteRows(w http.ResponseWriter, r *http.Request, actor accounts.Account, page rowsPage, domain sites.Domain) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, page.path(domain.Name), http.StatusSeeOther)
		return
	}
	watcher := site.watchJobs(r, domain.Username, page.whatDeletes)
	notice, err := page.remove(r.Context(), site, actor, domain, ticked, r.PostForm, watcher)
	// What was posted along with the ticked rows is shown again, but not in the form that adds.
	var posted url.Values
	if r.PostForm.Has(page.deleteTick.Name) {
		posted = url.Values{page.deleteTick.Name: {"on"}}
	}
	site.answerRowChange(w, r, actor, page, domain, err, rowsState{typed: posted, ticked: ticked}, page.noticeDeleted, notice)
}

// answerRowChange answers a request that added a row or deleted the ticked ones. err is what
// the sites answered. A refusal and a failure show the page again as state has it, with the
// reason: under its field or, for the ticked rows and for a change the server did not take, as
// the page's message. A change that worked sends the browser on to the notice of the key, or,
// when the sites said a sentence about it, shows the list with that sentence in the notice,
// since a sentence that names a row cannot travel in the address.
func (site *site) answerRowChange(w http.ResponseWriter, r *http.Request, actor accounts.Account, page rowsPage, domain sites.Domain, err error, state rowsState, noticeKey, notice string) {
	if err == nil && notice == "" {
		sendOnWithNotice(w, r, page.path(domain.Name), noticeKey)
		return
	}
	if err == nil {
		message := notices[noticeKey]
		message.Text = notice
		site.showRowsWith(w, r, actor, page, domain, rowsState{status: http.StatusOK, message: message})
		return
	}
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	state.status, state.message = why.status, why.message
	if refused := why.fieldError; refused != nil {
		if refused.Field == "" || len(state.ticked) > 0 {
			state.message = refusalMessage(refused)
		} else {
			state.addError = refused
		}
	}
	site.showRowsWith(w, r, actor, page, domain, state)
}

// notDone says why a change of a domain was not made, for the page that asked for it to show
// again: the message of a change the server did not take, or the refusal of what was typed or
// ticked.
type notDone struct {
	status     int
	message    Alert
	fieldError *accounts.FieldError
}

// whyNotDone sorts the error the sites answered a change of a domain with. A failure of the
// server and a refusal are for the page to show; anything else is answered here, and isForPage
// is false. The words about a failure are the panel's own; the root service's output goes to
// the server's log and to Activity.
func whyNotDone(w http.ResponseWriter, actor accounts.Account, domain sites.Domain, err error) (why notDone, isForPage bool) {
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		log.Printf("a change of the domain %s of %s failed: %v", domain.Name, actor.Username, err)
		message := Alert{Kind: Failure, Title: "The server did not do this", Text: failed.Reason}
		return notDone{status: http.StatusInternalServerError, message: message}, true
	}
	fieldError := errorForForm(w, err)
	if fieldError == nil {
		return notDone{}, false
	}
	return notDone{status: statusRefusedForm, fieldError: fieldError}, true
}
