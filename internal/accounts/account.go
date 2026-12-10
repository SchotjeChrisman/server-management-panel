// Package accounts holds the panel's accounts and packages: what they are, who may do what to whom,
// where they are stored, and the service that changes them in step with the system users.
package accounts

import (
	"errors"
	"time"
)

type Role string

const (
	RoleAdmin    Role = "admin"
	RoleReseller Role = "reseller"
	RoleUser     Role = "user"
)

// Account is one person's sign-in to the panel. Its username is also the name of its system user.
type Account struct {
	Username string
	Role     Role
	// Creator is the username of the account that made this one; the first admin is its own creator.
	Creator      string
	Email        string
	PasswordHash string
	Limits       Limits
	// PackageOwner and PackageName name the package the limits were copied from.
	// Both are empty when the limits were set by hand, and for an admin.
	PackageOwner string
	PackageName  string
	Suspended    bool
	// NotFinished is set from the moment the account is written until its system user exists.
	NotFinished bool
	// SessionsCountFrom is the moment after which a session must have begun to count.
	// Setting the password, suspending, unsuspending and deleting move it forward, which ends every
	// open session.
	SessionsCountFrom time.Time
}

// NewAccount is a create form as it was sent. The role and the creator are not in it:
// they follow from who is signed in and which form it is.
type NewAccount struct {
	Username string
	Email    string
	Password string
	// PackageName is not read for an admin, who has no package.
	PackageName string
}

// NewPassword is the two password fields of a form that sets a password.
type NewPassword struct {
	Password string
	Repeat   string
}

// Names of form fields, as FieldError.Field carries them.
const (
	FieldUsername        = "username"
	FieldEmail           = "email"
	FieldPassword        = "password"
	FieldRepeatPassword  = "repeat_password"
	FieldCurrentPassword = "current_password"
	FieldPackage         = "package"
	FieldPackageName     = "package_name"
)

// FieldError is a refusal the person at the form can do something about.
// Field names the form field it belongs to and is empty when it is about the request as a whole,
// such as a ticked list. Message is a sentence to show as it is.
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string {
	return e.Message
}

var (
	// ErrNotAllowed means the signed-in account may not do this, or not to one of the named accounts.
	// It is also the answer for a name that does not exist, so nobody learns which names do.
	ErrNotAllowed = errors.New("not allowed")

	// ErrAccountsExist means the first admin cannot be created because there is an account already.
	ErrAccountsExist = errors.New("an account exists already")
)
