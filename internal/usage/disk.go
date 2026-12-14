package usage

import (
	"context"
	"fmt"
	"strings"

	"serverpanel/internal/rootapi"
)

// This file holds the step "Count disk space": for every finished account the root service walks
// its home, and the databases add their bytes. A walk that stopped at one of its bounds gives the
// least the home takes, which is stored marked "at least"; a count that failed otherwise keeps
// the old figure. Either way the other accounts are counted, and the step fails at its end with
// the names of those that were not counted whole.

// countDisk is the step "Count disk space".
func (service *Service) countDisk(ctx context.Context) ([]string, error) {
	all, err := service.accounts.All(ctx)
	if err != nil {
		return nil, err
	}
	var output, notWhole []string
	counted := 0
	for _, account := range all {
		if account.NotFinished {
			continue
		}
		isWhole, err := service.countDiskOf(ctx, account.Username)
		if err != nil {
			output = append(output, "The disk space of "+account.Username+" was not counted: "+err.Error())
			notWhole = append(notWhole, account.Username)
			continue
		}
		counted++
		if !isWhole {
			output = append(output, "The home of "+account.Username+" was too large to walk whole: its figure is the least it takes.")
			notWhole = append(notWhole, account.Username)
		}
	}
	output = append([]string{"Counted the disk space of " + accountsText(counted) + "."}, output...)
	if len(notWhole) > 0 {
		return output, fmt.Errorf("the disk space of %s was not counted whole", strings.Join(notWhole, ", "))
	}
	return output, nil
}

// countDiskOf counts one account and stores its figure. isWhole is false when the walk stopped
// at one of its bounds.
func (service *Service) countDiskOf(ctx context.Context, username string) (isWhole bool, err error) {
	home, err := service.rootService.CountDiskUsage(ctx, rootapi.UserFields{Username: username})
	if err != nil {
		return false, err
	}
	databaseBytes, err := service.reach.DatabaseBytes(ctx, username)
	if err != nil {
		return false, err
	}
	if err := service.storeDisk(ctx, username, home, databaseBytes); err != nil {
		return false, err
	}
	return !home.IsPartial, nil
}

// storeDisk replaces the figure of an account and of its domains' folders.
func (service *Service) storeDisk(ctx context.Context, username string, home rootapi.DiskUsage, databaseBytes int64) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("write the disk space of %s: %w", username, err)
	}
	defer transaction.Rollback()
	const figure = `INSERT INTO disk_usage (username, counted, at_least, home_bytes, mail_bytes, database_bytes)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (username) DO UPDATE SET counted = excluded.counted, at_least = excluded.at_least,
			home_bytes = excluded.home_bytes, mail_bytes = excluded.mail_bytes, database_bytes = excluded.database_bytes`
	_, err = transaction.ExecContext(ctx, figure, username, service.now().Unix(), home.IsPartial, home.HomeBytes, home.MailBytes, databaseBytes)
	if err != nil {
		return fmt.Errorf("write the disk space of %s: %w", username, err)
	}
	if _, err := transaction.ExecContext(ctx, "DELETE FROM disk_usage_domains WHERE username = ?", username); err != nil {
		return fmt.Errorf("write the disk space of the domains of %s: %w", username, err)
	}
	for _, domain := range home.Domains {
		const statement = "INSERT INTO disk_usage_domains (username, domain, bytes) VALUES (?, ?, ?)"
		if _, err := transaction.ExecContext(ctx, statement, username, domain.Domain, domain.Bytes); err != nil {
			return fmt.Errorf("write the disk space of %s: %w", domain.Domain, err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("write the disk space of %s: %w", username, err)
	}
	return nil
}
