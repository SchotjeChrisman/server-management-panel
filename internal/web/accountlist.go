package web

import (
	"context"
	"net/http"
	"slices"

	"serverpanel/internal/accounts"
)

// The columns a list of accounts can have between the name and the status.
const (
	columnEmail   = "E-mail"
	columnPackage = "Package"
	// columnCreator names the account that created a user. That is a reseller, or an admin
	// working at Reseller level.
	columnCreator = "Reseller"
)

const columnStatus = "Status"

func (pages accountPages) showList(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showListWith(w, r, actor, http.StatusOK, nil, Alert{})
}

// showListWith shows the list. After a refused request, ticked holds the rows that were ticked
// and message says why nothing happened to them.
func (pages accountPages) showListWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert) {
	listed, err := pages.site.accounts.Accounts(r.Context(), actor, pages.level, pages.role)
	if err != nil {
		fail(w, err)
		return
	}
	table := Table{
		Label:   pages.list.Name,
		Columns: pages.columnTitles(),
		Rows:    pages.rows(listed, ticked),
	}
	question := ConfirmDialog{
		Title:   "Delete the ticked accounts?",
		Text:    "Deletes each ticked account with its system user and home folder. Deleting a reseller deletes its users too. This cannot be undone.",
		Confirm: "Delete",
		PostsTo: pages.deletePath(),
	}
	list := newTickedList(table, pages.listButtons(), question)
	list.Toolbar.Links = pages.listLinks
	showInFrame(w, status, actor, pages.level, "ticked-list", Page{
		Title:       pages.list.Name,
		Description: pages.listDescription,
		Breadcrumb:  []Link{pages.home()},
		Message:     message,
		Content:     list,
	})
}

func (pages accountPages) columnTitles() []string {
	titles := []string{pages.noun}
	titles = append(titles, pages.columns...)
	return append(titles, columnStatus)
}

func (pages accountPages) rows(listed []accounts.Account, ticked []string) []Row {
	var rows []Row
	for _, account := range listed {
		cells := []Cell{pages.nameCell(account)}
		for _, column := range pages.columns {
			cells = append(cells, Cell{Text: columnText(column, account)})
		}
		cells = append(cells, Cell{Status: statusOf(account)})
		rows = append(rows, Row{
			Key:    account.Username,
			Ticked: slices.Contains(ticked, account.Username),
			Cells:  cells,
		})
	}
	return rows
}

// nameCell is the first cell of a row: the username, as a link where accounts have a page.
func (pages accountPages) nameCell(account accounts.Account) Cell {
	if !pages.hasAccountPages {
		return Cell{Text: account.Username}
	}
	return Cell{Text: account.Username, Path: pages.accountPath(account.Username)}
}

func columnText(column string, account accounts.Account) string {
	switch column {
	case columnEmail:
		return account.Email
	case columnPackage:
		return packageText(account)
	}
	return account.Creator
}

// listButtons are the buttons above the list, before the Delete button.
func (pages accountPages) listButtons() []ToolbarButton {
	var buttons []ToolbarButton
	if pages.createIsUnderList {
		buttons = append(buttons, ToolbarButton{Label: pages.create.Name, Path: pages.create.Path})
	}
	return append(buttons, ToolbarButton{Label: "Suspend / unsuspend", PostsTo: pages.suspendPath()})
}

func (pages accountPages) suspend(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.changeTicked(w, r, actor, pages.site.accounts.Suspend)
}

func (pages accountPages) delete(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.changeTicked(w, r, actor, pages.site.accounts.Delete)
}

// tickedChange is Suspend or Delete of the account service.
type tickedChange func(ctx context.Context, actor accounts.Account, level accounts.Level, usernames []string) error

// changeTicked hands the ticked rows to the account service, which decides whether the actor
// may do this to every one of them, and then shows the list again.
func (pages accountPages) changeTicked(w http.ResponseWriter, r *http.Request, actor accounts.Account, change tickedChange) {
	ticked := r.PostForm[TickedField]
	err := change(r.Context(), actor, pages.level, ticked)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showListWith(w, r, actor, statusRefusedForm, ticked, refusalMessage(fieldError))
		}
		return
	}
	http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
}
