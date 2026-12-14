package sites

import (
	"context"
	"database/sql"
	"fmt"
)

const domainColumns = "name, username, suspended, not_finished, memory_mb, upload_mb, run_seconds, opcache, show_errors, certificate, https_redirect"

// domainsWhere is the one place that reads domain rows, by name. condition is always a constant
// of this package.
func domainsWhere(ctx context.Context, database *sql.DB, condition string, values ...any) ([]Domain, error) {
	rows, err := database.QueryContext(ctx, "SELECT "+domainColumns+" FROM domains WHERE "+condition+" ORDER BY name", values...)
	if err != nil {
		return nil, fmt.Errorf("read the domains: %w", err)
	}
	defer rows.Close()

	var domains []Domain
	for rows.Next() {
		var domain Domain
		err := rows.Scan(&domain.Name, &domain.Username, &domain.Suspended, &domain.NotFinished,
			&domain.PHP.MemoryMB, &domain.PHP.UploadMB, &domain.PHP.RunSeconds, &domain.PHP.OPcache, &domain.PHP.ShowErrors, &domain.Certificate, &domain.HTTPSRedirect)
		if err != nil {
			return nil, fmt.Errorf("read a domain: %w", err)
		}
		domains = append(domains, domain)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the domains: %w", err)
	}
	return domains, nil
}

// All lists every domain of the server by name, unfinished ones included.
func (service *Service) All(ctx context.Context) ([]Domain, error) {
	return domainsWhere(ctx, service.database, "1")
}

func (service *Service) insert(ctx context.Context, domain Domain) error {
	const statement = "INSERT INTO domains (" + domainColumns + ") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"
	_, err := service.database.ExecContext(ctx, statement, domain.Name, domain.Username, domain.Suspended, domain.NotFinished,
		domain.PHP.MemoryMB, domain.PHP.UploadMB, domain.PHP.RunSeconds, domain.PHP.OPcache, domain.PHP.ShowErrors, domain.Certificate, domain.HTTPSRedirect)
	if err != nil {
		return fmt.Errorf("write the domain %s: %w", domain.Name, err)
	}
	return nil
}

func (service *Service) setSuspended(ctx context.Context, name string, isSuspended bool) error {
	return service.change(ctx, "UPDATE domains SET suspended = ? WHERE name = ?", isSuspended, name)
}

func (service *Service) setCertificate(ctx context.Context, name, certificate string) error {
	return service.change(ctx, "UPDATE domains SET certificate = ? WHERE name = ?", certificate, name)
}

// httpsRedirectOf reads the code of a domain's redirect to https as its row stands now, which a
// change of Site redirection may just have written.
func (service *Service) httpsRedirectOf(ctx context.Context, name string) (int, error) {
	var code int
	err := service.database.QueryRowContext(ctx, "SELECT https_redirect FROM domains WHERE name = ?", name).Scan(&code)
	if err != nil {
		return 0, fmt.Errorf("read the redirect to https of %s: %w", name, err)
	}
	return code, nil
}

func (service *Service) setNotFinished(ctx context.Context, name string, isNotFinished bool) error {
	return service.change(ctx, "UPDATE domains SET not_finished = ? WHERE name = ?", isNotFinished, name)
}

func (service *Service) remove(ctx context.Context, name string) error {
	return service.change(ctx, "DELETE FROM domains WHERE name = ?", name)
}

func (service *Service) removeAllOf(ctx context.Context, username string) error {
	return service.change(ctx, "DELETE FROM domains WHERE username = ?", username)
}

// change runs one statement on the table. statement is always a constant of this file.
func (service *Service) change(ctx context.Context, statement string, values ...any) error {
	if _, err := service.database.ExecContext(ctx, statement, values...); err != nil {
		return fmt.Errorf("change the domains: %w", err)
	}
	return nil
}
