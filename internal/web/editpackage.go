package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// This file holds the form that edits one of the signed-in account's own packages. It is the
// Add package form with the name fixed: accounts name their package by it. Saving gives the
// new limits to every account on the package.

func (pages packagePages) editPath(name string) string {
	return pages.list.Path + "/edit/" + name
}

func (pages packagePages) editForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pkg, found := pages.packageInPath(w, r, actor)
	if !found {
		return
	}
	pages.showEditForm(w, r, actor, http.StatusOK, pkg, limitsAsTyped(pkg.Limits.AccountLimits()), nil)
}

// showEditForm shows the form that edits a package. typed is what the limit fields hold. After
// a refused request, fieldError says what was wrong.
func (pages packagePages) showEditForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, pkg api.Package, typed accounts.LimitsForm, fieldError *accounts.FieldError) {
	name := Field{
		Kind: Text, Name: accounts.FieldPackageName, Label: "Package name", Value: pkg.Name, Disabled: true, Wide: true,
		Help: "The name cannot be changed: accounts name their package by it.",
	}
	form := pages.packageForm(pages.editPath(pkg.Name), name, typed)
	pages.showPackageForm(w, r, actor, status, "Edit package "+pkg.Name, form, fieldError)
}

func (pages packagePages) editPackage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	// The package is the one the path names; a name in the form is not read.
	typed := readLimits(r)
	err := pages.sendLimits(r, r.PathValue("name"), typed)
	if err != nil {
		fieldError := errorForForm(w, err)
		if fieldError == nil {
			return
		}
		if pkg, found := pages.packageInPath(w, r, actor); found {
			pages.showEditForm(w, r, actor, statusRefusedForm, pkg, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.list.Path, noticePackageSaved)
}

// sendLimits sends the API the limits typed for a package, read by the rule the API reads them by.
func (pages packagePages) sendLimits(r *http.Request, name string, typed accounts.LimitsForm) error {
	limits, err := accounts.ParseLimits(typed, pages.kind)
	if err != nil {
		return err
	}
	return pages.site.callAPI(r, http.MethodPut, pages.apiPath(name, "limits"), api.LimitsOf(limits), nil)
}

// packageInPath returns the actor's own package of these pages' kind whose name is in the path
// of the request. When the actor has none of that name it answers the request itself, as for a
// package it may not touch, and returns false.
func (pages packagePages) packageInPath(w http.ResponseWriter, r *http.Request, actor accounts.Account) (api.Package, bool) {
	var pkg api.Package
	if err := pages.site.callAPI(r, http.MethodGet, pages.apiPath(r.PathValue("name")), nil, &pkg); err != nil {
		answerServiceError(w, err)
		return api.Package{}, false
	}
	return pkg, true
}
