package accounts

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// SystemUsers is the part of the root service the accounts need: every account is a real system user.
//
// Its errors are of two kinds. When the root service was reached and answered that it will not do
// this, the error has a method RootServiceRefused() bool that answers true, as rootapi.RefusedError
// has; when the refusal of DeleteUser came from the database server, which may still hold
// something under the username, it also has a method DatabaseServerMayHold() bool that answers
// true. Any other error means the root service gave no answer.
type SystemUsers interface {
	CreateUser(ctx context.Context, username string) error
	DeleteUser(ctx context.Context, username string) error
}

// isRefusal says whether the root service answered and said no, as opposed to not answering.
func isRefusal(err error) bool {
	var refused interface{ RootServiceRefused() bool }
	return errors.As(err, &refused) && refused.RootServiceRefused()
}

// isHeldByDatabaseServer says whether the root service refused to delete a system user because
// the database server still holds something under its name or could not be asked whether it
// does. Such a refusal says nothing about who made the system user.
func isHeldByDatabaseServer(err error) bool {
	var refused interface{ DatabaseServerMayHold() bool }
	return errors.As(err, &refused) && refused.DatabaseServerMayHold()
}

// rootServiceWait is how long a create or a delete waits for the root service's answer. useradd
// and userdel take well under a second.
const rootServiceWait = 30 * time.Second

// forRootService returns the context of one request to the root service. It outlives the browser's
// request, because the root service carries on once it has read what it was asked, and ends by
// itself, because every account change waits behind the one that is running.
func forRootService(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), rootServiceWait)
}

// Service is what the pages call: one method per form and per list.
//
// Every method takes the signed-in account as actor, and most take the level of the page the request
// came from. A method answers with one of three kinds of error: a *FieldError to show in the form,
// ErrNotAllowed, or anything else, which is a failure of the panel itself.
type Service struct {
	store         *Store
	systemUsers   SystemUsers
	checkUsername func(name string) error
	now           func() time.Time
	// checkDelete is what CallToCheckDelete was given; nil: nothing.
	checkDelete func(ctx context.Context, username string) error
	// beforeDelete is what CallBeforeDelete was given; nil: nothing.
	beforeDelete func(ctx context.Context, username string) error
	// afterChange is what CallAfterChange was given; nil: nothing.
	afterChange func(ctx context.Context, username string) error
	// keepOut is what CallBeforeKeepingOut was given; nil: nothing.
	keepOut func(ctx context.Context, username string) error
	// suspendedByPerson is what CallOnSuspensionByPerson was given; nil: nothing.
	suspendedByPerson func(ctx context.Context, username string, suspended bool) error
	// checkUsersLimits is what CallToCheckHandingOut was given; nil: nothing is refused.
	checkUsersLimits func(reseller Account, usersLimits []Limits) error

	// changes is held by every method that changes something, so two requests cannot race each other.
	changes sync.Mutex
}

// NewService builds the service. checkUsername is the username rule the root service also applies;
// its error text is shown next to the username field. now is the clock.
func NewService(store *Store, systemUsers SystemUsers, checkUsername func(name string) error, now func() time.Time) *Service {
	return &Service{store: store, systemUsers: systemUsers, checkUsername: checkUsername, now: now}
}

// CallToCheckDelete has the service call a function for every account a delete removes, before
// the first of them is touched. The program hands it what finds out whether the rest of the panel
// can let go of the account, such as whether the database server can be asked. When it fails for
// one account the whole delete is refused with nothing changed. It is set once, before the service
// is used.
func (service *Service) CallToCheckDelete(check func(ctx context.Context, username string) error) {
	service.checkDelete = check
}

// CallBeforeDelete has the service call a function before it removes an account's system user and
// row. The program hands it what lets go of everything else of the panel that names the account,
// such as its IP addresses: those packages read the accounts, so the accounts cannot call them by
// name. It is set once, before the service is used. When the function fails the delete stops there
// and can be repeated.
func (service *Service) CallBeforeDelete(letGo func(ctx context.Context, username string) error) {
	service.beforeDelete = letGo
}

// CallAfterChange has the service call a function for each account whose suspended mark or
// limits it has just changed. The program hands it what brings the server in step with the
// account, such as writing its sites again; those packages read the accounts, so the accounts
// cannot call them by name. It is set once, before the service is used.
func (service *Service) CallAfterChange(follow func(ctx context.Context, username string) error) {
	service.afterChange = follow
}

// CallBeforeKeepingOut has the service call a function before it stores the suspended mark of
// an account, by a person or by the panel, and not before it lets one in. The program hands it
// what locks the system users the mark keeps out, so that a panel-web cut off between the lock
// and the mark leaves them locked; the start of the panel unlocks one whose mark was never
// stored. When the function fails nothing is changed. It is set once, before the service is used.
func (service *Service) CallBeforeKeepingOut(keepOut func(ctx context.Context, username string) error) {
	service.keepOut = keepOut
}

// CallOnSuspensionByPerson has the service call a function before a person suspends or
// unsuspends an account, and not before the panel does it by itself. The count of usage hands it
// what tells its suspensions for bandwidth that a person decided. When the function fails
// nothing is changed. It is set once, before the service is used.
func (service *Service) CallOnSuspensionByPerson(told func(ctx context.Context, username string, suspended bool) error) {
	service.suspendedByPerson = told
}

// CallToCheckHandingOut has the service ask a function before a change at Reseller level gives
// the users of a reseller other limits: creating a user, giving one a package, setting its limits
// by hand and editing a user package. It gets the reseller and the limits all its users would
// have, and its error refuses the change. The program hands it the overselling check of the
// count of usage. It is set once, before the service is used.
func (service *Service) CallToCheckHandingOut(check func(reseller Account, usersLimits []Limits) error) {
	service.checkUsersLimits = check
}

// ErrChangeNotFollowed means a change of an account is stored, but the server could not be
// brought in step with it: a suspended account is kept out of the panel while its sites still
// answer. The next change of the account or the next start of the panel brings them in step.
var ErrChangeNotFollowed = errors.New("the change is stored, but the server does not follow it yet")

// follow tells the rest of the panel that these accounts have a new suspended mark or new
// limits. Every account is told of, also after one failed: the rows are written by now.
func (service *Service) follow(ctx context.Context, usernames ...string) error {
	if service.afterChange == nil {
		return nil
	}
	var failures []error
	for _, username := range usernames {
		if err := service.afterChange(ctx, username); err != nil {
			failures = append(failures, fmt.Errorf("bring the server in step with the account %s: %w", username, err))
		}
	}
	if len(failures) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %w", ErrChangeNotFollowed, errors.Join(failures...))
}

// Accounts lists the accounts of one role that the actor sees at this level:
// every one at Admin level, the users the actor created at Reseller level.
func (service *Service) Accounts(ctx context.Context, actor Account, level Level, role Role) ([]Account, error) {
	if !HasLevel(actor.Role, level) {
		return nil, ErrNotAllowed
	}
	withRole, err := service.store.accountsWithRole(ctx, role)
	if err != nil {
		return nil, err
	}
	// Filtering here and not in SQL keeps May the only place that says who sees whom.
	var visible []Account
	for _, account := range withRole {
		if May(actor, level, ActionSee, account) {
			visible = append(visible, account)
		}
	}
	return visible, nil
}

// Account returns one account for its page, when the actor may see it at this level.
func (service *Service) Account(ctx context.Context, actor Account, level Level, username string) (Account, error) {
	return service.target(ctx, actor, level, ActionSee, username)
}

// target looks up the account a request names and refuses when the actor may not do this to it.
func (service *Service) target(ctx context.Context, actor Account, level Level, action Action, username string) (Account, error) {
	account, found, err := service.store.Account(ctx, username)
	if err != nil {
		return Account{}, err
	}
	if !found || !May(actor, level, action, account) {
		return Account{}, ErrNotAllowed
	}
	return account, nil
}

// targets looks up every account a request names, each name once. One name the actor may not
// touch refuses the whole request, before anything is changed.
func (service *Service) targets(ctx context.Context, actor Account, level Level, action Action, usernames []string) ([]Account, error) {
	var accounts []Account
	for _, username := range usernames {
		if containsUsername(accounts, username) {
			continue
		}
		account, err := service.target(ctx, actor, level, action, username)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, nil
}

func containsUsername(accounts []Account, username string) bool {
	for _, account := range accounts {
		if account.Username == username {
			return true
		}
	}
	return false
}
