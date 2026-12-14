package backups

import (
	"context"
	"fmt"
	"math"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
)

// Who may back up and restore: every account its own backups, with the two settings of 023 on
// top. "Allow a reseller to back up and restore his users" governs the one way a reseller reaches
// a user's backups, Sign in as. The disk usage threshold governs Create backup for an account of
// the role user; an admin who acts as the user is bound by neither.

// bytesPerMB turns a disk space limit into bytes.
const bytesPerMB = 1024 * 1024

// Session is who asks: the session's account, and who acts as it, if anybody.
type Session struct {
	Account accounts.Account
	// ActingFor is the username of the admin or reseller who signed in as the account; empty for
	// the account's own session.
	ActingFor string
}

// OverThresholdError refuses a backup of a home at or over the threshold of 023.
type OverThresholdError struct {
	Percent int
}

func (refusal *OverThresholdError) Error() string {
	return fmt.Sprintf("Backups are allowed below %d %% disk usage.", refusal.Percent)
}

// CheckSession refuses every backup route to a reseller who acts as one of its users while 023
// does not let resellers back up their users.
func (service *Service) CheckSession(ctx context.Context, session Session) error {
	role, err := service.actingRole(ctx, session)
	if err != nil {
		return err
	}
	return refusalOfSession(role, service.settings.Current().IsOn(settings.ResellersBackUpUsers))
}

// actingRole is the role of who acts as the account, or "" in the account's own session.
func (service *Service) actingRole(ctx context.Context, session Session) (accounts.Role, error) {
	if session.ActingFor == "" {
		return "", nil
	}
	actor, found, err := service.accounts.Account(ctx, session.ActingFor)
	if err != nil {
		return "", err
	}
	if !found {
		return "", accounts.ErrNotAllowed
	}
	return actor.Role, nil
}

func refusalOfSession(actingRole accounts.Role, resellersMayBackUp bool) error {
	if actingRole == accounts.RoleReseller && !resellersMayBackUp {
		return ErrResellersNotAllowed
	}
	return nil
}

// checkThreshold refuses a backup of an account the threshold binds when its disk space, as the
// last count of milestone 10 found it, is at or over the percent of its disk space limit. An
// account not counted yet takes 0 bytes.
func (service *Service) checkThreshold(ctx context.Context, owner accounts.Account, actingRole accounts.Role, percent int) error {
	const off, always = 0, 100
	isBound := owner.Role == accounts.RoleUser && actingRole != accounts.RoleAdmin
	switch {
	case !isBound:
		return nil
	case percent == off:
		return ErrBackupsOff
	case percent >= always || owner.Limits.DiskSpaceMB.Unlimited:
		return nil
	}
	limit := min(owner.Limits.DiskSpaceMB.Value, math.MaxInt64/bytesPerMB) * bytesPerMB
	allowed := limit/always*int64(percent) + limit%always*int64(percent)/always
	used, err := service.diskBytes(ctx, owner.Username)
	if err != nil {
		return err
	}
	if used >= allowed {
		return &OverThresholdError{Percent: percent}
	}
	return nil
}
