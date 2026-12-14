package ftp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"serverpanel/internal/filerules"
)

// row is an FTP account of a domain as its row holds it.
type row struct {
	local  string
	access filerules.Access
}

// rowsOf returns the FTP accounts of a domain, by local part.
func (service *Service) rowsOf(ctx context.Context, domain string) ([]row, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT local, access FROM ftp_accounts WHERE domain = ? ORDER BY local", domain)
	if err != nil {
		return nil, fmt.Errorf("read the FTP accounts of %s: %w", domain, err)
	}
	defer rows.Close()

	var found []row
	for rows.Next() {
		var account row
		if err := rows.Scan(&account.local, &account.access); err != nil {
			return nil, fmt.Errorf("read an FTP account of %s: %w", domain, err)
		}
		found = append(found, account)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the FTP accounts of %s: %w", domain, err)
	}
	return found, nil
}

// rowCounts returns how many FTP accounts of their domains each account has, and per domain of
// the account. An account or a domain without any is not in it.
func (service *Service) rowCounts(ctx context.Context) (perAccount map[string]int, perDomain map[string]int, err error) {
	const query = `SELECT domains.username, ftp_accounts.domain, COUNT(*) FROM ftp_accounts
		JOIN domains ON domains.name = ftp_accounts.domain GROUP BY ftp_accounts.domain`
	rows, err := service.database.QueryContext(ctx, query)
	if err != nil {
		return nil, nil, fmt.Errorf("count the FTP accounts: %w", err)
	}
	defer rows.Close()

	perAccount, perDomain = map[string]int{}, map[string]int{}
	for rows.Next() {
		var username, domain string
		var count int
		if err := rows.Scan(&username, &domain, &count); err != nil {
			return nil, nil, fmt.Errorf("count the FTP accounts: %w", err)
		}
		perAccount[username] += count
		perDomain[domain] = count
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("count the FTP accounts: %w", err)
	}
	return perAccount, perDomain, nil
}

func (service *Service) insert(ctx context.Context, domain string, account row) error {
	return service.change(ctx, "INSERT INTO ftp_accounts (domain, local, access) VALUES (?, ?, ?)", domain, account.local, string(account.access))
}

func (service *Service) setAccess(ctx context.Context, domain string, account row) error {
	return service.change(ctx, "UPDATE ftp_accounts SET access = ? WHERE domain = ? AND local = ?", string(account.access), domain, account.local)
}

func (service *Service) remove(ctx context.Context, domain, local string) error {
	return service.change(ctx, "DELETE FROM ftp_accounts WHERE domain = ? AND local = ?", domain, local)
}

// removeRowsOfDomain removes the FTP accounts of a domain.
func (service *Service) removeRowsOfDomain(ctx context.Context, domain string) error {
	return service.change(ctx, "DELETE FROM ftp_accounts WHERE domain = ?", domain)
}

// removeRowsOfAccount removes the FTP accounts and the anonymous FTP of every domain of an
// account.
func (service *Service) removeRowsOfAccount(ctx context.Context, username string) error {
	const ofAccount = "domain IN (SELECT name FROM domains WHERE username = ?)"
	if err := service.change(ctx, "DELETE FROM ftp_accounts WHERE "+ofAccount, username); err != nil {
		return err
	}
	return service.change(ctx, "DELETE FROM anonymous_ftp WHERE "+ofAccount, username)
}

// change runs one statement on the tables. statement is always a constant of this file.
func (service *Service) change(ctx context.Context, statement string, values ...any) error {
	if _, err := service.database.ExecContext(ctx, statement, values...); err != nil {
		return fmt.Errorf("change the FTP accounts: %w", err)
	}
	return nil
}

// anonymousSetting is the anonymous FTP of a domain as its row holds it. A domain without a row
// has it off.
type anonymousSetting struct {
	isOn bool
	// upload counts only while isOn.
	upload bool
}

// anonymousOf returns the anonymous FTP setting of a domain.
func (service *Service) anonymousOf(ctx context.Context, domain string) (anonymousSetting, error) {
	var upload bool
	err := service.database.QueryRowContext(ctx, "SELECT upload FROM anonymous_ftp WHERE domain = ?", domain).Scan(&upload)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return anonymousSetting{}, nil
	case err != nil:
		return anonymousSetting{}, fmt.Errorf("read the anonymous FTP of %s: %w", domain, err)
	}
	return anonymousSetting{isOn: true, upload: upload}, nil
}

// anonymousDomains returns every domain whose anonymous FTP is on, by name, with whether it
// takes uploads.
func (service *Service) anonymousDomains(ctx context.Context) (map[string]bool, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT domain, upload FROM anonymous_ftp")
	if err != nil {
		return nil, fmt.Errorf("read the anonymous FTP of the domains: %w", err)
	}
	defer rows.Close()

	uploadOf := map[string]bool{}
	for rows.Next() {
		var domain string
		var upload bool
		if err := rows.Scan(&domain, &upload); err != nil {
			return nil, fmt.Errorf("read the anonymous FTP of a domain: %w", err)
		}
		uploadOf[domain] = upload
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the anonymous FTP of the domains: %w", err)
	}
	return uploadOf, nil
}

// setAnonymous stores the anonymous FTP setting of a domain.
func (service *Service) setAnonymous(ctx context.Context, domain string, setting anonymousSetting) error {
	if !setting.isOn {
		return service.change(ctx, "DELETE FROM anonymous_ftp WHERE domain = ?", domain)
	}
	return service.change(ctx, "INSERT INTO anonymous_ftp (domain, upload) VALUES (?1, ?2) ON CONFLICT (domain) DO UPDATE SET upload = ?2", domain, setting.upload)
}
