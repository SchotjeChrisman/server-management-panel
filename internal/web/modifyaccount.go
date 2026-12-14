package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// Modify is the data of the page "account-modify": the two forms of a Modify page. Both are
// posted to the same address; the one that carries the field accounts.FieldPackage is Change
// package.
type Modify struct {
	Package Form // Change package
	Limits  Form // Manually change settings
}

func (pages accountPages) modifyForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	account, found := pages.accountInPath(w, r)
	if !found {
		return
	}
	pages.showModify(w, r, actor, http.StatusOK, account, limitsAsTyped(account.Limits.AccountLimits()), nil)
}

// showModify shows the Modify page of an account. typed is what the limit fields hold. After a
// refused request, fieldError says what was wrong.
func (pages accountPages) showModify(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, account api.ManagedAccount, typed accounts.LimitsForm, fieldError *accounts.FieldError) {
	kind := accounts.PackageKindFor(pages.role)
	packages, err := pages.packagesToGive(r)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	path := pages.modifyPath(account.Username)
	modify := Modify{
		Package: Form{
			Action: path,
			Submit: "Save",
			Fields: []Field{packageField("Set package to", account.Package, packages)},
		},
		Limits: Form{Action: path, Columns: 3, Submit: "Save", Fields: limitFields(typed, kind)},
	}
	if fieldError != nil {
		modify = modify.withError(fieldError)
	}
	showInFrame(w, r, status, actor, pages.level, "account-modify", Page{
		Title:       pages.modifyTitle(account.Username),
		Description: limitsDescription,
		Breadcrumb:  []Link{pages.home(), pages.list, {Name: account.Username, Path: pages.accountPath(account.Username)}},
		Content:     modify,
	})
}

// packagesToGive returns the actor's own packages that accounts of these pages can be given.
func (pages accountPages) packagesToGive(r *http.Request) ([]api.Package, error) {
	var list api.PackageList
	err := pages.site.callAPI(r, http.MethodGet, api.PackagesPath(accounts.PackageKindFor(pages.role)), nil, &list)
	return list.Packages, err
}

// withError returns the page with the error in the form it belongs to.
func (modify Modify) withError(fieldError *accounts.FieldError) Modify {
	if fieldError.Field == accounts.FieldPackage {
		modify.Package = modify.Package.withError(fieldError)
		return modify
	}
	modify.Limits = modify.Limits.withError(fieldError)
	return modify
}

func (pages accountPages) modify(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	username := r.PathValue("username")
	_, givesPackage := r.PostForm[accounts.FieldPackage]
	err := pages.sendModify(r, username, givesPackage)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showRefusedModify(w, r, actor, givesPackage, fieldError)
		}
		return
	}
	// The API found the account, so the name in the path is a username as stored.
	sendOnWithNotice(w, r, pages.accountPath(username), noticeAccountModified)
}

// sendModify sends the API the form of the Modify page that was posted: the package to give, or
// the limits typed by hand. Typed limits are read by the rule the API reads them by, so a field
// that is no number is refused with the API's sentence before anything is sent.
func (pages accountPages) sendModify(r *http.Request, username string, givesPackage bool) error {
	if givesPackage {
		change := api.AccountChange{Package: new(r.PostFormValue(accounts.FieldPackage))}
		return pages.site.callAPI(r, http.MethodPatch, pages.apiPath(username), change, nil)
	}
	limits, err := accounts.ParseLimits(readLimits(r), accounts.PackageKindFor(pages.role))
	if err != nil {
		return err
	}
	return pages.site.callAPI(r, http.MethodPut, pages.apiPath(username, "limits"), api.LimitsOf(limits), nil)
}

// showRefusedModify shows the Modify page again after a refused form. The limit fields keep
// what was typed when it was their form that was sent.
func (pages accountPages) showRefusedModify(w http.ResponseWriter, r *http.Request, actor accounts.Account, gavePackage bool, fieldError *accounts.FieldError) {
	account, found := pages.accountInPath(w, r)
	if !found {
		return
	}
	typed := readLimits(r)
	if gavePackage {
		typed = limitsAsTyped(account.Limits.AccountLimits())
	}
	pages.showModify(w, r, actor, statusRefusedForm, account, typed, fieldError)
}
