package sites

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// This file reads and writes the rows that hang on a domain: its subdomains, pointers,
// redirects, mime types, handlers, protected folders and PHP settings. A change of them is a list of
// statements, written together or not at all, so that a change the server does not take can be
// put back whole.

// statement is one statement on the tables of this package with its values. Its text is
// always a constant of this file.
type statement struct {
	text   string
	values []any
}

// writeAll runs the statements of one change together: all of them or none.
func (service *Service) writeAll(ctx context.Context, statements []statement) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("change the rows of a domain: %w", err)
	}
	// Does nothing once the transaction is committed.
	defer transaction.Rollback()
	for _, statement := range statements {
		if _, err := transaction.ExecContext(ctx, statement.text, statement.values...); err != nil {
			return fmt.Errorf("change the rows of a domain: %w", err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("change the rows of a domain: %w", err)
	}
	return nil
}

// read runs a query of this file and returns what scan makes of each row.
func read[T any](ctx context.Context, database *sql.DB, scan func(rows *sql.Rows) (T, error), query string, values ...any) ([]T, error) {
	rows, err := database.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, fmt.Errorf("read the rows of a domain: %w", err)
	}
	defer rows.Close()

	var items []T
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("read a row of a domain: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the rows of a domain: %w", err)
	}
	return items, nil
}

func scanText(rows *sql.Rows) (string, error) {
	var text string
	err := rows.Scan(&text)
	return text, err
}

// nameOfDomain is a name that hangs on a domain: a pointer, or the label of a subdomain.
type nameOfDomain struct {
	domain string
	name   string
}

func scanNameOfDomain(rows *sql.Rows) (nameOfDomain, error) {
	var row nameOfDomain
	err := rows.Scan(&row.domain, &row.name)
	return row, err
}

// namesByDomain reads the names of a query that gives a domain and a name in each row.
func (service *Service) namesByDomain(ctx context.Context, query string) (map[string][]string, error) {
	rows, err := read(ctx, service.database, scanNameOfDomain, query)
	if err != nil {
		return nil, err
	}
	names := map[string][]string{}
	for _, row := range rows {
		names[row.domain] = append(names[row.domain], row.name)
	}
	return names, nil
}

// counts reads a query that gives a name and a number in each row.
func (service *Service) counts(ctx context.Context, query string, values ...any) (map[string]int, error) {
	type count struct {
		name   string
		number int
	}
	scan := func(rows *sql.Rows) (count, error) {
		var row count
		err := rows.Scan(&row.name, &row.number)
		return row, err
	}
	rows, err := read(ctx, service.database, scan, query, values...)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.name] = row.number
	}
	return counts, nil
}

func insertSubdomain(domain, label string) statement {
	return statement{"INSERT INTO subdomains (domain, label) VALUES (?, ?)", []any{domain, label}}
}

func deleteSubdomain(domain, label string) statement {
	return statement{"DELETE FROM subdomains WHERE domain = ? AND label = ?", []any{domain, label}}
}

func scanPointer(rows *sql.Rows) (Pointer, error) {
	var pointer Pointer
	err := rows.Scan(&pointer.Name, &pointer.Alias)
	return pointer, err
}

func insertPointer(domain string, pointer Pointer) statement {
	return statement{"INSERT INTO pointers (name, domain, alias) VALUES (?, ?, ?)", []any{pointer.Name, domain, pointer.Alias}}
}

func deletePointer(domain, name string) statement {
	return statement{"DELETE FROM pointers WHERE domain = ? AND name = ?", []any{domain, name}}
}

func scanRedirect(rows *sql.Rows) (Redirect, error) {
	var redirect Redirect
	err := rows.Scan(&redirect.Path, &redirect.Destination, &redirect.Code)
	return redirect, err
}

func insertRedirect(domain string, redirect Redirect) statement {
	const text = "INSERT INTO redirects (domain, path, destination, code) VALUES (?, ?, ?, ?)"
	return statement{text, []any{domain, redirect.Path, redirect.Destination, redirect.Code}}
}

func deleteRedirect(domain, path string) statement {
	return statement{"DELETE FROM redirects WHERE domain = ? AND path = ?", []any{domain, path}}
}

func setHTTPSRedirect(domain string, code int) statement {
	return statement{"UPDATE domains SET https_redirect = ? WHERE name = ?", []any{code, domain}}
}

// extensionSeparator stands between the extensions of a row as they are stored and shown. No
// extension holds one.
const extensionSeparator = " "

func scanMimeType(rows *sql.Rows) (MimeType, error) {
	var mimeType MimeType
	var extensions string
	err := rows.Scan(&mimeType.Type, &extensions)
	mimeType.Extensions = strings.Split(extensions, extensionSeparator)
	return mimeType, err
}

func insertMimeType(domain string, mimeType MimeType) statement {
	const text = "INSERT INTO mime_types (domain, type, extensions) VALUES (?, ?, ?)"
	return statement{text, []any{domain, mimeType.Type, strings.Join(mimeType.Extensions, extensionSeparator)}}
}

func deleteMimeType(domain, mimeType string) statement {
	return statement{"DELETE FROM mime_types WHERE domain = ? AND type = ?", []any{domain, mimeType}}
}

func scanHandler(rows *sql.Rows) (Handler, error) {
	var handler Handler
	var extensions string
	err := rows.Scan(&handler.Handler, &extensions)
	handler.Extensions = strings.Split(extensions, extensionSeparator)
	return handler, err
}

func insertHandler(domain string, handler Handler) statement {
	const text = "INSERT INTO handlers (domain, handler, extensions) VALUES (?, ?, ?)"
	return statement{text, []any{domain, handler.Handler, strings.Join(handler.Extensions, extensionSeparator)}}
}

func deleteHandler(domain, handler string) statement {
	return statement{"DELETE FROM handlers WHERE domain = ? AND handler = ?", []any{domain, handler}}
}

// folderWithUser is one row of the list of protected folders with their users.
type folderWithUser struct {
	folder ProtectedFolder
	// user is one user of the folder; not valid: the folder has none.
	user sql.NullString
}

func scanFolderWithUser(rows *sql.Rows) (folderWithUser, error) {
	var row folderWithUser
	err := rows.Scan(&row.folder.Number, &row.folder.Path, &row.folder.Prompt, &row.user)
	return row, err
}

// insertProtectedFolder writes a folder that was not protected before. It gets the next number,
// one that no folder had before it.
func insertProtectedFolder(domain, path, prompt string) statement {
	const text = "INSERT INTO protected_directories (domain, path, prompt) VALUES (?, ?, ?)"
	return statement{text, []any{domain, path, prompt}}
}

// restoreProtectedFolder writes a folder back under the number it had, which its password file
// is named by.
func restoreProtectedFolder(domain string, folder ProtectedFolder) statement {
	const text = "INSERT INTO protected_directories (number, domain, path, prompt) VALUES (?, ?, ?, ?)"
	return statement{text, []any{folder.Number, domain, folder.Path, folder.Prompt}}
}

func setPrompt(number int, prompt string) statement {
	return statement{"UPDATE protected_directories SET prompt = ? WHERE number = ?", []any{prompt, number}}
}

// deleteProtectedFolder removes a folder's row, and its users with it.
func deleteProtectedFolder(domain, path string) statement {
	return statement{"DELETE FROM protected_directories WHERE domain = ? AND path = ?", []any{domain, path}}
}

// insertDirectoryUser lists a user of a folder; one that is listed already stays as it is.
func insertDirectoryUser(number int, name string) statement {
	return statement{"INSERT OR IGNORE INTO directory_users (number, name) VALUES (?, ?)", []any{number, name}}
}

func deleteDirectoryUser(number int, name string) statement {
	return statement{"DELETE FROM directory_users WHERE number = ? AND name = ?", []any{number, name}}
}

func scanExtraSetting(rows *sql.Rows) (ExtraSetting, error) {
	var setting ExtraSetting
	err := rows.Scan(&setting.Name, &setting.Value)
	return setting, err
}

// phpStatements gives a domain these PHP settings in its row and these extra php.ini lines in
// the place of the ones it has.
func phpStatements(domain string, php PHPSettings, extra []ExtraSetting) []statement {
	const settingsText = "UPDATE domains SET memory_mb = ?, upload_mb = ?, run_seconds = ?, opcache = ?, show_errors = ? WHERE name = ?"
	statements := []statement{
		{settingsText, []any{php.MemoryMB, php.UploadMB, php.RunSeconds, php.OPcache, php.ShowErrors, domain}},
		{"DELETE FROM php_extra WHERE domain = ?", []any{domain}},
	}
	for _, setting := range extra {
		statements = append(statements, statement{"INSERT INTO php_extra (domain, name, value) VALUES (?, ?, ?)", []any{domain, setting.Name, setting.Value}})
	}
	return statements
}
