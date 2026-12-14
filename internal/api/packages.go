package api

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
)

// This file holds the caller's own packages of one kind, as its packages pages list them. With a
// base of /api/v1/admin/reseller-packages the routes are:
//
//	GET    /api/v1/admin/reseller-packages                 the list
//	POST   /api/v1/admin/reseller-packages                 add a package
//	GET    /api/v1/admin/reseller-packages/{name}          one package
//	PUT    /api/v1/admin/reseller-packages/{name}/limits   new limits, for it and every account on it
//	DELETE /api/v1/admin/reseller-packages/{name}          delete it, when no account has it
//
// A name the caller has no package of answers 403, as one it may not touch.

// packageSet is the caller's packages of one kind at one level, and where their routes are.
type packageSet struct {
	level accounts.Level
	kind  accounts.PackageKind
	base  string
}

var packageSets = []packageSet{
	{level: accounts.LevelAdmin, kind: accounts.KindReseller, base: "/api/v1/admin/reseller-packages"},
	{level: accounts.LevelReseller, kind: accounts.KindUser, base: "/api/v1/reseller/user-packages"},
}

// PackagesPath is where the caller's own packages of this kind are.
func PackagesPath(kind accounts.PackageKind) string {
	for _, set := range packageSets {
		if set.kind == kind {
			return set.base
		}
	}
	panic("no packages of kind " + string(kind))
}

func (api *handler) addPackageRoutes() {
	for _, set := range packageSets {
		api.addPackageSetRoutes(set)
	}
}

func (api *handler) addPackageSetRoutes(set packageSet) {
	one := set.base + "/{name}"
	kind := string(set.kind)
	api.add(route{
		method: http.MethodGet, path: set.base, level: set.level,
		summary: "List the caller's own " + kind + " packages.",
		status:  http.StatusOK, answer: PackageList{}, serve: plain(set.handle(api.listPackages)),
	})
	api.add(route{
		method: http.MethodPost, path: set.base, level: set.level,
		activity: activityPhrase{what: "Add a " + kind + " package", when: asNoted},
		summary:  "Add a " + kind + " package: a name of 1 to 32 letters, digits, _ or -, and every limit. A null number is unlimited.",
		status:   http.StatusCreated, answer: Package{}, serve: takes(handlePackageBody(set, api.addPackage)),
	})
	api.add(route{
		method: http.MethodGet, path: one, level: set.level,
		summary: "Show one of the caller's own " + kind + " packages.",
		status:  http.StatusOK, answer: Package{}, serve: plain(set.handle(api.showPackage)),
	})
	api.add(route{
		method: http.MethodPut, path: one + "/limits", level: set.level,
		activity: activityPhrase{what: "Edit " + kind + " package", when: always},
		summary:  "Set every limit of a " + kind + " package; every account on it gets them too. A null number is unlimited; a limit left out is refused.",
		status:   http.StatusOK, answer: Package{}, serve: takes(handlePackageBody(set, api.setPackageLimits)),
	})
	api.add(route{
		method: http.MethodDelete, path: one, level: set.level,
		activity: activityPhrase{what: "Delete a " + kind + " package", when: asNoted},
		summary:  "Delete a " + kind + " package that no account has. Accounts keep the limits they have.",
		status:   http.StatusNoContent, serve: plain(set.handle(api.deletePackage)),
	})
}

// handle gives a handler of a set the set.
func (set packageSet) handle(handle func(w http.ResponseWriter, r *http.Request, from caller, set packageSet)) func(http.ResponseWriter, *http.Request, caller) {
	return func(w http.ResponseWriter, r *http.Request, from caller) { handle(w, r, from, set) }
}

// handlePackageBody gives a handler of a set that reads a body the set.
func handlePackageBody[T any](set packageSet, handle func(w http.ResponseWriter, r *http.Request, from caller, set packageSet, body T)) func(http.ResponseWriter, *http.Request, caller, T) {
	return func(w http.ResponseWriter, r *http.Request, from caller, body T) { handle(w, r, from, set, body) }
}

// Package is one of the caller's own packages.
type Package struct {
	Name   string `json:"name"`
	Limits Limits `json:"limits"`
}

// PackageList is the answer of a list.
type PackageList struct {
	Packages []Package `json:"packages"`
}

// NewPackage is the body that adds a package.
type NewPackage struct {
	Name   string `json:"name"`
	Limits Limits `json:"limits"`
}

// FieldPackageName is the field of a new package's name, and the field a refusal of it names.
const FieldPackageName = "name"

func packageOf(stored accounts.Package) Package {
	return Package{Name: stored.Name, Limits: LimitsOf(stored.Limits)}
}

func (api *handler) listPackages(w http.ResponseWriter, r *http.Request, from caller, set packageSet) {
	stored, err := api.accounts.Packages(r.Context(), from.account, set.kind)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := PackageList{Packages: []Package{}}
	for _, pkg := range stored {
		list.Packages = append(list.Packages, packageOf(pkg))
	}
	answer(w, http.StatusOK, list)
}

func (api *handler) addPackage(w http.ResponseWriter, r *http.Request, from caller, set packageSet, body NewPackage) {
	if body.Limits.leftOut != "" {
		answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: messageLimitLeftOut, Field: body.Limits.leftOut})
		return
	}
	form := accounts.PackageForm{Name: body.Name, Limits: body.Limits.form()}
	added, err := api.accounts.AddPackage(r.Context(), from.account, set.kind, form)
	if err != nil {
		answerServiceError(w, withPackageNameField(err))
		return
	}
	noteActivity(r, "Add "+string(set.kind)+" package "+added.Name, from.account.Username)
	answer(w, http.StatusCreated, packageOf(added))
}

// withPackageNameField names a refusal of the package name by the body's field.
func withPackageNameField(err error) error {
	var fieldError *accounts.FieldError
	if errors.As(err, &fieldError) && fieldError.Field == accounts.FieldPackageName {
		return &accounts.FieldError{Field: FieldPackageName, Message: fieldError.Message}
	}
	return err
}

func (api *handler) showPackage(w http.ResponseWriter, r *http.Request, from caller, set packageSet) {
	stored, err := api.accounts.Package(r.Context(), from.account, set.kind, r.PathValue("name"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, packageOf(stored))
}

func (api *handler) setPackageLimits(w http.ResponseWriter, r *http.Request, from caller, set packageSet, limits Limits) {
	if limits.leftOut != "" {
		answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: messageLimitLeftOut, Field: limits.leftOut})
		return
	}
	name := r.PathValue("name")
	if err := api.accounts.EditPackage(r.Context(), from.account, set.kind, name, limits.form()); err != nil {
		answerServiceError(w, err)
		return
	}
	api.showPackage(w, r, from, set)
}

func (api *handler) deletePackage(w http.ResponseWriter, r *http.Request, from caller, set packageSet) {
	name := r.PathValue("name")
	if err := api.accounts.DeletePackages(r.Context(), from.account, set.kind, []string{name}); err != nil {
		answerServiceError(w, err)
		return
	}
	// The account service found the package, so its name is one the caller stored.
	noteActivity(r, "Delete "+string(set.kind)+" package "+name, from.account.Username)
	answerNothing(w)
}
