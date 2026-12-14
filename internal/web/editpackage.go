package web

import (
	"net/http"

	"serverpanel/internal/accounts"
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
	pages.showEditForm(w, r, actor, http.StatusOK, pkg, limitsAsTyped(pkg.Limits), nil)
}

// showEditForm shows the form that edits a package. typed is what the limit fields hold. After
// a refused request, fieldError says what was wrong.
func (pages packagePages) showEditForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, pkg accounts.Package, typed accounts.LimitsForm, fieldError *accounts.FieldError) {
	name := Field{
		Kind: Text, Name: accounts.FieldPackageName, Label: "Package name", Value: pkg.Name, Disabled: true, Wide: true,
		Help: "The name cannot be changed: accounts name their package by it.",
	}
	form := pages.packageForm(pages.editPath(pkg.Name), name, typed)
	pages.showPackageForm(w, r, actor, status, "Edit package "+pkg.Name, form, fieldError)
}

func (pages packagePages) editPackage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	// The package is the one the path names; a name in the form is not read.
	pkg, found := pages.packageInPath(w, r, actor)
	if !found {
		return
	}
	typed := readLimits(r)
	err := pages.site.accounts.EditPackage(r.Context(), actor, pages.kind, pkg.Name, typed)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showEditForm(w, r, actor, statusRefusedForm, pkg, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.list.Path, noticePackageSaved)
}

// packageInPath returns the actor's own package of these pages' kind whose name is in the path
// of the request. When the actor has none of that name it answers the request itself, as for a
// package it may not touch, and returns false.
func (pages packagePages) packageInPath(w http.ResponseWriter, r *http.Request, actor accounts.Account) (pkg accounts.Package, found bool) {
	pkg, err := pages.site.accounts.Package(r.Context(), actor, pages.kind, r.PathValue("name"))
	if err != nil {
		answerServiceError(w, err)
		return accounts.Package{}, false
	}
	return pkg, true
}
