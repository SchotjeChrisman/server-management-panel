package lostpassword

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"serverpanel/internal/accounts"
)

// ErrLinkGone means a link does not work: it was never mailed, it ended, it was used, or a newer
// link of the account replaced it.
var ErrLinkGone = errors.New("this link does not work any more")

// AccountOf returns the account a link that still works is for, or ErrLinkGone.
func (service *Service) AccountOf(ctx context.Context, token string) (string, error) {
	var username string
	const query = "SELECT username FROM password_resets WHERE token_hash = ? AND ends > ?"
	err := service.database.QueryRowContext(ctx, query, hashOf(token), service.now().Unix()).Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrLinkGone
	}
	if err != nil {
		return "", fmt.Errorf("read a link of a lost password: %w", err)
	}
	return username, nil
}

// Reset gives the account of a link that still works the new password, and returns the account.
// The link is taken in one statement before the password is set, so of two requests that use one
// link at once only the first gets it; the other finds it gone. When the password is not set, a
// password the rules refuse among it (an *accounts.FieldError), the link is put back and keeps
// working. Once the password is set, every link of the account stops working.
func (service *Service) Reset(ctx context.Context, token string, password accounts.NewPassword) (string, error) {
	username, ends, err := service.takeLink(ctx, token)
	if err != nil {
		return "", err
	}
	if err := service.setPassword(ctx, username, password); err != nil {
		if putBackErr := service.putLinkBack(ctx, token, username, ends); putBackErr != nil {
			return "", errors.Join(err, putBackErr)
		}
		return "", err
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM password_resets WHERE username = ?", username); err != nil {
		return "", fmt.Errorf("remove the links of %s: %w", username, err)
	}
	return username, nil
}

// takeLink removes a link that still works and returns its account and its end, or ErrLinkGone.
func (service *Service) takeLink(ctx context.Context, token string) (username string, ends int64, err error) {
	const take = "DELETE FROM password_resets WHERE token_hash = ? AND ends > ? RETURNING username, ends"
	err = service.database.QueryRowContext(ctx, take, hashOf(token), service.now().Unix()).Scan(&username, &ends)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrLinkGone
	}
	if err != nil {
		return "", 0, fmt.Errorf("take a link of a lost password: %w", err)
	}
	return username, ends, nil
}

// putLinkBack stores a taken link again, unless a newer link of the account was mailed meanwhile:
// only the newest link works.
func (service *Service) putLinkBack(ctx context.Context, token, username string, ends int64) error {
	const putBack = `INSERT INTO password_resets (token_hash, username, ends) SELECT ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM password_resets WHERE username = ?)`
	if _, err := service.database.ExecContext(ctx, putBack, hashOf(token), username, ends, username); err != nil {
		return fmt.Errorf("put back the link of %s: %w", username, err)
	}
	return nil
}
