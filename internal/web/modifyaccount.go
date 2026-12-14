package web

import (
	"net/http"

	"serverpanel/internal/accounts"
)

// Modify is the data of the page "account-modify": the two forms of a Modify page. Both are
// posted to the same address; the one that carries the field accounts.FieldPackage is Change
// package.
type Modify struct {
	Package Form // Change package
	Limits  Form // Manually change settings
}

func (pages accountPages) modifyForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	account, found := pages.accountInPath(w, r, actor)
	if !found {
		return
	}
	pages.showModify(w, r, actor, http.StatusOK, account, limitsAsTyped(account.Limits), nil)
}

// showModify shows the Modify page of an account. typed is what the limit fields hold. After a
// refused request, fieldError says what was wrong.
func (pages accountPages) showModify(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, account accounts.Account, typed accounts.LimitsForm, fieldError *accounts.FieldError) {
	kind := accounts.PackageKindFor(account.Role)
	packages, err := pages.site.accounts.Packages(r.Context(), actor, kind)
	if err != nil {
		fail(w, err)
		return
	}
	path := pages.modifyPath(account.Username)
	modify := Modify{
		Package: Form{
			Action: path,
			Submit: "Save",
			Fields: []Field{packageField("Set package to", account.PackageName, packages)},
		},
		Limits: Form{Action: path, Columns: 3, Submit: "Save", Fields: limitFields(typed, kind)},
	}
	if fieldError != nil {
		modify = modify.withError(fieldError)
	}
	showInFrame(w, r, status, actor, pages.level, "account-modify", Page{
		Title:       pages.modifyTitle(account),
		Description: limitsDescription,
		Breadcrumb:  []Link{pages.home(), pages.list, {Name: account.Username, Path: pages.accountPath(account.Username)}},
		Content:     modify,
	})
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
	var err error
	if givesPackage {
		err = pages.site.accounts.GivePackage(r.Context(), actor, pages.level, username, r.PostFormValue(accounts.FieldPackage))
	} else {
		err = pages.site.accounts.SetLimits(r.Context(), actor, pages.level, username, readLimits(r))
	}
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showRefusedModify(w, r, actor, givesPackage, fieldError)
		}
		return
	}
	// The account service found the account, so the name in the path is a username as stored.
	sendOnWithNotice(w, r, pages.accountPath(username), noticeAccountModified)
}

// showRefusedModify shows the Modify page again after a refused form. The limit fields keep
// what was typed when it was their form that was sent.
func (pages accountPages) showRefusedModify(w http.ResponseWriter, r *http.Request, actor accounts.Account, gavePackage bool, fieldError *accounts.FieldError) {
	account, found := pages.accountInPath(w, r, actor)
	if !found {
		return
	}
	typed := readLimits(r)
	if gavePackage {
		typed = limitsAsTyped(account.Limits)
	}
	pages.showModify(w, r, actor, statusRefusedForm, account, typed, fieldError)
}
