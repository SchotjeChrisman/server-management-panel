package ftp

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/filerules"
)

// This file counts FTP accounts. An account's are the one named after it and those of all its
// domains, so a new account has one. What a user has also counts against the limit of the
// account that created it, together with that account's own and those of its other users. A
// limit without a number refuses nothing, and neither does lowering one remove anything: with a
// limit of 0 the account named after the user still works.

// namedAfterTheUser is the one FTP account every account has without a row.
const namedAfterTheUser = 1

var (
	errLimitReached   = &accounts.FieldError{Field: FieldLocal, Message: "This account has as many FTP accounts as its limit allows."}
	errLimitOfCreator = &accounts.FieldError{Field: FieldLocal, Message: "The reseller of this account has as many FTP accounts as its limit allows."}
	errDomainFull     = &accounts.FieldError{Field: FieldLocal, Message: fmt.Sprintf("A domain has at most %d FTP accounts.", filerules.MaxFTPAccountsPerDomain)}
)

// Counts are the FTP accounts of one account.
type Counts struct {
	ofDomains map[string]int
}

// Whole is how many FTP accounts the account has: the one named after it and those of every
// domain.
func (counts Counts) Whole() int {
	total := namedAfterTheUser
	for _, count := range counts.ofDomains {
		total += count
	}
	return total
}

// OfDomain is how many FTP accounts one domain of the account shows: its own and the one named
// after the user, which every domain lists.
func (counts Counts) OfDomain(domain string) int {
	return namedAfterTheUser + counts.ofDomains[domain]
}

// CountsOf returns the FTP accounts of one account.
func (service *Service) CountsOf(ctx context.Context, username string) (Counts, error) {
	domains, err := service.sites.Of(ctx, username)
	if err != nil {
		return Counts{}, err
	}
	_, perDomain, err := service.rowCounts(ctx)
	if err != nil {
		return Counts{}, err
	}
	counts := Counts{ofDomains: map[string]int{}}
	for _, domain := range domains {
		counts.ofDomains[domain.Name] = perDomain[domain.Name]
	}
	return counts, nil
}

// countedAgainst returns how many FTP accounts count against the limit of an account: its own,
// and those of the users it created, each with the one named after it.
func (service *Service) countedAgainst(ctx context.Context, account accounts.Account, perAccount map[string]int) (int, error) {
	users, err := service.accounts.UsersOf(ctx, account.Username)
	if err != nil {
		return 0, err
	}
	total := namedAfterTheUser + perAccount[account.Username]
	for _, user := range users {
		total += namedAfterTheUser + perAccount[user.Username]
	}
	return total, nil
}

// checkRoomFor says whether one more FTP account fits on the domain, within the limits of its
// account and, for a user, of the account that created it.
func (service *Service) checkRoomFor(ctx context.Context, owner accounts.Account, domain string) error {
	perAccount, perDomain, err := service.rowCounts(ctx)
	if err != nil {
		return err
	}
	if perDomain[domain] >= filerules.MaxFTPAccountsPerDomain {
		return errDomainFull
	}
	total, err := service.countedAgainst(ctx, owner, perAccount)
	if err != nil {
		return err
	}
	if isReached(owner.Limits.FTPAccounts, total) {
		return errLimitReached
	}
	if owner.Role != accounts.RoleUser {
		return nil
	}
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return err
	}
	totalOfCreator, err := service.countedAgainst(ctx, creator, perAccount)
	if err != nil {
		return err
	}
	if isReached(creator.Limits.FTPAccounts, totalOfCreator) {
		return errLimitOfCreator
	}
	return nil
}

func isReached(limit accounts.Limit, total int) bool {
	return !limit.Unlimited && int64(total) >= limit.Value
}
