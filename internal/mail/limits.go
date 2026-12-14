package mail

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
)

// This file counts e-mail accounts, forwarders and autoresponders against the limits of the same
// names. An account's are the rows of all its domains, not finished ones included, and once it
// has a domain its own mailbox is one e-mail account more. What a user has also counts against
// the limit of the account that created it, together with that account's own and those of its
// other users. A limit without a number refuses nothing, and neither does lowering one remove
// anything.

// counted is one thing the limits count.
type counted struct {
	// table holds one row per thing, with its domain. It is always a constant of this file.
	table   string
	limitOf func(limits accounts.Limits) accounts.Limit
	// hasOwnMailbox says that every account with a domain has one more without a row.
	hasOwnMailbox bool
	// perDomain is the cap of a domain, whatever its account's limits say.
	perDomain                                int
	limitReached, limitOfCreator, domainFull *accounts.FieldError
}

var mailboxesCounted = counted{
	table:          "mailboxes",
	limitOf:        func(limits accounts.Limits) accounts.Limit { return limits.EmailAccounts },
	hasOwnMailbox:  true,
	perDomain:      mailrules.MaxMailboxesPerDomain,
	limitReached:   &accounts.FieldError{Field: FieldName, Message: "This account has as many e-mail accounts as its limit allows."},
	limitOfCreator: &accounts.FieldError{Field: FieldName, Message: "The reseller of this account has as many e-mail accounts as its limit allows."},
	domainFull:     &accounts.FieldError{Field: FieldName, Message: fmt.Sprintf("A domain has at most %d e-mail accounts.", mailrules.MaxMailboxesPerDomain)},
}

var forwardersCounted = counted{
	table:          "mail_forwarders",
	limitOf:        func(limits accounts.Limits) accounts.Limit { return limits.Forwarders },
	perDomain:      mailrules.MaxForwardersPerDomain,
	limitReached:   &accounts.FieldError{Field: FieldName, Message: "This account has as many forwarders as its limit allows."},
	limitOfCreator: &accounts.FieldError{Field: FieldName, Message: "The reseller of this account has as many forwarders as its limit allows."},
	domainFull:     &accounts.FieldError{Field: FieldName, Message: fmt.Sprintf("A domain has at most %d forwarders.", mailrules.MaxForwardersPerDomain)},
}

var autorespondersCounted = counted{
	table:          "mail_autoresponders",
	limitOf:        func(limits accounts.Limits) accounts.Limit { return limits.Autoresponders },
	perDomain:      mailrules.MaxAutorespondersPerDomain,
	limitReached:   &accounts.FieldError{Field: FieldName, Message: "This account has as many autoresponders as its limit allows."},
	limitOfCreator: &accounts.FieldError{Field: FieldName, Message: "The reseller of this account has as many autoresponders as its limit allows."},
	domainFull:     &accounts.FieldError{Field: FieldName, Message: fmt.Sprintf("A domain has at most %d autoresponders.", mailrules.MaxAutorespondersPerDomain)},
}

// Count is how many of one thing an account has.
type Count struct {
	ofDomains map[string]int
	// ownMailbox is 1 for the e-mail accounts of an account with a domain, else 0.
	ownMailbox int
}

// Whole is how many the account has in all.
func (count Count) Whole() int {
	total := count.ownMailbox
	for _, ofDomain := range count.ofDomains {
		total += ofDomain
	}
	return total
}

// OfDomain is how many one domain of the account shows: its own rows, and the account's own
// mailbox, which every domain lists.
func (count Count) OfDomain(domain string) int {
	return count.ownMailbox + count.ofDomains[domain]
}

// Counts are what the limits count of one account.
type Counts struct {
	Mailboxes      Count
	Forwarders     Count
	Autoresponders Count
}

// CountsOf returns what the limits count of one account.
func (service *Service) CountsOf(ctx context.Context, username string) (Counts, error) {
	var counts Counts
	for _, each := range []struct {
		what  counted
		count *Count
	}{{mailboxesCounted, &counts.Mailboxes}, {forwardersCounted, &counts.Forwarders}, {autorespondersCounted, &counts.Autoresponders}} {
		count, err := service.countOf(ctx, username, each.what)
		if err != nil {
			return Counts{}, err
		}
		*each.count = count
	}
	return counts, nil
}

func (service *Service) countOf(ctx context.Context, username string, what counted) (Count, error) {
	domains, err := service.sites.Of(ctx, username)
	if err != nil {
		return Count{}, err
	}
	_, perDomain, err := service.rowCounts(ctx, what.table)
	if err != nil {
		return Count{}, err
	}
	count := Count{ofDomains: map[string]int{}}
	if what.hasOwnMailbox && len(domains) > 0 {
		count.ownMailbox = 1
	}
	for _, domain := range domains {
		count.ofDomains[domain.Name] = perDomain[domain.Name]
	}
	return count, nil
}

// checkRoomFor says whether one more fits on the domain, within the cap of a domain and the
// limits of its account and, for a user, of the account that created it.
func (service *Service) checkRoomFor(ctx context.Context, owner accounts.Account, domain string, what counted) error {
	perAccount, perDomain, err := service.rowCounts(ctx, what.table)
	if err != nil {
		return err
	}
	if perDomain[domain] >= what.perDomain {
		return what.domainFull
	}
	domainCounts, err := service.sites.Counts(ctx)
	if err != nil {
		return err
	}
	ownOf := func(username string) int {
		if what.hasOwnMailbox && domainCounts[username] > 0 {
			return 1
		}
		return 0
	}
	total, err := service.countedAgainst(ctx, owner, perAccount, ownOf)
	if err != nil {
		return err
	}
	if isReached(what.limitOf(owner.Limits), total) {
		return what.limitReached
	}
	if owner.Role != accounts.RoleUser {
		return nil
	}
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return err
	}
	totalOfCreator, err := service.countedAgainst(ctx, creator, perAccount, ownOf)
	if err != nil {
		return err
	}
	if isReached(what.limitOf(creator.Limits), totalOfCreator) {
		return what.limitOfCreator
	}
	return nil
}

// countedAgainst returns how many count against the limit of an account: its own, and those of
// the users it created, each with what ownOf adds for it.
func (service *Service) countedAgainst(ctx context.Context, account accounts.Account, perAccount map[string]int, ownOf func(username string) int) (int, error) {
	users, err := service.accounts.UsersOf(ctx, account.Username)
	if err != nil {
		return 0, err
	}
	total := ownOf(account.Username) + perAccount[account.Username]
	for _, user := range users {
		total += ownOf(user.Username) + perAccount[user.Username]
	}
	return total, nil
}

// rowCounts returns how many rows of a table each account has in its domains, and each domain.
// An account or a domain without any is not in it.
func (service *Service) rowCounts(ctx context.Context, table string) (perAccount map[string]int, perDomain map[string]int, err error) {
	query := "SELECT domains.username, " + table + ".domain, COUNT(*) FROM " + table +
		" JOIN domains ON domains.name = " + table + ".domain GROUP BY " + table + ".domain"
	rows, err := service.database.QueryContext(ctx, query)
	if err != nil {
		return nil, nil, fmt.Errorf("count the rows of %s: %w", table, err)
	}
	defer rows.Close()

	perAccount, perDomain = map[string]int{}, map[string]int{}
	for rows.Next() {
		var username, domain string
		var count int
		if err := rows.Scan(&username, &domain, &count); err != nil {
			return nil, nil, fmt.Errorf("count the rows of %s: %w", table, err)
		}
		perAccount[username] += count
		perDomain[domain] = count
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("count the rows of %s: %w", table, err)
	}
	return perAccount, perDomain, nil
}

func isReached(limit accounts.Limit, total int) bool {
	return !limit.Unlimited && int64(total) >= limit.Value
}
