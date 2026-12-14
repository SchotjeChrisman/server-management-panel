package web

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// The columns a list of accounts can have between the name and the status.
var (
	emailColumn = listColumn[api.ManagedAccount]{
		Key: "email", Title: "E-mail",
		Cell: func(account api.ManagedAccount) Cell { return Cell{Text: account.Email} },
	}
	packageColumn = listColumn[api.ManagedAccount]{
		Key: "package", Title: "Package",
		Cell: func(account api.ManagedAccount) Cell { return Cell{Text: packageText(account.Package)} },
	}
	// creatorColumn names the account that created a user. That is a reseller, or an admin
	// working at Reseller level.
	creatorColumn = listColumn[api.ManagedAccount]{
		Key: "creator", Title: "Reseller",
		Cell: func(account api.ManagedAccount) Cell { return Cell{Text: account.Creator} },
	}
)

const columnStatus = "Status"

func (pages accountPages) showList(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showListWith(w, r, actor, http.StatusOK, nil, Alert{}, TypedConfirm{})
}

// listed returns the accounts of these pages as the API lists them.
func (pages accountPages) listed(r *http.Request) ([]api.ManagedAccount, error) {
	var list api.ManagedAccountList
	err := pages.site.callAPI(r, http.MethodGet, pages.apiPath(), nil, &list)
	return list.Accounts, err
}

// showListWith shows the list. After a refused request, ticked holds the rows that were ticked
// and message says why nothing more happened to them. In answer to Delete, ticked holds the rows
// to delete and asking is the question about them.
func (pages accountPages) showListWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert, asking TypedConfirm) {
	listed, err := pages.listed(r)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := pages.listView()
	shown := list.show(list.query(r), listed)
	var rows []Row
	for _, account := range shown.Items {
		rows = append(rows, Row{
			Key:    account.Username,
			Ticked: slices.Contains(ticked, account.Username),
			Cells:  list.cells(account),
			Menu:   pages.rowMenu(r, actor, account),
		})
	}
	table := Table{Label: pages.list.Name, Columns: shown.Columns, Rows: rows}
	toolbar := Toolbar{Search: shown.Search, Buttons: pages.listButtons(), Links: pages.listLinks, Paging: shown.Paging}
	showInFrame(w, r, status, actor, pages.level, "ticked-list", Page{
		Title:       pages.list.Name,
		Description: pages.listDescription,
		Breadcrumb:  []Link{pages.home()},
		Message:     message,
		Content:     newAskingList(table, toolbar, pages.deletePath(), asking),
	})
}

// listView describes the list to the list view: the name, the columns of these pages, the
// number of users where accounts have users, the number of domains where accounts have domains
// by a create form, the bandwidth and disk space, and the status. The search looks at the name.
func (pages accountPages) listView() list[api.ManagedAccount] {
	columns := []listColumn[api.ManagedAccount]{{Key: "username", Title: pages.noun, Cell: pages.nameCell}}
	columns = append(columns, pages.columns...)
	if pages.role == accounts.RoleReseller {
		columns = append(columns, countColumn("users", "Users", func(account api.ManagedAccount) int { return account.Users }))
	}
	if pages.hasFirstDomain() {
		columns = append(columns, countColumn("domains", "Domains", func(account api.ManagedAccount) int { return account.Domains }))
	}
	columns = append(columns, usageColumns()...)
	columns = append(columns, listColumn[api.ManagedAccount]{
		Key: "status", Title: columnStatus,
		Cell: func(account api.ManagedAccount) Cell { return Cell{Status: statusOf(account)} },
	})
	return list[api.ManagedAccount]{
		Path:        pages.list.Path,
		SearchLabel: pages.searchLabel,
		SearchIn:    func(account api.ManagedAccount) string { return account.Username },
		Columns:     columns,
	}
}

// countColumn shows a number each account has.
func countColumn(key, title string, count func(api.ManagedAccount) int) listColumn[api.ManagedAccount] {
	return listColumn[api.ManagedAccount]{
		Key: key, Title: title,
		Cell:    func(account api.ManagedAccount) Cell { return Cell{Text: strconv.Itoa(count(account))} },
		Compare: func(a, b api.ManagedAccount) int { return cmp.Compare(count(a), count(b)) },
	}
}

// nameCell is the first cell of a row: the username, as a link where accounts have a page.
func (pages accountPages) nameCell(account api.ManagedAccount) Cell {
	if !pages.hasAccountPages {
		return Cell{Text: account.Username}
	}
	return Cell{Text: account.Username, Path: pages.accountPath(account.Username)}
}

// listButtons are the buttons above the list, before the Delete button.
func (pages accountPages) listButtons() []ToolbarButton {
	var buttons []ToolbarButton
	if pages.createIsUnderList {
		buttons = append(buttons, ToolbarButton{Label: pages.create.Name, Path: pages.create.Path})
	}
	return append(buttons,
		ToolbarButton{Label: sendMessageTitle, PostsTo: pages.messagePath()},
		ToolbarButton{Label: "Suspend / unsuspend", PostsTo: pages.suspendPath()},
	)
}

// rowMenu is what the three dots of a row open: what the list's buttons and the account's page
// do, for that one account. An entry is there only when these pages have it and the actor may
// use it on this account.
func (pages accountPages) rowMenu(r *http.Request, actor accounts.Account, account api.ManagedAccount) RowMenu {
	may := func(action accounts.Action) bool {
		return accounts.May(actor, pages.level, action, asTarget(account))
	}
	var items []MenuItem
	if pages.hasAccountPages && may(accounts.ActionModify) {
		items = append(items, MenuItem{Label: "Modify", Path: pages.modifyPath(account.Username)})
	}
	if pages.maySignInAs(r, actor, asTarget(account)) {
		items = append(items, MenuItem{Label: "Sign in as this " + strings.ToLower(pages.noun), PostsTo: pages.signInAsPath(account.Username)})
	}
	if may(accounts.ActionSuspend) {
		items = append(items, MenuItem{Label: suspendLabel(account.Suspended), PostsTo: pages.suspendPath(), Field: TickedField, Value: account.Username})
	}
	if may(accounts.ActionSendMessage) && !account.NotFinished {
		items = append(items, MenuItem{Label: sendMessageTitle, PostsTo: pages.messagePath(), Field: TickedField, Value: account.Username})
	}
	if may(accounts.ActionDelete) {
		items = append(items, MenuItem{Label: "Delete", PostsTo: pages.deletePath(), Field: TickedField, Value: account.Username, IsDanger: true})
	}
	return RowMenu{ID: "row-menu-" + account.Username, Label: "Actions for " + account.Username, Items: items}
}

// suspendLabel names what the list's suspend route does to an account: it turns the mark around.
func suspendLabel(isSuspended bool) string {
	if isSuspended {
		return "Unsuspend"
	}
	return "Suspend"
}

// tickedRows returns the listed accounts of the ticked rows, each once and by name, or refuses the
// whole request before anything is sent when one of them is not on the list or the actor may not
// do this to it. Past that the API decides each row on its own: a row it refuses stops the rest.
func (pages accountPages) tickedRows(w http.ResponseWriter, r *http.Request, actor accounts.Account, action accounts.Action) ([]api.ManagedAccount, bool) {
	listed, err := pages.listed(r)
	if err != nil {
		answerServiceError(w, err)
		return nil, false
	}
	var rows []api.ManagedAccount
	for _, username := range slices.Compact(slices.Sorted(slices.Values(r.PostForm[TickedField]))) {
		at := slices.IndexFunc(listed, func(account api.ManagedAccount) bool { return account.Username == username })
		if at < 0 || !accounts.May(actor, pages.level, action, asTarget(listed[at])) {
			refuse(w)
			return nil, false
		}
		rows = append(rows, listed[at])
	}
	return rows, true
}

func (pages accountPages) suspend(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	rows, isAllowed := pages.tickedRows(w, r, actor, accounts.ActionSuspend)
	if !isAllowed {
		return
	}
	for _, account := range rows {
		change := api.AccountChange{Suspended: new(!account.Suspended)}
		if err := pages.site.callAPI(r, http.MethodPatch, pages.apiPath(account.Username), change, nil); err != nil {
			pages.showRefusedList(w, r, actor, err)
			return
		}
	}
	pages.sendOnAfterTicked(w, r, rows, noticeAccountsSuspended)
}

// delete answers the Delete button with the question about the ticked rows, and deletes them
// when the request carries the word the question asks for.
func (pages accountPages) delete(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	rows, isAllowed := pages.tickedRows(w, r, actor, accounts.ActionDelete)
	if !isAllowed {
		return
	}
	var names, goes []string
	for _, account := range rows {
		var deletion api.Deletion
		if err := pages.site.callAPI(r, http.MethodGet, pages.apiPath(account.Username, "deletion"), nil, &deletion); err != nil {
			pages.showRefusedList(w, r, actor, err)
			return
		}
		names = append(names, account.Username)
		goes = append(goes, deletion.Accounts...)
	}
	if len(rows) == 0 {
		http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
		return
	}
	isConfirmed, question, status := pages.deleteQuestion(names, slices.Compact(slices.Sorted(slices.Values(goes)))).answeredBy(r)
	if !isConfirmed {
		pages.showListWith(w, r, actor, status, names, Alert{}, question)
		return
	}
	for _, username := range names {
		if err := pages.site.callAPI(r, http.MethodDelete, pages.apiPath(username), nil, nil); err != nil {
			pages.showRefusedList(w, r, actor, err)
			return
		}
	}
	pages.sendOnAfterTicked(w, r, rows, noticeAccountsDeleted)
}

// showRefusedList shows the list again with the ticked rows still ticked and why the API refused
// one of them, or answers an error it cannot show there.
func (pages accountPages) showRefusedList(w http.ResponseWriter, r *http.Request, actor accounts.Account, err error) {
	if fieldError := errorForForm(w, err); fieldError != nil {
		pages.showListWith(w, r, actor, statusRefusedForm, r.PostForm[TickedField], refusalMessage(fieldError), TypedConfirm{})
	}
}

// sendOnAfterTicked sends the browser back to the list with the notice of what was done, or
// without one when no row was ticked and nothing happened.
func (pages accountPages) sendOnAfterTicked(w http.ResponseWriter, r *http.Request, rows []api.ManagedAccount, notice string) {
	if len(rows) == 0 {
		http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
		return
	}
	sendOnWithNotice(w, r, pages.list.Path, notice)
}

// deleteQuestion is the question asked before the ticked accounts are deleted. goes holds
// every account the delete removes: the ticked ones and the users of a ticked reseller.
func (pages accountPages) deleteQuestion(names, goes []string) TypedConfirm {
	noun := strings.ToLower(pages.noun)
	question := TypedConfirm{
		Title:    "Delete " + noun + " " + names[0] + "?",
		Word:     accounts.ConfirmationWord(names),
		Confirm:  "Delete " + noun,
		PostsTo:  pages.deletePath(),
		Ticked:   names,
		ListPath: pages.list.Path,
	}
	what, whose := "the "+noun, "its"
	if len(names) > 1 {
		question.Title = "Delete " + counted(len(names), noun) + "?"
		question.Confirm += "s"
		what, whose = "the "+counted(len(names), noun), "their"
	}
	if usersBelow := len(goes) - len(names); usersBelow > 0 {
		what += ", " + whose + " " + counted(usersBelow, "user")
		whose = "their"
	}
	question.Text = "Deletes " + what + " and all " + whose + " sites, mail and databases. This cannot be undone."
	return question
}
