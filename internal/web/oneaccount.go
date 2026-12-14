package web

import (
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
)

// AccountPage is the data of the page "account": what the account is and has, and the comment
// kept on it.
type AccountPage struct {
	Details  []Detail
	Comments Form
}

func (pages accountPages) showAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	account, found := pages.accountInPath(w, r, actor)
	if !found {
		return
	}
	comment, err := pages.site.accounts.Comment(r.Context(), actor, pages.level, account.Username)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	pages.showAccountWith(w, r, actor, http.StatusOK, account, pages.commentsForm(account.Username, comment))
}

// showAccountWith shows the page of an account with this Comments form: the stored comment,
// or after a refused request what was typed and what was wrong with it.
func (pages accountPages) showAccountWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, account accounts.Account, comments Form) {
	limits := account.Limits
	showInFrame(w, r, status, actor, pages.level, "account", Page{
		Title:      account.Username,
		Breadcrumb: []Link{pages.home(), pages.list},
		Actions:    []Link{{Name: pages.modifyTitle(account), Path: pages.modifyPath(account.Username)}},
		Posts:      pages.signInAsButtons(r, actor, account),
		Content: AccountPage{
			// Usage does not exist yet, so the limits stand alone where the drawing has "38 GB of 100 GB".
			Details: []Detail{
				figure("Package", packageText(account)),
				figure("E-mail", account.Email),
				figure("Bandwidth", megabytesText(limits.BandwidthMB)),
				figure("Disk space", megabytesText(limits.DiskSpaceMB)),
				{Term: columnStatus, Value: Cell{Status: statusOf(account)}},
			},
			Comments: comments,
		},
	})
}

func (pages accountPages) modifyTitle(account accounts.Account) string {
	return "Modify " + strings.ToLower(pages.noun) + " " + account.Username
}

// accountInPath returns the account whose username is in the path of the request. When the
// actor may not see that account on these pages it answers the request itself and returns false.
func (pages accountPages) accountInPath(w http.ResponseWriter, r *http.Request, actor accounts.Account) (account accounts.Account, found bool) {
	account, err := pages.site.accounts.Account(r.Context(), actor, pages.level, r.PathValue("username"))
	if err != nil {
		answerServiceError(w, err)
		return accounts.Account{}, false
	}
	// An admin sees every account, but these pages are about one role: under /admin/resellers
	// there is no page for an admin or a user.
	if account.Role != pages.role {
		refuse(w)
		return accounts.Account{}, false
	}
	return account, true
}
