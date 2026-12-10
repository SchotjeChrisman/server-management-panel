package web

import (
	"errors"
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
)

func (pages accountPages) showAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	account, found := pages.accountInPath(w, r, actor)
	if !found {
		return
	}
	limits := account.Limits
	showInFrame(w, http.StatusOK, actor, pages.level, "account", Page{
		Title:      account.Username,
		Breadcrumb: []Link{pages.home(), pages.list},
		Actions:    []Link{{Name: pages.modifyTitle(account), Path: pages.modifyPath(account.Username)}},
		// Usage does not exist yet, so the limits stand alone where the drawing has "38 GB of 100 GB".
		Content: []Detail{
			figure("Package", packageText(account)),
			figure("E-mail", account.Email),
			figure("Bandwidth", megabytesText(limits.BandwidthMB)),
			figure("Disk space", megabytesText(limits.DiskSpaceMB)),
			{Term: columnStatus, Value: Cell{Status: statusOf(account)}},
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
	if errors.Is(err, accounts.ErrNotAllowed) {
		refuse(w)
		return accounts.Account{}, false
	}
	if err != nil {
		fail(w, err)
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
