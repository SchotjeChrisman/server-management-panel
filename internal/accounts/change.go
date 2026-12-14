package accounts

import (
	"context"
	"errors"

	"serverpanel/internal/passwords"
)

// Suspend handles the suspend button of a list: usernames are the ticked rows, and each has its
// suspended mark turned around. Nothing changes when one name is refused.
func (service *Service) Suspend(ctx context.Context, actor Account, level Level, usernames []string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	targets, err := service.targets(ctx, actor, level, ActionSuspend, usernames)
	if err != nil {
		return err
	}
	return service.turnSuspension(ctx, targets, true)
}

// SetSuspended sets the suspended mark of one account to what is asked, outright: an account
// that has the mark that way already is left as it is. It is for the API, whose two routes say
// what the mark is to be and do not turn it around.
func (service *Service) SetSuspended(ctx context.Context, actor Account, level Level, username string, suspended bool) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	target, err := service.target(ctx, actor, level, ActionSuspend, username)
	if err != nil {
		return err
	}
	if target.Suspended == suspended {
		return nil
	}
	return service.turnSuspension(ctx, []Account{target}, true)
}

// SetSuspendedByPanel is the panel's own suspension of an account, which the count of usage
// makes when the account goes over its bandwidth limit and takes back in the next month. It is
// a suspension as a person makes it, with every step the rest of the panel follows it with.
// hasChanged is false for an account that has that mark already, or that does not exist.
func (service *Service) SetSuspendedByPanel(ctx context.Context, username string, suspended bool) (hasChanged bool, err error) {
	service.changes.Lock()
	defer service.changes.Unlock()

	target, found, err := service.store.Account(ctx, username)
	if err != nil || !found || target.Suspended == suspended {
		return false, err
	}
	return true, service.turnSuspension(ctx, []Account{target}, false)
}

// turnSuspension turns the suspended mark of every target around, unless that would leave the
// panel without an admin that can sign in. isByPerson says a person asked for it, which the
// function of CallOnSuspensionByPerson is told of first. The caller holds the lock and has
// checked that the actor may do this to each of them.
func (service *Service) turnSuspension(ctx context.Context, targets []Account, isByPerson bool) error {
	if err := service.checkAdminRemainsAfterTurning(ctx, targets); err != nil {
		return err
	}
	var turned []string
	for _, target := range targets {
		if isByPerson && service.suspendedByPerson != nil {
			if err := service.suspendedByPerson(ctx, target.Username, !target.Suspended); err != nil {
				return err
			}
		}
		if !target.Suspended && service.keepOut != nil {
			if err := service.keepOut(ctx, target.Username); err != nil {
				// The targets marked before this one are followed all the same.
				return errors.Join(err, service.follow(ctx, turned...))
			}
		}
		if err := service.store.setSuspended(ctx, target.Username, !target.Suspended, service.now()); err != nil {
			return err
		}
		turned = append(turned, target.Username)
		if target.Suspended {
			continue
		}
		// The users it created are kept out with it. Ending their sessions now keeps them ended
		// when the account is unsuspended before such a user asks for the next page.
		if err := service.store.endSessionsOfUsersCreatedBy(ctx, target.Username, service.now()); err != nil {
			return err
		}
	}
	return service.follow(ctx, turned...)
}

func (service *Service) checkAdminRemainsAfterTurning(ctx context.Context, turned []Account) error {
	admins, err := service.store.accountsWithRole(ctx, RoleAdmin)
	if err != nil {
		return err
	}
	for i := range admins {
		if containsUsername(turned, admins[i].Username) {
			admins[i].Suspended = !admins[i].Suspended
		}
	}
	return checkActiveAdmin(admins)
}

// SetPassword handles the forms where an admin or a reseller sets the password of another account.
// The username is typed there, so a name the actor may not touch comes back as a FieldError on it.
func (service *Service) SetPassword(ctx context.Context, actor Account, level Level, username string, password NewPassword) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	_, err := service.target(ctx, actor, level, ActionSetPassword, username)
	if errors.Is(err, ErrNotAllowed) {
		return &FieldError{Field: FieldUsername, Message: "There is no account of this name whose password you may set."}
	}
	if err != nil {
		return err
	}
	return service.storePassword(ctx, username, password)
}

// ChangeOwnPassword handles the Change password form of User level. It ends every session of the
// account, the one the form came from included, so the person signs in again.
func (service *Service) ChangeOwnPassword(ctx context.Context, actor Account, currentPassword string, password NewPassword) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	// The actor was read before the lock was taken; the hash to compare with is the one stored now.
	account, found, err := service.store.Account(ctx, actor.Username)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotAllowed
	}
	if !passwords.Verify(account.PasswordHash, currentPassword) {
		return &FieldError{Field: FieldCurrentPassword, Message: "This is not your current password."}
	}
	return service.storePassword(ctx, account.Username, password)
}

// SetOwnEmail handles the E-mail field of Statistics / logs of User level: the account gives
// itself another e-mail address.
func (service *Service) SetOwnEmail(ctx context.Context, actor Account, email string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	if err := checkEmail(email); err != nil {
		return err
	}
	return service.store.setEmail(ctx, actor.Username, email)
}

// SetPasswordOnServer is for the command `panel-web set-password <username>`, run on the server itself.
// There is no actor: whoever can run that command can already read and write the database.
func (service *Service) SetPasswordOnServer(ctx context.Context, username, password string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	_, found, err := service.store.Account(ctx, username)
	if err != nil {
		return err
	}
	if !found {
		return &FieldError{Field: FieldUsername, Message: "There is no account of this name."}
	}
	return service.storePassword(ctx, username, NewPassword{Password: password, Repeat: password})
}

// ResetPassword is for the link of a lost password: whoever opened it had the account's mailbox,
// which stands in for the current password. Like every password change it ends the account's
// sessions and trusted devices; two-step sign-in stays as it is.
func (service *Service) ResetPassword(ctx context.Context, username string, password NewPassword) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	_, found, err := service.store.Account(ctx, username)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotAllowed
	}
	return service.storePassword(ctx, username, password)
}

func (service *Service) storePassword(ctx context.Context, username string, password NewPassword) error {
	if err := passwords.Check(password.Password); err != nil {
		return &FieldError{Field: FieldPassword, Message: err.Error()}
	}
	if password.Repeat != password.Password {
		return &FieldError{Field: FieldRepeatPassword, Message: "The two passwords are not the same."}
	}
	hash, err := passwords.Hash(password.Password)
	if err != nil {
		return err
	}
	return service.store.setPasswordHash(ctx, username, hash, service.now())
}

// GivePackage handles the Change package form of a Modify page: the account gets a copy of the
// limits of one of the actor's own packages.
func (service *Service) GivePackage(ctx context.Context, actor Account, level Level, username, packageName string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	target, err := service.target(ctx, actor, level, ActionModify, username)
	if err != nil {
		return err
	}
	pkg, err := service.packageToGive(ctx, actor, target.Role, packageName)
	if err != nil {
		return err
	}
	target.Limits = pkg.Limits
	if err := service.checkHandingOut(ctx, actor, level, target); err != nil {
		return err
	}
	if err := service.store.setLimits(ctx, username, pkg.Limits, pkg.Owner, pkg.Name); err != nil {
		return err
	}
	return service.follow(ctx, username)
}

// SetLimits handles the Manually change settings form of a Modify page.
// The account no longer names a package afterwards.
func (service *Service) SetLimits(ctx context.Context, actor Account, level Level, username string, form LimitsForm) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	target, err := service.target(ctx, actor, level, ActionModify, username)
	if err != nil {
		return err
	}
	limits, err := ParseLimits(form, PackageKindFor(target.Role))
	if err != nil {
		return err
	}
	target.Limits = limits
	if err := service.checkHandingOut(ctx, actor, level, target); err != nil {
		return err
	}
	if err := service.store.setLimits(ctx, username, limits, "", ""); err != nil {
		return err
	}
	return service.follow(ctx, username)
}
