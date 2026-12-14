package web

import (
	"context"
	"net/http"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what Forwarders (118), Autoresponders (120) and Vacation messages (122) share:
// the rows of one kind of a domain's mail, a button to the form that creates one, a link on each
// row to the form that changes it, and "Delete selected", which asks the list's ordinary question
// since no mail is lost by it. Each page describes itself as a mailRowsPage in its own file.

// mailRowsPage describes one of the lists, whose rows are made from values of T.
type mailRowsPage[T any] struct {
	domainPage
	// createTitle is the toolbar's button and the title of the form it leads to.
	createTitle string
	// below is the sentence under the table; empty: none.
	below string
	// question is what "Delete selected" asks: its Title and Text.
	question ConfirmDialog
	// rows lists the domain's rows in the list's own order.
	rows func(ctx context.Context, site *site, domain sites.Domain) ([]T, error)
	// columns are the list's columns before the last, which links to the form that changes a row.
	columns []listColumn[T]
	// nameOf is what a row is ticked and changed by, and addressOf what it is called.
	nameOf    func(item T) string
	addressOf func(item T) string
	// remove deletes the ticked rows; whatDeletes names its Activity entry from the domain.
	remove        func(ctx context.Context, site *site, domain sites.Domain, ticked []string, watcher steps.Watcher) error
	whatDeletes   func(domain string) string
	noticeDeleted string
}

func (page mailRowsPage[T]) createPath(domain string) string {
	return page.path(domain) + "/create"
}

func (page mailRowsPage[T]) itemPath(domain, name string) string {
	return page.path(domain) + "/" + name
}

func (page mailRowsPage[T]) deletePath(domain string) string {
	return page.path(domain) + "/delete"
}

// formBreadcrumb is the breadcrumb of the forms that create and change a row: under the list.
func (page mailRowsPage[T]) formBreadcrumb(domain string) []Link {
	return domainBreadcrumb(domain, page.link(domain))
}

// columnsFor are the list's columns for a domain, the last of which links each row to the form
// that changes it.
func (page mailRowsPage[T]) columnsFor(domain string) []listColumn[T] {
	change := listColumn[T]{Key: "change", Title: "Change", Cell: func(item T) Cell {
		return Cell{Text: "modify", Path: page.itemPath(domain, page.nameOf(item))}
	}}
	return append(slices.Clone(page.columns), change)
}

// addMailRowsRoutes registers the list and its delete; each page registers its forms.
func addMailRowsRoutes[T any](site *site, mux *http.ServeMux, page mailRowsPage[T]) {
	pages := domainPagesPath + page.segment
	mux.Handle("GET "+pages, site.atFinishedDomain(func(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
		page.show(site, w, r, actor, domain, http.StatusOK, nil, Alert{})
	}))
	mux.Handle("POST "+pages+"/delete", site.atFinishedDomain(func(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
		page.delete(site, w, r, actor, domain)
	}))
}

// show shows the list. After a delete that was refused or failed, ticked holds the rows that
// were ticked and message says what happened.
func (page mailRowsPage[T]) show(site *site, w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, status int, ticked []string, message Alert) {
	items, err := page.rows(r.Context(), site, domain)
	if err != nil {
		fail(w, err)
		return
	}
	notes, err := site.mailNotes(r.Context(), domain, false)
	if err != nil {
		fail(w, err)
		return
	}
	list := list[T]{Path: page.path(domain.Name), SearchIn: page.addressOf, Columns: page.columnsFor(domain.Name)}
	shown := list.show(list.query(r), items)
	table := Table{Label: page.name, Form: tickedRowsForm, Columns: shown.Columns}
	for _, item := range shown.Items {
		name := page.nameOf(item)
		table.Rows = append(table.Rows, Row{Key: name, Label: page.addressOf(item), Ticked: slices.Contains(ticked, name), Cells: list.cells(item)})
	}
	question := page.question
	question.ID, question.Form, question.PostsTo, question.Confirm = confirmDelete, tickedRowsForm, page.deletePath(domain.Name), "Delete"
	showInFrame(w, r, status, actor, accounts.LevelUser, "ticked-list", Page{
		Title:      page.name,
		Breadcrumb: domainBreadcrumb(domain.Name),
		Notes:      notes,
		Message:    message,
		Content: TickedList{
			Toolbar: Toolbar{
				Form: tickedRowsForm,
				Buttons: []ToolbarButton{
					{Label: page.createTitle, Path: page.createPath(domain.Name)},
					{Label: "Delete selected", Opens: confirmDelete},
				},
				Paging: shown.Paging,
			},
			Table:   table,
			Confirm: question,
			Below:   page.below,
		},
	})
}

// delete deletes the ticked rows. A refusal or a failure shows the list again with the rows
// ticked and the reason.
func (page mailRowsPage[T]) delete(site *site, w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, page.path(domain.Name), http.StatusSeeOther)
		return
	}
	err := page.remove(r.Context(), site, domain, ticked, site.watchJobs(r, actor.Username, page.whatDeletes))
	if err == nil {
		sendOnWithNotice(w, r, page.path(domain.Name), page.noticeDeleted)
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
	page.show(site, w, r, actor, domain, why.status, ticked, message)
}
