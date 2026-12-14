package usage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
)

// This file holds the figures the pages show. An account's bandwidth is the sum of its rows of
// the running month, its disk space its last counted figure, home and databases together; an
// account not counted yet has 0. A reseller's figure is its own plus that of the users it
// created, and the server's total the sum of every account's own.

// Figure is a number of bytes. IsAtLeast says that a walk stopped at one of its bounds, so the
// figure is the least the home takes.
type Figure struct {
	Bytes     int64
	IsAtLeast bool
}

// Text is the figure as the pages write it: "38 GB", or "at least 38 GB".
func (figure Figure) Text() string {
	if figure.IsAtLeast {
		return "at least " + carerules.SizeText(figure.Bytes)
	}
	return carerules.SizeText(figure.Bytes)
}

// OfLimitText is the figure with the limit in megabytes it counts against, "18.4 GB of 50 GB",
// or the figure alone when the limit is unlimited.
func (figure Figure) OfLimitText(limit accounts.Limit) string {
	if limit.Unlimited {
		return figure.Text()
	}
	return figure.Text() + " of " + carerules.SizeText(limit.Value*carerules.BytesPerMegabyte)
}

func (figure Figure) plus(other Figure) Figure {
	return Figure{Bytes: figure.Bytes + other.Bytes, IsAtLeast: figure.IsAtLeast || other.IsAtLeast}
}

// Usage is the bandwidth of the running month and the disk space of an account or a domain.
type Usage struct {
	Bandwidth Figure
	Disk      Figure
}

func (usage Usage) plus(other Usage) Usage {
	return Usage{Bandwidth: usage.Bandwidth.plus(other.Bandwidth), Disk: usage.Disk.plus(other.Disk)}
}

// Figures are the usage of every account, read at one moment.
type Figures struct {
	own   map[string]Usage
	shown map[string]Usage
	// suspendedForBandwidth are the accounts the count suspended for their bandwidth that no
	// person let in since.
	suspendedForBandwidth map[string]bool
}

// Of is the usage of an account as the pages show it: a reseller's with that of its users.
func (figures Figures) Of(username string) Usage {
	return figures.shown[username]
}

// IsSuspendedForBandwidth says whether the count suspended the account for its bandwidth and no
// person let it in since, which the lists show as "Suspended (bandwidth)".
func (figures Figures) IsSuspendedForBandwidth(username string) bool {
	return figures.suspendedForBandwidth[username]
}

// Total is the usage of the whole server.
func (figures Figures) Total() Usage {
	var total Usage
	for _, usage := range figures.own {
		total = total.plus(usage)
	}
	return total
}

// Figures reads the usage of every account in the running month.
func (service *Service) Figures(ctx context.Context) (Figures, error) {
	return service.figuresOfMonth(ctx, startOfMonth(service.now()))
}

// FiguresOfLastMonth reads the usage of every account with the bandwidth of the month before the
// running one.
func (service *Service) FiguresOfLastMonth(ctx context.Context) (Figures, error) {
	return service.figuresOfMonth(ctx, startOfMonth(service.now()).AddDate(0, -1, 0))
}

// figuresOfMonth reads the usage of every account, the bandwidth being that of the month that
// begins on the day first.
func (service *Service) figuresOfMonth(ctx context.Context, first time.Time) (Figures, error) {
	own := map[string]Usage{}
	start, end := monthDays(first)
	err := service.eachRow(ctx, func(rows *sql.Rows) error {
		var username string
		var bytes int64
		if err := rows.Scan(&username, &bytes); err != nil {
			return err
		}
		usage := own[username]
		usage.Bandwidth.Bytes = bytes
		own[username] = usage
		return nil
	}, "SELECT username, SUM(bytes) FROM bandwidth_days WHERE day >= ? AND day < ? GROUP BY username", start, end)
	if err != nil {
		return Figures{}, fmt.Errorf("read the bandwidth of the accounts: %w", err)
	}
	err = service.eachRow(ctx, func(rows *sql.Rows) error {
		var username string
		var disk Figure
		if err := rows.Scan(&username, &disk.Bytes, &disk.IsAtLeast); err != nil {
			return err
		}
		usage := own[username]
		usage.Disk = disk
		own[username] = usage
		return nil
	}, "SELECT username, home_bytes + database_bytes, at_least FROM disk_usage")
	if err != nil {
		return Figures{}, fmt.Errorf("read the disk space of the accounts: %w", err)
	}
	suspended := map[string]bool{}
	err = service.eachRow(ctx, func(rows *sql.Rows) error {
		var username string
		if err := rows.Scan(&username); err != nil {
			return err
		}
		suspended[username] = true
		return nil
	}, "SELECT username FROM bandwidth_suspensions WHERE lifted = 0")
	if err != nil {
		return Figures{}, fmt.Errorf("read the suspensions for bandwidth: %w", err)
	}
	all, err := service.accounts.All(ctx)
	if err != nil {
		return Figures{}, err
	}
	return Figures{own: own, shown: withUsers(own, all), suspendedForBandwidth: suspended}, nil
}

// withUsers returns the figures as the pages show them: each reseller's with those of the users
// it created added.
func withUsers(own map[string]Usage, all []accounts.Account) map[string]Usage {
	isReseller := map[string]bool{}
	for _, account := range all {
		if account.Role == accounts.RoleReseller {
			isReseller[account.Username] = true
		}
	}
	shown := map[string]Usage{}
	for _, account := range all {
		shown[account.Username] = shown[account.Username].plus(own[account.Username])
		if account.Role == accounts.RoleUser && isReseller[account.Creator] {
			shown[account.Creator] = shown[account.Creator].plus(own[account.Username])
		}
	}
	return shown
}

// DomainFigures reads the usage of each domain of an account: the bandwidth its rows of the
// running month hold, and the disk space its folder took at the last count.
func (service *Service) DomainFigures(ctx context.Context, username string) (map[string]Usage, error) {
	figures := map[string]Usage{}
	start, end := monthDays(startOfMonth(service.now()))
	err := service.eachRow(ctx, func(rows *sql.Rows) error {
		var domain string
		var bytes int64
		if err := rows.Scan(&domain, &bytes); err != nil {
			return err
		}
		usage := figures[domain]
		usage.Bandwidth.Bytes = bytes
		figures[domain] = usage
		return nil
	}, "SELECT domain, SUM(bytes) FROM bandwidth_days WHERE username = ? AND domain <> '' AND day >= ? AND day < ? GROUP BY domain", username, start, end)
	if err != nil {
		return nil, fmt.Errorf("read the bandwidth of the domains of %s: %w", username, err)
	}
	err = service.eachRow(ctx, func(rows *sql.Rows) error {
		var domain string
		var disk Figure
		if err := rows.Scan(&domain, &disk.Bytes, &disk.IsAtLeast); err != nil {
			return err
		}
		usage := figures[domain]
		usage.Disk = disk
		figures[domain] = usage
		return nil
	}, `SELECT disk_usage_domains.domain, disk_usage_domains.bytes, disk_usage.at_least FROM disk_usage_domains
		JOIN disk_usage ON disk_usage.username = disk_usage_domains.username WHERE disk_usage_domains.username = ?`, username)
	if err != nil {
		return nil, fmt.Errorf("read the disk space of the domains of %s: %w", username, err)
	}
	return figures, nil
}

// AccountDisk is the disk space of an account at its last count: its home, the mail inside that
// home, and its databases.
type AccountDisk struct {
	Username  string
	Home      Figure
	MailBytes int64
	Databases int64
}

// Files is the home less its mail.
func (disk AccountDisk) Files() Figure {
	return Figure{Bytes: disk.Home.Bytes - disk.MailBytes, IsAtLeast: disk.Home.IsAtLeast}
}

// Total is the home and the databases together, the figure the disk space limit counts.
func (disk AccountDisk) Total() Figure {
	return Figure{Bytes: disk.Home.Bytes + disk.Databases, IsAtLeast: disk.Home.IsAtLeast}
}

// LargestDisks reads the disk space of the count accounts with the highest total, the highest
// first.
func (service *Service) LargestDisks(ctx context.Context, count int) ([]AccountDisk, error) {
	var largest []AccountDisk
	err := service.eachRow(ctx, func(rows *sql.Rows) error {
		var disk AccountDisk
		if err := rows.Scan(&disk.Username, &disk.Home.Bytes, &disk.Home.IsAtLeast, &disk.MailBytes, &disk.Databases); err != nil {
			return err
		}
		largest = append(largest, disk)
		return nil
	}, `SELECT username, home_bytes, at_least, mail_bytes, database_bytes FROM disk_usage
		ORDER BY home_bytes + database_bytes DESC, username LIMIT ?`, count)
	if err != nil {
		return nil, fmt.Errorf("read the largest disk space of the accounts: %w", err)
	}
	return largest, nil
}

// monthDays returns the first day of the month that begins on the day first and that of the
// next, as the tables write them.
func monthDays(first time.Time) (start, end string) {
	return dayKey(first), dayKey(first.AddDate(0, 1, 0))
}

// eachRow runs a query and hands each row to scan.
func (service *Service) eachRow(ctx context.Context, scan func(rows *sql.Rows) error, query string, values ...any) error {
	rows, err := service.database.QueryContext(ctx, query, values...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
