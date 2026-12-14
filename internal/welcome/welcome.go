// Package welcome holds the welcome messages: the text a new account gets from the account that
// created it. Each creator keeps one text per kind of account it creates and can rewrite it;
// until it does, the default of that kind applies.
//
//	welcome.go   the texts, their defaults and where they are stored
//	words.go     the words between bars and what they become for a new account
package welcome

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/plaintext"
)

// Schema holds the table of this package, for accounts.UpgradeSchema. kind is the role of the
// accounts the text is for.
const Schema = `
CREATE TABLE welcome_messages (
	creator TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	kind    TEXT NOT NULL CHECK (kind IN ('admin', 'reseller', 'user')),
	subject TEXT NOT NULL,
	message TEXT NOT NULL,
	PRIMARY KEY (creator, kind)
) STRICT;
`

// Text is a welcome message: as its creator typed it, or with the words filled in.
type Text struct {
	Subject string
	Message string
}

// Names of form fields, as accounts.FieldError.Field carries them.
const (
	FieldSubject = "subject"
	FieldMessage = "message"
)

var (
	subjectRule = plaintext.Rule{MinLength: 1, MaxLength: 200}
	messageRule = plaintext.Rule{MinLength: 1, MaxLength: 5000, SeveralLines: true}
)

const (
	greeting = "Dear customer,\n\n"
	// details has two %s: what kind of account was created, and the line of its domain.
	details = "Your %s has been created with the following details:\n\n" +
		"Username: |username|\n%s\n" +
		"To sign in, follow this link: |panel|\n"
	domainLine     = "Domain: |domain|\n"
	resellerLimits = "\n" +
		"Bandwidth: |bandwidth| megabytes\n" +
		"Disk space: |quota| megabytes\n" +
		"Domains: |vdomains|\n" +
		"Number of IPs: |ips|\n"
	userLimits = "\n" +
		"Bandwidth: |bandwidth| megabytes\n" +
		"Disk space: |quota| megabytes\n" +
		"E-mail accounts: |nemails|\n"
)

// Default returns the text for new accounts of a role that applies until the creator saves
// its own. An admin has no limits and is created without a domain, so its text names neither.
func Default(role accounts.Role) Text {
	switch role {
	case accounts.RoleAdmin:
		return defaultFor("admin account", "", "")
	case accounts.RoleReseller:
		return defaultFor("reseller account", domainLine, resellerLimits)
	}
	return defaultFor("account", domainLine, userLimits)
}

func defaultFor(account, domain, limits string) Text {
	return Text{
		Subject: "Your " + account + " is now ready for use.",
		Message: greeting + fmt.Sprintf(details, account, domain) + limits,
	}
}

// Store keeps the texts creators saved.
type Store struct {
	database *sql.DB
}

func NewStore(database *sql.DB) *Store {
	return &Store{database: database}
}

// Text returns the text a creator's new accounts of this role get: its own, or the default.
func (store *Store) Text(ctx context.Context, creator string, role accounts.Role) (Text, error) {
	var text Text
	const query = "SELECT subject, message FROM welcome_messages WHERE creator = ? AND kind = ?"
	err := store.database.QueryRowContext(ctx, query, creator, string(role)).Scan(&text.Subject, &text.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return Default(role), nil
	}
	if err != nil {
		return Text{}, fmt.Errorf("read the welcome message of %s: %w", creator, err)
	}
	return text, nil
}

// Save stores the text a creator typed for its new accounts of this role. A text outside the
// text rule is answered with an *accounts.FieldError.
func (store *Store) Save(ctx context.Context, creator string, role accounts.Role, typed Text) error {
	subject, err := subjectRule.Check(typed.Subject)
	if err != nil {
		return &accounts.FieldError{Field: FieldSubject, Message: err.Error()}
	}
	message, err := messageRule.Check(typed.Message)
	if err != nil {
		return &accounts.FieldError{Field: FieldMessage, Message: err.Error()}
	}
	const statement = `INSERT INTO welcome_messages (creator, kind, subject, message) VALUES (?, ?, ?, ?)
		ON CONFLICT (creator, kind) DO UPDATE SET subject = excluded.subject, message = excluded.message`
	if _, err := store.database.ExecContext(ctx, statement, creator, string(role), subject, message); err != nil {
		return fmt.Errorf("write the welcome message of %s: %w", creator, err)
	}
	return nil
}

// Reset removes the text a creator saved, so the default applies again.
func (store *Store) Reset(ctx context.Context, creator string, role accounts.Role) error {
	const statement = "DELETE FROM welcome_messages WHERE creator = ? AND kind = ?"
	if _, err := store.database.ExecContext(ctx, statement, creator, string(role)); err != nil {
		return fmt.Errorf("remove the welcome message of %s: %w", creator, err)
	}
	return nil
}
