package accounts

import (
	"context"
	"fmt"
)

// Packages lists the actor's own packages of one kind, for a packages page and for the package
// choice of a create or modify form.
func (service *Service) Packages(ctx context.Context, actor Account, kind PackageKind) ([]Package, error) {
	if !MayOwnPackages(actor.Role, kind) {
		return nil, ErrNotAllowed
	}
	return service.store.packagesOf(ctx, actor.Username, kind)
}

// AddPackage handles an Add package form. The kind comes from the page, the owner is the actor.
func (service *Service) AddPackage(ctx context.Context, actor Account, kind PackageKind, form PackageForm) (Package, error) {
	service.changes.Lock()
	defer service.changes.Unlock()

	if !MayOwnPackages(actor.Role, kind) {
		return Package{}, ErrNotAllowed
	}
	if err := CheckPackageName(form.Name); err != nil {
		return Package{}, &FieldError{Field: FieldPackageName, Message: err.Error()}
	}
	limits, err := ParseLimits(form.Limits, kind)
	if err != nil {
		return Package{}, err
	}
	_, taken, err := service.store.findPackage(ctx, actor.Username, kind, form.Name)
	if err != nil {
		return Package{}, err
	}
	if taken {
		return Package{}, &FieldError{Field: FieldPackageName, Message: "You already have a package of this name."}
	}
	pkg := Package{Owner: actor.Username, Kind: kind, Name: form.Name, Limits: limits}
	if err := service.store.insertPackage(ctx, pkg); err != nil {
		return Package{}, err
	}
	return pkg, nil
}

// Package returns one of the actor's own packages, for its edit form. A name the actor has no
// package of is answered like one it may not touch.
func (service *Service) Package(ctx context.Context, actor Account, kind PackageKind, name string) (Package, error) {
	if !MayOwnPackages(actor.Role, kind) {
		return Package{}, ErrNotAllowed
	}
	pkg, found, err := service.store.findPackage(ctx, actor.Username, kind, name)
	if err != nil {
		return Package{}, err
	}
	if !found {
		return Package{}, ErrNotAllowed
	}
	return pkg, nil
}

// EditPackage handles the edit form of a package: the package gets new limits, and so does every
// account that names it. The name stays, because accounts name their package by it. Accounts
// whose limits were set by hand name no package and are not touched.
func (service *Service) EditPackage(ctx context.Context, actor Account, kind PackageKind, name string, form LimitsForm) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	pkg, err := service.Package(ctx, actor, kind, name)
	if err != nil {
		return err
	}
	limits, err := ParseLimits(form, kind)
	if err != nil {
		return err
	}
	naming, err := service.store.accountsNamingPackage(ctx, pkg)
	if err != nil {
		return err
	}
	if kind == KindUser {
		changed := make([]Account, len(naming))
		for position, account := range naming {
			changed[position] = account
			changed[position].Limits = limits
		}
		if err := service.checkHandingOut(ctx, actor, LevelReseller, changed...); err != nil {
			return err
		}
	}
	if err := service.store.setPackageLimits(ctx, pkg, limits); err != nil {
		return err
	}
	usernames := make([]string, len(naming))
	for position, account := range naming {
		usernames[position] = account.Username
	}
	return service.follow(ctx, usernames...)
}

// DeletePackages handles the delete button of a packages page: names are the ticked rows.
// Nothing is deleted when one of them is not the actor's or is still named by an account.
func (service *Service) DeletePackages(ctx context.Context, actor Account, kind PackageKind, names []string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	var packages []Package
	for _, name := range names {
		pkg, err := service.deletablePackage(ctx, actor, kind, name)
		if err != nil {
			return err
		}
		packages = append(packages, pkg)
	}
	for _, pkg := range packages {
		if err := service.store.deletePackage(ctx, pkg); err != nil {
			return err
		}
	}
	return nil
}

func (service *Service) deletablePackage(ctx context.Context, actor Account, kind PackageKind, name string) (Package, error) {
	pkg, found, err := service.store.findPackage(ctx, actor.Username, kind, name)
	if err != nil {
		return Package{}, err
	}
	if !found {
		return Package{}, ErrNotAllowed
	}
	naming, err := service.store.accountsNamingPackage(ctx, pkg)
	if err != nil {
		return Package{}, err
	}
	if len(naming) > 0 {
		message := fmt.Sprintf("Package %s cannot be deleted: %s still has it.", pkg.Name, naming[0].Username)
		return Package{}, &FieldError{Message: message}
	}
	return pkg, nil
}
