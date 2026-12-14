package databases

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
)

// This file counts databases against the MySQL databases limit. An account's databases count,
// unfinished ones included. What a user has also counts against the limit of the account that
// created it, together with that account's own and those of its other users. A limit without a
// number refuses nothing, and neither does lowering one remove anything.

var (
	errLimitReached   = &accounts.FieldError{Message: "This account has as many databases as its package allows."}
	errLimitOfCreator = &accounts.FieldError{Message: "The reseller of this account has as many databases as its package allows."}
)

// Count returns how many databases an account has, unfinished ones included.
func (service *Service) Count(ctx context.Context, username string) (int, error) {
	var count int
	if err := service.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM databases WHERE username = ?", username).Scan(&count); err != nil {
		return 0, fmt.Errorf("count the databases of %s: %w", username, err)
	}
	return count, nil
}

// checkWithinLimits says whether one more database fits the limit of the account and, for a
// user, of the account that created it.
func (service *Service) checkWithinLimits(ctx context.Context, owner accounts.Account) error {
	perAccount, err := service.countsPerAccount(ctx)
	if err != nil {
		return err
	}
	total, err := service.countedAgainst(ctx, owner, perAccount)
	if err != nil {
		return err
	}
	if isReached(owner.Limits.MySQLDatabases, total) {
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
	if isReached(creator.Limits.MySQLDatabases, totalOfCreator) {
		return errLimitOfCreator
	}
	return nil
}

// countedAgainst returns how many databases count against the limit of an account: its own, and
// those of the users it created.
func (service *Service) countedAgainst(ctx context.Context, account accounts.Account, perAccount map[string]int) (int, error) {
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

// countsPerAccount returns each username that has databases with how many.
func (service *Service) countsPerAccount(ctx context.Context) (map[string]int, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT username, COUNT(*) FROM databases GROUP BY username")
	if err != nil {
		return nil, fmt.Errorf("count the databases: %w", err)
	}
	defer rows.Close()

	counts := map[string]int{}
	for rows.Next() {
		var username string
		var count int
		if err := rows.Scan(&username, &count); err != nil {
			return nil, fmt.Errorf("count the databases: %w", err)
		}
		counts[username] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count the databases: %w", err)
	}
	return counts, nil
}

func isReached(limit accounts.Limit, total int) bool {
	return !limit.Unlimited && int64(total) >= limit.Value
}
