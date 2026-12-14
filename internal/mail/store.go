package mail

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// mailboxRow is a mailbox of a domain as its row holds it.
type mailboxRow struct {
	name   string
	sizeMB int
	// isNotFinished is set from the moment the row is written until its password is set, and from
	// the start of its delete until its folder is gone. Such a mailbox can only be deleted.
	isNotFinished bool
	// created is when the row was written, in Unix seconds.
	created int64
	// lastSignIn is when Dovecot last logged its sign-in, in Unix seconds; 0: never.
	lastSignIn int64
}

type forwarderRow struct {
	name        string
	destination string
}

type autoresponderRow struct {
	name string
	text string
	// cc is empty for none.
	cc string
}

type vacationRow struct {
	name       string
	text       string
	start, end int64
}

type blockRow struct {
	number int64
	kind   string
	value  string
}

// The catch-all kinds as mail_domains holds them and the form of Catch-all e-mail posts them.
const (
	CatchAllFail    = "fail"
	CatchAllIgnore  = "ignore"
	CatchAllAddress = "address"
)

// domainSettings is a domain's row of mail_domains. A domain without one has the catch-all on
// "Fail" and the adult filter off.
type domainSettings struct {
	catchAllKind    string
	catchAllAddress string
	isAdultFiltered bool
}

func (service *Service) mailboxesOf(ctx context.Context, domain string) ([]mailboxRow, error) {
	return read(ctx, service.database, func(rows *sql.Rows) (mailboxRow, error) {
		var mailbox mailboxRow
		err := rows.Scan(&mailbox.name, &mailbox.sizeMB, &mailbox.isNotFinished, &mailbox.created, &mailbox.lastSignIn)
		return mailbox, err
	}, "SELECT name, size_mb, not_finished, created, last_sign_in FROM mailboxes WHERE domain = ? ORDER BY name", domain)
}

func (service *Service) forwardersOf(ctx context.Context, domain string) ([]forwarderRow, error) {
	return read(ctx, service.database, func(rows *sql.Rows) (forwarderRow, error) {
		var forwarder forwarderRow
		err := rows.Scan(&forwarder.name, &forwarder.destination)
		return forwarder, err
	}, "SELECT name, destination FROM mail_forwarders WHERE domain = ? ORDER BY name", domain)
}

func (service *Service) autorespondersOf(ctx context.Context, domain string) ([]autoresponderRow, error) {
	return read(ctx, service.database, func(rows *sql.Rows) (autoresponderRow, error) {
		var autoresponder autoresponderRow
		err := rows.Scan(&autoresponder.name, &autoresponder.text, &autoresponder.cc)
		return autoresponder, err
	}, "SELECT name, text, cc FROM mail_autoresponders WHERE domain = ? ORDER BY name", domain)
}

func (service *Service) vacationsOf(ctx context.Context, domain string) ([]vacationRow, error) {
	return read(ctx, service.database, func(rows *sql.Rows) (vacationRow, error) {
		var vacation vacationRow
		err := rows.Scan(&vacation.name, &vacation.text, &vacation.start, &vacation.end)
		return vacation, err
	}, "SELECT name, text, start, end FROM mail_vacations WHERE domain = ? ORDER BY name", domain)
}

func (service *Service) blocksOf(ctx context.Context, domain string) ([]blockRow, error) {
	return read(ctx, service.database, func(rows *sql.Rows) (blockRow, error) {
		var block blockRow
		err := rows.Scan(&block.number, &block.kind, &block.value)
		return block, err
	}, "SELECT number, kind, value FROM mail_blocks WHERE domain = ? ORDER BY number", domain)
}

func (service *Service) settingsOf(ctx context.Context, domain string) (domainSettings, error) {
	var stored domainSettings
	const query = "SELECT catch_all_kind, catch_all_address, adult FROM mail_domains WHERE domain = ?"
	err := service.database.QueryRowContext(ctx, query, domain).Scan(&stored.catchAllKind, &stored.catchAllAddress, &stored.isAdultFiltered)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return domainSettings{catchAllKind: CatchAllFail}, nil
	case err != nil:
		return domainSettings{}, fmt.Errorf("read the mail settings of %s: %w", domain, err)
	}
	return stored, nil
}

// read runs a query and scans each row it returns.
func read[T any](ctx context.Context, database *sql.DB, scan func(rows *sql.Rows) (T, error), query string, values ...any) ([]T, error) {
	rows, err := database.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, fmt.Errorf("read the mail rows: %w", err)
	}
	defer rows.Close()

	var found []T
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("read a mail row: %w", err)
		}
		found = append(found, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the mail rows: %w", err)
	}
	return found, nil
}

// statement is one change of the rows. Its text is always a constant of this file.
type statement struct {
	text   string
	values []any
}

func insertMailbox(domain string, mailbox mailboxRow) statement {
	return statement{"INSERT INTO mailboxes (domain, name, size_mb, not_finished, created) VALUES (?, ?, ?, ?, ?)",
		[]any{domain, mailbox.name, mailbox.sizeMB, mailbox.isNotFinished, mailbox.created}}
}

func markMailboxFinished(domain, name string) statement {
	return statement{"UPDATE mailboxes SET not_finished = 0 WHERE domain = ? AND name = ?", []any{domain, name}}
}

func markMailboxNotFinished(domain, name string) statement {
	return statement{"UPDATE mailboxes SET not_finished = 1 WHERE domain = ? AND name = ?", []any{domain, name}}
}

func markMailboxesOfDomainNotFinished(domain string) statement {
	return statement{"UPDATE mailboxes SET not_finished = 1 WHERE domain = ?", []any{domain}}
}

func setMailboxSize(domain, name string, sizeMB int) statement {
	return statement{"UPDATE mailboxes SET size_mb = ? WHERE domain = ? AND name = ?", []any{sizeMB, domain, name}}
}

func deleteMailbox(domain, name string) statement {
	return statement{"DELETE FROM mailboxes WHERE domain = ? AND name = ?", []any{domain, name}}
}

func insertVacation(domain string, vacation vacationRow) statement {
	return statement{"INSERT INTO mail_vacations (domain, name, text, start, end) VALUES (?, ?, ?, ?, ?)",
		[]any{domain, vacation.name, vacation.text, vacation.start, vacation.end}}
}

func setVacation(domain string, vacation vacationRow) statement {
	return statement{"UPDATE mail_vacations SET text = ?, start = ?, end = ? WHERE domain = ? AND name = ?",
		[]any{vacation.text, vacation.start, vacation.end, domain, vacation.name}}
}

func deleteVacation(domain, name string) statement {
	return statement{"DELETE FROM mail_vacations WHERE domain = ? AND name = ?", []any{domain, name}}
}

func insertForwarder(domain string, forwarder forwarderRow) statement {
	return statement{"INSERT INTO mail_forwarders (domain, name, destination) VALUES (?, ?, ?)",
		[]any{domain, forwarder.name, forwarder.destination}}
}

func setForwarder(domain string, forwarder forwarderRow) statement {
	return statement{"UPDATE mail_forwarders SET destination = ? WHERE domain = ? AND name = ?",
		[]any{forwarder.destination, domain, forwarder.name}}
}

func deleteForwarder(domain, name string) statement {
	return statement{"DELETE FROM mail_forwarders WHERE domain = ? AND name = ?", []any{domain, name}}
}

func insertAutoresponder(domain string, autoresponder autoresponderRow) statement {
	return statement{"INSERT INTO mail_autoresponders (domain, name, text, cc) VALUES (?, ?, ?, ?)",
		[]any{domain, autoresponder.name, autoresponder.text, autoresponder.cc}}
}

func setAutoresponder(domain string, autoresponder autoresponderRow) statement {
	return statement{"UPDATE mail_autoresponders SET text = ?, cc = ? WHERE domain = ? AND name = ?",
		[]any{autoresponder.text, autoresponder.cc, domain, autoresponder.name}}
}

func deleteAutoresponder(domain, name string) statement {
	return statement{"DELETE FROM mail_autoresponders WHERE domain = ? AND name = ?", []any{domain, name}}
}

// storeSettings writes a domain's row of mail_domains, whether it has one already or not.
func storeSettings(domain string, stored domainSettings) statement {
	return statement{`INSERT INTO mail_domains (domain, catch_all_kind, catch_all_address, adult) VALUES (?, ?, ?, ?)
		ON CONFLICT (domain) DO UPDATE SET catch_all_kind = excluded.catch_all_kind,
			catch_all_address = excluded.catch_all_address, adult = excluded.adult`,
		[]any{domain, stored.catchAllKind, stored.catchAllAddress, stored.isAdultFiltered}}
}

// insertBlock writes a new block, which gets the next number.
func insertBlock(domain string, block blockRow) statement {
	return statement{"INSERT INTO mail_blocks (domain, kind, value) VALUES (?, ?, ?)", []any{domain, block.kind, block.value}}
}

// putBlockBack writes a deleted block again under the number it had.
func putBlockBack(domain string, block blockRow) statement {
	return statement{"INSERT INTO mail_blocks (number, domain, kind, value) VALUES (?, ?, ?, ?)",
		[]any{block.number, domain, block.kind, block.value}}
}

func deleteBlock(domain string, number int64) statement {
	return statement{"DELETE FROM mail_blocks WHERE domain = ? AND number = ?", []any{domain, number}}
}

// deleteBlockOf deletes a block by what it blocks, which no other block of the domain blocks.
func deleteBlockOf(domain string, block blockRow) statement {
	return statement{"DELETE FROM mail_blocks WHERE domain = ? AND kind = ? AND value = ?", []any{domain, block.kind, block.value}}
}

// change runs the statements in one transaction: all of them are written, or none.
func (service *Service) change(ctx context.Context, statements ...statement) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("change the mail rows: %w", err)
	}
	defer transaction.Rollback()
	for _, each := range statements {
		if _, err := transaction.ExecContext(ctx, each.text, each.values...); err != nil {
			return fmt.Errorf("change the mail rows: %w", err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("change the mail rows: %w", err)
	}
	return nil
}
