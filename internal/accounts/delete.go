package accounts

import (
	"context"
	"errors"
	"fmt"
)

// Delete handles the delete button of a list: usernames are the ticked rows.
// A reseller's users are deleted before it, one by one. Nothing is deleted when one name is refused;
// when the root service fails halfway, what was deleted stays deleted and the request can be repeated.
func (service *Service) Delete(ctx context.Context, actor Account, level Level, usernames []string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	plan, err := service.deletable(ctx, actor, level, usernames)
	if err != nil {
		return err
	}
	if err := service.checkEachCanGo(ctx, plan); err != nil {
		return err
	}
	for _, account := range plan {
		if err := service.deleteOne(ctx, account); err != nil {
			return err
		}
	}
	return nil
}

// checkEachCanGo asks the check CallToCheckDelete was given about every account of the plan.
func (service *Service) checkEachCanGo(ctx context.Context, plan []Account) error {
	if service.checkDelete == nil {
		return nil
	}
	for _, account := range plan {
		if err := service.checkDelete(ctx, account.Username); err != nil {
			return err
		}
	}
	return nil
}

// ToDelete returns every account that Delete would remove for these ticked rows, the users of a
// reseller before the reseller, after the checks of Delete and without changing anything. The
// list asks its question about them before it deletes.
func (service *Service) ToDelete(ctx context.Context, actor Account, level Level, usernames []string) ([]Account, error) {
	return service.deletable(ctx, actor, level, usernames)
}

// deletable returns the accounts to delete for these names, in order, or why none is deleted.
func (service *Service) deletable(ctx context.Context, actor Account, level Level, usernames []string) ([]Account, error) {
	targets, err := service.targets(ctx, actor, level, ActionDelete, usernames)
	if err != nil {
		return nil, err
	}
	plan, err := service.deletionPlan(ctx, targets)
	if err != nil {
		return nil, err
	}
	if err := service.checkAdminRemainsWithout(ctx, plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// deletionPlan returns every account to delete in order: the users of a reseller before the reseller.
func (service *Service) deletionPlan(ctx context.Context, targets []Account) ([]Account, error) {
	var plan []Account
	for _, target := range targets {
		below, err := service.accountsToDeleteFirst(ctx, target)
		if err != nil {
			return nil, err
		}
		for _, account := range append(below, target) {
			if !containsUsername(plan, account.Username) {
				plan = append(plan, account)
			}
		}
	}
	return plan, nil
}

func (service *Service) accountsToDeleteFirst(ctx context.Context, target Account) ([]Account, error) {
	switch target.Role {
	case RoleReseller:
		return service.store.accountsCreatedBy(ctx, target.Username)
	case RoleAdmin:
		held, err := service.store.accountsHeldBy(ctx, target.Username)
		if err != nil {
			return nil, err
		}
		if len(held) > 0 {
			message := fmt.Sprintf("%s cannot be deleted: it still has accounts under it or accounts that use its packages.", target.Username)
			return nil, &FieldError{Message: message}
		}
	}
	return nil, nil
}

func (service *Service) checkAdminRemainsWithout(ctx context.Context, deleted []Account) error {
	admins, err := service.store.accountsWithRole(ctx, RoleAdmin)
	if err != nil {
		return err
	}
	var remaining []Account
	for _, admin := range admins {
		if !containsUsername(deleted, admin.Username) {
			remaining = append(remaining, admin)
		}
	}
	return checkActiveAdmin(remaining)
}

func checkActiveAdmin(admins []Account) error {
	if !HasActiveAdmin(admins) {
		return &FieldError{Message: "At least one admin that is not suspended must remain."}
	}
	return nil
}

// ErrStaysNotFinished means ClearNotFinished left accounts marked not finished, because the
// database server still holds something under their names or could not be asked: the next start
// clears them.
var ErrStaysNotFinished = errors.New("accounts stay not finished until the next start")

// ClearNotFinished is called once when the program starts. An account still marked not finished was
// being created or deleted when the program stopped; it is removed the way a deleted account is, which frees its
// name and, when it was the first admin, opens first run again. It returns the names it removed,
// and ErrStaysNotFinished beside them when it had to leave some for the next start.
func (service *Service) ClearNotFinished(ctx context.Context) (cleared []string, err error) {
	service.changes.Lock()
	defer service.changes.Unlock()

	notFinished, err := service.store.accountsNotFinished(ctx)
	if err != nil {
		return nil, err
	}
	var staying []error
	for _, account := range notFinished {
		err := service.deleteOne(ctx, account)
		if isHeldByDatabaseServer(err) {
			staying = append(staying, err)
			continue
		}
		// A refusal means the system has a user of that name that the panel did not make:
		// it was there before the row was written, so only the row goes.
		// ponytail: a refusal because the user still runs a process drops the row all the same and
		// leaves the system user; tell the two apart once accounts run processes.
		if isRefusal(err) {
			err = service.store.deleteAccount(ctx, account.Username)
		}
		if err != nil {
			return cleared, err
		}
		cleared = append(cleared, account.Username)
	}
	if len(staying) > 0 {
		return cleared, fmt.Errorf("%w: %w", ErrStaysNotFinished, errors.Join(staying...))
	}
	return cleared, nil
}

// deleteOne ends the account's sessions, marks the account not finished, has the rest of the panel
// let go of it, asks the root service to remove the system user and removes the row after it. Each
// step can be repeated when a later one failed. The mark comes first so that a panel that stops
// before the row is gone clears the account away at its next start, instead of keeping an account
// without a system user.
func (service *Service) deleteOne(ctx context.Context, account Account) error {
	if err := service.store.endSessions(ctx, account.Username, service.now()); err != nil {
		return err
	}
	if err := service.store.markNotFinished(ctx, account.Username); err != nil {
		return err
	}
	if service.beforeDelete != nil {
		if err := service.beforeDelete(ctx, account.Username); err != nil {
			// The system user is untouched, so the account is what it was again and keeps its
			// sign-in, whatever of its sites and addresses is gone by now.
			err = fmt.Errorf("let go of what the account %s has: %w", account.Username, err)
			return errors.Join(err, service.putMarkBack(ctx, account))
		}
	}
	waiting, stopWaiting := forRootService(ctx)
	defer stopWaiting()
	if err := service.systemUsers.DeleteUser(waiting, account.Username); err != nil {
		err = fmt.Errorf("delete the system user %s: %w", account.Username, err)
		// A refusal leaves the system user as it was, so the account is what it was again. Without
		// an answer nobody knows, and the mark stays until the delete is repeated or the panel starts.
		if isRefusal(err) {
			return errors.Join(err, service.putMarkBack(ctx, account))
		}
		return err
	}
	// The system user is gone, so the row goes too even when the browser has gone away meanwhile.
	return service.store.deleteAccount(context.WithoutCancel(ctx), account.Username)
}

// putMarkBack clears the not finished mark of an account whose delete stopped before its system
// user was touched, unless the account had the mark before the delete began.
func (service *Service) putMarkBack(ctx context.Context, account Account) error {
	if account.NotFinished {
		return nil
	}
	return service.store.markFinished(context.WithoutCancel(ctx), account.Username)
}
