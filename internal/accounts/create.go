package accounts

import (
	"context"
	"errors"
	"fmt"
	"net/mail"

	"serverpanel/internal/passwords"
)

// CreateFirstAdmin creates the admin of first run. It answers ErrAccountsExist when any account exists.
func (service *Service) CreateFirstAdmin(ctx context.Context, form NewAccount) (Account, error) {
	service.changes.Lock()
	defer service.changes.Unlock()

	if err := service.checkNewAccount(ctx, form); err != nil {
		return Account{}, err
	}
	account := service.newAccount(form, RoleAdmin, form.Username)
	account.Limits = UnlimitedLimits()
	hash, err := passwords.Hash(form.Password)
	if err != nil {
		return Account{}, err
	}
	account.PasswordHash = hash
	inserted, err := service.store.insertFirstAccount(ctx, account)
	if err != nil {
		return Account{}, err
	}
	if !inserted {
		return Account{}, ErrAccountsExist
	}
	return service.finish(ctx, account)
}

// CreateAdmin handles the Create admin form of Admin level.
func (service *Service) CreateAdmin(ctx context.Context, actor Account, form NewAccount) (Account, error) {
	return service.create(ctx, actor, LevelAdmin, RoleAdmin, form)
}

// CreateReseller handles the Create reseller form of Admin level.
// form.PackageName names one of the actor's reseller packages.
func (service *Service) CreateReseller(ctx context.Context, actor Account, form NewAccount) (Account, error) {
	return service.create(ctx, actor, LevelAdmin, RoleReseller, form)
}

// CreateUser handles the Create account form of Reseller level.
// form.PackageName names one of the actor's user packages.
func (service *Service) CreateUser(ctx context.Context, actor Account, form NewAccount) (Account, error) {
	return service.create(ctx, actor, LevelReseller, RoleUser, form)
}

func (service *Service) create(ctx context.Context, actor Account, level Level, role Role, form NewAccount) (Account, error) {
	service.changes.Lock()
	defer service.changes.Unlock()

	account, err := service.checkedNewAccount(ctx, actor, level, role, form)
	if err != nil {
		return Account{}, err
	}
	hash, err := passwords.Hash(form.Password)
	if err != nil {
		return Account{}, err
	}
	account.PasswordHash = hash
	if err := service.store.insertAccount(ctx, account); err != nil {
		return Account{}, err
	}
	return service.finish(ctx, account)
}

// CheckNew says whether a create form for an account of this role would be taken as it stands,
// and returns the limits the new account would get. Nothing is created. The create forms that
// also make a domain check the domain and the address against these limits before anything is
// made.
func (service *Service) CheckNew(ctx context.Context, actor Account, level Level, role Role, form NewAccount) (Limits, error) {
	account, err := service.checkedNewAccount(ctx, actor, level, role, form)
	return account.Limits, err
}

// checkedNewAccount runs every check of a create form and returns the account it describes,
// marked not finished and still without its password hash.
func (service *Service) checkedNewAccount(ctx context.Context, actor Account, level Level, role Role, form NewAccount) (Account, error) {
	if !MayCreate(actor, level, role) {
		return Account{}, ErrNotAllowed
	}
	if err := service.checkNewAccount(ctx, form); err != nil {
		return Account{}, err
	}
	account := service.newAccount(form, role, actor.Username)
	if role == RoleAdmin {
		account.Limits = UnlimitedLimits()
		return account, nil
	}
	pkg, err := service.packageToGive(ctx, actor, role, form.PackageName)
	if err != nil {
		return Account{}, err
	}
	account.Limits, account.PackageOwner, account.PackageName = pkg.Limits, pkg.Owner, pkg.Name
	if err := service.checkHandingOut(ctx, actor, level, account); err != nil {
		return Account{}, err
	}
	return account, nil
}

// checkNewAccount checks the fields every create form has.
func (service *Service) checkNewAccount(ctx context.Context, form NewAccount) error {
	if err := service.checkUsername(form.Username); err != nil {
		return &FieldError{Field: FieldUsername, Message: err.Error()}
	}
	if err := checkEmail(form.Email); err != nil {
		return err
	}
	if err := passwords.Check(form.Password); err != nil {
		return &FieldError{Field: FieldPassword, Message: err.Error()}
	}
	_, taken, err := service.store.Account(ctx, form.Username)
	if err != nil {
		return err
	}
	if taken {
		return &FieldError{Field: FieldUsername, Message: "This username is taken."}
	}
	return nil
}

// newAccount returns the account a checked form describes, marked not finished,
// still without limits and without its password hash.
func (service *Service) newAccount(form NewAccount, role Role, creator string) Account {
	return Account{
		Username:    form.Username,
		Role:        role,
		Creator:     creator,
		Email:       form.Email,
		NotFinished: true,
		// A session of an earlier account of the same name began before this moment and so does not count.
		SessionsCountFrom: service.now(),
	}
}

// checkEmail refuses, at its field, what is no e-mail address.
func checkEmail(text string) error {
	if !IsEmailAddress(text) {
		return &FieldError{Field: FieldEmail, Message: "Give an e-mail address, such as name@example.com."}
	}
	return nil
}

// maxEmailLength is the longest address mail servers take (RFC 5321).
const maxEmailLength = 254

// IsEmailAddress accepts a bare address only: "Name <name@example.com>" parses as well but is not one.
func IsEmailAddress(text string) bool {
	if len(text) > maxEmailLength {
		return false
	}
	parsed, err := mail.ParseAddress(text)
	return err == nil && parsed.Address == text
}

// packageToGive finds the package of the right kind for the receiver among the giver's own packages.
func (service *Service) packageToGive(ctx context.Context, giver Account, receiver Role, name string) (Package, error) {
	if name == "" {
		return Package{}, &FieldError{Field: FieldPackage, Message: "Choose a package."}
	}
	pkg, found, err := service.store.findPackage(ctx, giver.Username, PackageKindFor(receiver), name)
	if err != nil {
		return Package{}, err
	}
	if !found {
		return Package{}, &FieldError{Field: FieldPackage, Message: "You have no package of this name."}
	}
	return pkg, nil
}

// finish makes the system user of an account whose row is written and marked not finished,
// then clears the mark. When the system user cannot be made the row is removed again.
func (service *Service) finish(ctx context.Context, account Account) (Account, error) {
	// What follows the root service's answer must happen even when the browser has gone away meanwhile.
	afterwards := context.WithoutCancel(ctx)
	waiting, stopWaiting := forRootService(ctx)
	defer stopWaiting()

	err := service.systemUsers.CreateUser(waiting, account.Username)
	if isRefusal(err) {
		if removeErr := service.store.deleteAccount(afterwards, account.Username); removeErr != nil {
			return Account{}, errors.Join(err, removeErr)
		}
		// The form passed every check of the panel, so what the root service turns down is the
		// name: the system has a user, a group or a home folder of that name already.
		message := "The server cannot take this username: " + err.Error() + "."
		return Account{}, &FieldError{Field: FieldUsername, Message: message}
	}
	if err != nil {
		// Without an answer the system user may exist all the same, so the account is deleted like
		// any other. Should that fail too, the row keeps its mark and the next start clears it.
		err = fmt.Errorf("create the system user %s: %w", account.Username, err)
		return Account{}, errors.Join(err, service.deleteOne(afterwards, account))
	}
	if err := service.store.markFinished(afterwards, account.Username); err != nil {
		return Account{}, err
	}
	account.NotFinished = false
	return account, nil
}
