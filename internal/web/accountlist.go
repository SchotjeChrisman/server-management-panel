package web

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/usage"
)

// The columns a list of accounts can have between the name and the status.
var (
	emailColumn = listColumn[accounts.Account]{
		Key: "email", Title: "E-mail",
		Cell: func(account accounts.Account) Cell { return Cell{Text: account.Email} },
	}
	packageColumn = listColumn[accounts.Account]{
		Key: "package", Title: "Package",
		Cell: func(account accounts.Account) Cell { return Cell{Text: packageText(account)} },
	}
	// creatorColumn names the account that created a user. That is a reseller, or an admin
	// working at Reseller level.
	creatorColumn = listColumn[accounts.Account]{
		Key: "creator", Title: "Reseller",
		Cell: func(account accounts.Account) Cell { return Cell{Text: account.Creator} },
	}
)

const columnStatus = "Status"

func (pages accountPages) showList(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showListWith(w, r, actor, http.StatusOK, nil, Alert{}, TypedConfirm{})
}

// showListWith shows the list. After a refused request, ticked holds the rows that were ticked
// and message says why nothing happened to them. In answer to Delete, ticked holds the rows to
// delete and asking is the question about them.
func (pages accountPages) showListWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert, asking TypedConfirm) {
	listed, err := pages.site.accounts.Accounts(r.Context(), actor, pages.level, pages.role)
	if err != nil {
		fail(w, err)
		return
	}
	userCounts, domainCounts, err := pages.accountCounts(r, actor)
	if err != nil {
		fail(w, err)
		return
	}
	figures, err := pages.site.usage.Figures(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	list := pages.listView(userCounts, domainCounts, figures)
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
func (pages accountPages) listView(userCounts, domainCounts map[string]int, figures usage.Figures) list[accounts.Account] {
	columns := []listColumn[accounts.Account]{{Key: "username", Title: pages.noun, Cell: pages.nameCell}}
	columns = append(columns, pages.columns...)
	if userCounts != nil {
		columns = append(columns, countColumn("users", "Users", userCounts))
	}
	if pages.hasFirstDomain() {
		columns = append(columns, countColumn("domains", "Domains", domainCounts))
	}
	columns = append(columns, usageColumns(figures)...)
	columns = append(columns, listColumn[accounts.Account]{
		Key: "status", Title: columnStatus,
		Cell: func(account accounts.Account) Cell { return Cell{Status: statusOf(account, figures)} },
	})
	return list[accounts.Account]{
		Path:        pages.list.Path,
		SearchLabel: pages.searchLabel,
		SearchIn:    func(account accounts.Account) string { return account.Username },
		Columns:     columns,
	}
}

// countColumn shows a number each account has.
func countColumn(key, title string, counts map[string]int) listColumn[accounts.Account] {
	return listColumn[accounts.Account]{
		Key: key, Title: title,
		Cell:    func(account accounts.Account) Cell { return Cell{Text: strconv.Itoa(counts[account.Username])} },
		Compare: func(a, b accounts.Account) int { return cmp.Compare(counts[a.Username], counts[b.Username]) },
	}
}

// accountCounts returns, for each account, how many users it created and how many domains it
// has: its own, and for a reseller those of its users with them, as they count against its
// limit. userCounts is nil on pages whose accounts create no users.
func (pages accountPages) accountCounts(r *http.Request, actor accounts.Account) (userCounts, domainCounts map[string]int, err error) {
	own, err := pages.site.sites.Counts(r.Context())
	if err != nil || pages.role != accounts.RoleReseller {
		return nil, own, err
	}
	users, err := pages.site.accounts.Accounts(r.Context(), actor, pages.level, accounts.RoleUser)
	if err != nil {
		return nil, nil, err
	}
	userCounts = map[string]int{}
	domainCounts = maps.Clone(own)
	for _, user := range users {
		userCounts[user.Creator]++
		domainCounts[user.Creator] += own[user.Username]
	}
	return userCounts, domainCounts, nil
}

// nameCell is the first cell of a row: the username, as a link where accounts have a page.
func (pages accountPages) nameCell(account accounts.Account) Cell {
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
func (pages accountPages) rowMenu(r *http.Request, actor, account accounts.Account) RowMenu {
	may := func(action accounts.Action) bool {
		return accounts.May(actor, pages.level, action, account)
	}
	var items []MenuItem
	if pages.hasAccountPages && may(accounts.ActionModify) {
		items = append(items, MenuItem{Label: "Modify", Path: pages.modifyPath(account.Username)})
	}
	if pages.maySignInAs(r, actor, account) {
		items = append(items, MenuItem{Label: "Sign in as this " + strings.ToLower(pages.noun), PostsTo: pages.signInAsPath(account.Username)})
	}
	if may(accounts.ActionSuspend) {
		items = append(items, MenuItem{Label: suspendLabel(account), PostsTo: pages.suspendPath(), Field: TickedField, Value: account.Username})
	}
	if may(accounts.ActionSendMessage) && !account.NotFinished {
		items = append(items, MenuItem{Label: sendMessageTitle, PostsTo: pages.messagePath(), Field: TickedField, Value: account.Username})
	}
	if may(accounts.ActionDelete) {
		items = append(items, MenuItem{Label: "Delete", PostsTo: pages.deletePath(), Field: TickedField, Value: account.Username, IsDanger: true})
	}
	return RowMenu{ID: "row-menu-" + account.Username, Label: "Actions for " + account.Username, Items: items}
}

// suspendLabel names what the list's suspend route does to this account: it turns the mark around.
func suspendLabel(account accounts.Account) string {
	if account.Suspended {
		return "Unsuspend"
	}
	return "Suspend"
}

func (pages accountPages) suspend(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.changeTicked(w, r, actor, pages.site.accounts.Suspend, suspendLabel, noticeAccountsSuspended)
}

// delete answers the Delete button with the question about the ticked rows, and deletes them
// when the request carries the word the question asks for.
func (pages accountPages) delete(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
		return
	}
	goes, err := pages.site.accounts.ToDelete(r.Context(), actor, pages.level, ticked)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showListWith(w, r, actor, statusRefusedForm, ticked, refusalMessage(fieldError), TypedConfirm{})
		}
		return
	}
	isConfirmed, question, status := pages.deleteQuestion(ticked, goes).answeredBy(r)
	if !isConfirmed {
		pages.showListWith(w, r, actor, status, ticked, Alert{}, question)
		return
	}
	deleteLabel := func(accounts.Account) string { return "Delete" }
	pages.changeTicked(w, r, actor, pages.site.accounts.Delete, deleteLabel, noticeAccountsDeleted)
}

// deleteQuestion is the question asked before the ticked accounts are deleted. goes holds
// every account the delete removes: the ticked ones and the users of a ticked reseller.
func (pages accountPages) deleteQuestion(ticked []string, goes []accounts.Account) TypedConfirm {
	names := slices.Compact(slices.Sorted(slices.Values(ticked)))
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

// tickedChange is Suspend or Delete of the account service.
type tickedChange func(ctx context.Context, actor accounts.Account, level accounts.Level, usernames []string) error

// changeTicked hands the ticked rows to the account service, which decides whether the actor
// may do this to every one of them, and then shows the list again with the notice that says
// what was done. label names the change for one account as it was before, for the Activity
// log, which gets one entry for each account.
func (pages accountPages) changeTicked(w http.ResponseWriter, r *http.Request, actor accounts.Account, change tickedChange, label func(accounts.Account) string, notice string) {
	ticked := r.PostForm[TickedField]
	before, err := pages.tickedAccounts(r, actor, ticked)
	if err != nil {
		fail(w, err)
		return
	}
	err = change(r.Context(), actor, pages.level, ticked)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showListWith(w, r, actor, statusRefusedForm, ticked, refusalMessage(fieldError), TypedConfirm{})
		}
		return
	}
	if len(ticked) == 0 {
		// Nothing was ticked, so nothing happened that a notice could tell of.
		http.Redirect(w, r, pages.list.Path, http.StatusSeeOther)
		return
	}
	for _, account := range before {
		noteActivity(r, label(account)+" "+string(account.Role)+" "+account.Username, account.Username)
	}
	sendOnWithNotice(w, r, pages.list.Path, notice)
}

// tickedAccounts returns the ticked accounts as they stand before they are changed, each once.
// A name the actor does not see is left out: the account service refuses the whole request for it.
func (pages accountPages) tickedAccounts(r *http.Request, actor accounts.Account, ticked []string) ([]accounts.Account, error) {
	var found []accounts.Account
	for _, username := range slices.Compact(slices.Sorted(slices.Values(ticked))) {
		account, err := pages.site.accounts.Account(r.Context(), actor, pages.level, username)
		if errors.Is(err, accounts.ErrNotAllowed) {
			continue
		}
		if err != nil {
			return nil, err
		}
		found = append(found, account)
	}
	return found, nil
}
