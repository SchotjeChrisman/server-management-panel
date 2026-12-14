package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"serverpanel/internal/plaintext"
)

// A comment goes with its account: nobody but the account's row keeps it alive.
const commentsSchema = `
CREATE TABLE account_comments (
	username TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	comment  TEXT NOT NULL
) STRICT;
`

// FieldComment is the form field of a comment, as FieldError.Field carries it.
const FieldComment = "comment"

// commentRule is what a comment may be: any text of several lines, or none.
var commentRule = plaintext.Rule{MaxLength: 2000, SeveralLines: true}

// Comment returns what is noted down about an account, for whoever may modify that account at
// this level. Nobody else reads it, the account itself included.
func (service *Service) Comment(ctx context.Context, actor Account, level Level, username string) (string, error) {
	target, err := service.target(ctx, actor, level, ActionModify, username)
	if err != nil {
		return "", err
	}
	return service.store.comment(ctx, target.Username)
}

// SetComment handles the Comments form of an account's page. An empty text takes the comment away.
func (service *Service) SetComment(ctx context.Context, actor Account, level Level, username, typed string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	target, err := service.target(ctx, actor, level, ActionModify, username)
	if err != nil {
		return err
	}
	comment, err := commentRule.Check(typed)
	if err != nil {
		return &FieldError{Field: FieldComment, Message: err.Error()}
	}
	return service.store.setComment(ctx, target.Username, comment)
}

func (store *Store) comment(ctx context.Context, username string) (string, error) {
	var comment string
	err := store.database.QueryRowContext(ctx, "SELECT comment FROM account_comments WHERE username = ?", username).Scan(&comment)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the comment on %s: %w", username, err)
	}
	return comment, nil
}

func (store *Store) setComment(ctx context.Context, username, comment string) error {
	const statement = `INSERT INTO account_comments (username, comment) VALUES (?, ?)
		ON CONFLICT (username) DO UPDATE SET comment = excluded.comment`
	if _, err := store.database.ExecContext(ctx, statement, username, comment); err != nil {
		return fmt.Errorf("write the comment on %s: %w", username, err)
	}
	return nil
}
