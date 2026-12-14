package sites

import (
	"context"

	"serverpanel/internal/accounts"
)

// This file counts domains, subdomains and pointers against limits. What an account has,
// unfinished domains included and over all its domains, counts against its own limit. What a
// user has also counts against the limit of the account that created it, together with that
// account's own and those of its other users. A limit without a number refuses nothing, and
// neither does lowering one remove anything.

// counted is one of the things a limit counts.
type counted struct {
	// noun names them in a refusal: "This account has as many domains as its limit allows."
	noun string
	// field is the form field a refusal is shown under.
	field string
	limit func(limits accounts.Limits) accounts.Limit
	// perAccount is the query that gives each username with how many it has.
	perAccount string
}

var (
	countedDomains = counted{
		noun: "domains", field: FieldDomain,
		limit:      func(limits accounts.Limits) accounts.Limit { return limits.Domains },
		perAccount: "SELECT username, COUNT(*) FROM domains GROUP BY username",
	}
	countedSubdomains = counted{
		noun: "subdomains", field: FieldSubdomain,
		limit: func(limits accounts.Limits) accounts.Limit { return limits.Subdomains },
		perAccount: `SELECT domains.username, COUNT(*) FROM subdomains
			JOIN domains ON domains.name = subdomains.domain GROUP BY domains.username`,
	}
	countedPointers = counted{
		noun: "domain pointers", field: FieldPointer,
		limit: func(limits accounts.Limits) accounts.Limit { return limits.DomainPointers },
		perAccount: `SELECT domains.username, COUNT(*) FROM pointers
			JOIN domains ON domains.name = pointers.domain GROUP BY domains.username`,
	}
)

// CountedAgainst returns how many domains count against the Domains limit of an account: its
// own, and those of the users it created.
func (service *Service) CountedAgainst(ctx context.Context, account accounts.Account) (int, error) {
	return service.countedAgainst(ctx, account, countedDomains)
}

// countedAgainst returns how many of one thing count against the limit of an account: its own,
// and those of the users it created.
func (service *Service) countedAgainst(ctx context.Context, account accounts.Account, what counted) (int, error) {
	perAccount, err := service.counts(ctx, what.perAccount)
	if err != nil {
		return 0, err
	}
	users, err := service.accounts.UsersOf(ctx, account.Username)
	if err != nil {
		return 0, err
	}
	total := perAccount[account.Username]
	for _, user := range users {
		total += perAccount[user.Username]
	}
	return total, nil
}

// checkRoomFor says whether one more of something fits the limits of an account and, for a
// user, of the account that created it. owner need not exist yet: a new account has nothing.
func (service *Service) checkRoomFor(ctx context.Context, owner accounts.Account, what counted) error {
	total, err := service.countedAgainst(ctx, owner, what)
	if err != nil {
		return err
	}
	if isReached(what.limit(owner.Limits), total) {
		return refusedAt(what.field, "This account has as many "+what.noun+" as its limit allows.")
	}
	if owner.Role != accounts.RoleUser {
		return nil
	}
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return err
	}
	totalOfCreator, err := service.countedAgainst(ctx, creator, what)
	if err != nil {
		return err
	}
	if isReached(what.limit(creator.Limits), totalOfCreator) {
		return refusedAt(what.field, "The reseller of this account has as many "+what.noun+" as its limit allows.")
	}
	return nil
}

func isReached(limit accounts.Limit, total int) bool {
	return !limit.Unlimited && int64(total) >= limit.Value
}
