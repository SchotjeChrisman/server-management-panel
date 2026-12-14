package web

import (
	"net/http"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// AccountPage is the data of the page "account": what the account is and has, and the comment
// kept on it.
type AccountPage struct {
	Details  []Detail
	Comments Form
}

func (pages accountPages) showAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	username := r.PathValue("username")
	var comment api.Comment
	if err := pages.site.callAPI(r, http.MethodGet, pages.apiPath(username, "comment"), nil, &comment); err != nil {
		answerServiceError(w, err)
		return
	}
	pages.showAccountWith(w, r, actor, http.StatusOK, pages.commentsForm(username, comment.Comment))
}

// showAccountWith shows the page of the account in the path with this Comments form: the stored
// comment, or after a refused request what was typed and what was wrong with it.
func (pages accountPages) showAccountWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, comments Form) {
	var shown api.AccountDetails
	if err := pages.site.callAPI(r, http.MethodGet, pages.apiPath(r.PathValue("username")), nil, &shown); err != nil {
		answerServiceError(w, err)
		return
	}
	account, limits := shown.Account, shown.Account.Limits.AccountLimits()
	address := shown.IP
	if address == "" {
		address = "None"
	}
	details := []Detail{
		figure("Package", packageText(account.Package)),
		figure("Domain", firstDomainText(shown.OwnDomains)),
		figure("IP", address),
		figure("E-mail", account.Email),
		figure("Bandwidth", account.Usage.Bandwidth.Counted().OfLimitText(limits.BandwidthMB)),
		figure("Disk usage", account.Usage.Disk.Counted().OfLimitText(limits.DiskSpaceMB)),
	}
	if pages.role == accounts.RoleReseller {
		details = append(details,
			figure("Users", strconv.Itoa(account.Users)),
			figure("Domains", strconv.Itoa(account.Domains)))
	}
	showInFrame(w, r, status, actor, pages.level, "account", Page{
		Title:      account.Username,
		Breadcrumb: []Link{pages.home(), pages.list},
		Actions:    []Link{{Name: pages.modifyTitle(account.Username), Path: pages.modifyPath(account.Username)}},
		Posts:      pages.signInAsButtons(r, actor, asTarget(account)),
		Content: AccountPage{
			Details:  append(details, Detail{Term: columnStatus, Value: Cell{Status: statusOf(account)}}),
			Comments: comments,
		},
	})
}

func (pages accountPages) modifyTitle(username string) string {
	return "Modify " + strings.ToLower(pages.noun) + " " + username
}

// accountInPath returns the account whose username is in the path of the request. When the
// actor may not see that account on these pages it answers the request itself and returns false.
func (pages accountPages) accountInPath(w http.ResponseWriter, r *http.Request) (account api.ManagedAccount, found bool) {
	var shown api.AccountDetails
	if err := pages.site.callAPI(r, http.MethodGet, pages.apiPath(r.PathValue("username")), nil, &shown); err != nil {
		answerServiceError(w, err)
		return api.ManagedAccount{}, false
	}
	return shown.Account, true
}
