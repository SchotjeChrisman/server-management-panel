package accounts

import "slices"

// Level is one of the three sides of the panel. Every request is made at one level:
// the one its page belongs to.
type Level string

const (
	LevelAdmin    Level = "admin"
	LevelReseller Level = "reseller"
	LevelUser     Level = "user"
)

// Levels returns the levels an account of this role has, the highest first.
func Levels(role Role) []Level {
	switch role {
	case RoleAdmin:
		return []Level{LevelAdmin, LevelReseller, LevelUser}
	case RoleReseller:
		return []Level{LevelReseller, LevelUser}
	case RoleUser:
		return []Level{LevelUser}
	}
	return nil
}

func HasLevel(role Role, level Level) bool {
	return slices.Contains(Levels(role), level)
}

// MayCreate says whether the actor, working at this level, may create an account of this role.
func MayCreate(actor Account, level Level, role Role) bool {
	if !HasLevel(actor.Role, level) {
		return false
	}
	switch level {
	case LevelAdmin:
		return role == RoleAdmin || role == RoleReseller
	case LevelReseller:
		return role == RoleUser
	}
	return false
}

// Action is something one account does to another.
type Action string

const (
	ActionSee         Action = "see"
	ActionSuspend     Action = "suspend" // and unsuspend
	ActionDelete      Action = "delete"
	ActionModify      Action = "modify" // give a package or set the limits by hand
	ActionSetPassword Action = "set password"
	ActionSignInAs    Action = "sign in as" // work in the panel as the target
	ActionSendMessage Action = "send a message"
)

// May says whether the actor, working at this level, may do this to the target.
// Changing one's own password is not in here: every account may, at User level, giving the current one.
func May(actor Account, level Level, action Action, target Account) bool {
	if !HasLevel(actor.Role, level) {
		return false
	}
	switch level {
	case LevelAdmin:
		return adminMay(actor, action, target)
	case LevelReseller:
		return target.Role == RoleUser && target.Creator == actor.Username
	}
	return false
}

func adminMay(actor Account, action Action, target Account) bool {
	switch action {
	case ActionSee:
		return true
	case ActionModify:
		return target.Role == RoleReseller
	case ActionSignInAs:
		// Signing in as an admin would end no session of it and ask no second step, so the
		// other admin would not notice.
		return target.Role != RoleAdmin
	}
	return target.Username != actor.Username
}

// KeptOut says whether an account cannot use the panel: it is suspended, or it is a user and the
// account that created it is suspended. A reseller or an admin is kept out by its own suspension alone,
// so suspending an admin does not shut out the resellers and admins it made.
// creator is what Store.Creator returns for the account.
func KeptOut(account, creator Account) bool {
	if account.Suspended {
		return true
	}
	return account.Role == RoleUser && creator.Suspended
}

// HasActiveAdmin says whether one of these accounts is an admin that can sign in.
// A change that would make this false for all accounts together is refused.
func HasActiveAdmin(accounts []Account) bool {
	return slices.ContainsFunc(accounts, func(account Account) bool {
		return account.Role == RoleAdmin && !account.Suspended && !account.NotFinished
	})
}

// PackageKindFor returns the kind of package an account of this role is given.
// It is empty for an admin: no package of any kind can be given to one.
func PackageKindFor(role Role) PackageKind {
	switch role {
	case RoleReseller:
		return KindReseller
	case RoleUser:
		return KindUser
	}
	return ""
}

// MayOwnPackages says whether an account of this role makes packages of this kind:
// admins make reseller packages, resellers and admins make user packages.
func MayOwnPackages(role Role, kind PackageKind) bool {
	switch kind {
	case KindReseller:
		return HasLevel(role, LevelAdmin)
	case KindUser:
		return HasLevel(role, LevelReseller)
	}
	return false
}
