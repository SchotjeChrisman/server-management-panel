package web

import (
	"net/http"
	"strconv"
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
	domains, err := pages.site.sites.Of(r.Context(), account.Username)
	if err != nil {
		fail(w, err)
		return
	}
	address, hasAddress, err := pages.site.ips.AddressOf(r.Context(), account)
	if err != nil {
		fail(w, err)
		return
	}
	if !hasAddress {
		address = "None"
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
	limits, used := account.Limits, figures.Of(account.Username)
	details := []Detail{
		figure("Package", packageText(account)),
		figure("Domain", firstDomainText(domains)),
		figure("IP", address),
		figure("E-mail", account.Email),
		figure("Bandwidth", used.Bandwidth.OfLimitText(limits.BandwidthMB)),
		figure("Disk usage", used.Disk.OfLimitText(limits.DiskSpaceMB)),
	}
	if userCounts != nil {
		details = append(details,
			figure("Users", strconv.Itoa(userCounts[account.Username])),
			figure("Domains", strconv.Itoa(domainCounts[account.Username])))
	}
	showInFrame(w, r, status, actor, pages.level, "account", Page{
		Title:      account.Username,
		Breadcrumb: []Link{pages.home(), pages.list},
		Actions:    []Link{{Name: pages.modifyTitle(account), Path: pages.modifyPath(account.Username)}},
		Posts:      pages.signInAsButtons(r, actor, account),
		Content: AccountPage{
			Details:  append(details, Detail{Term: columnStatus, Value: Cell{Status: statusOf(account, figures)}}),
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
