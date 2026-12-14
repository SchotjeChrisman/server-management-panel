package accounts

import "context"

// checkHandingOut asks the function of CallToCheckHandingOut whether a change at Reseller level
// may give the users of the reseller these limits. changed are the users the change gives new
// limits, a user that is being created among them; the reseller's other users keep theirs. An
// admin working at Reseller level has no limits to hand out from, so nothing it does is asked.
// The caller holds the lock, so of two changes at the limit the second sees the first.
func (service *Service) checkHandingOut(ctx context.Context, reseller Account, level Level, changed ...Account) error {
	if service.checkUsersLimits == nil || level != LevelReseller || reseller.Role != RoleReseller {
		return nil
	}
	users, err := service.store.UsersOf(ctx, reseller.Username)
	if err != nil {
		return err
	}
	usersLimits := make([]Limits, 0, len(users)+len(changed))
	for _, user := range users {
		if !containsUsername(changed, user.Username) {
			usersLimits = append(usersLimits, user.Limits)
		}
	}
	for _, user := range changed {
		usersLimits = append(usersLimits, user.Limits)
	}
	return service.checkUsersLimits(reseller, usersLimits)
}
