package accounts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// What an account chose about the panel's looks. An account without a row has chosen nothing.
const preferencesSchema = `
CREATE TABLE preferences (
	username        TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	dark_appearance INTEGER NOT NULL
) STRICT;
`

// PrefersDark says whether the actor chose the dark appearance. The panel is light until then.
func (service *Service) PrefersDark(ctx context.Context, actor Account) (bool, error) {
	return service.store.prefersDark(ctx, actor.Username)
}

// SetAppearance sets the actor's own appearance: dark, or light.
func (service *Service) SetAppearance(ctx context.Context, actor Account, isDark bool) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	return service.store.setAppearance(ctx, actor.Username, isDark)
}

func (store *Store) prefersDark(ctx context.Context, username string) (bool, error) {
	var prefersDark bool
	const query = "SELECT dark_appearance FROM preferences WHERE username = ?"
	err := store.database.QueryRowContext(ctx, query, username).Scan(&prefersDark)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the appearance of %s: %w", username, err)
	}
	return prefersDark, nil
}

func (store *Store) setAppearance(ctx context.Context, username string, isDark bool) error {
	const statement = `INSERT INTO preferences (username, dark_appearance) VALUES (?, ?)
		ON CONFLICT (username) DO UPDATE SET dark_appearance = excluded.dark_appearance`
	if _, err := store.database.ExecContext(ctx, statement, username, isDark); err != nil {
		return fmt.Errorf("write the appearance of %s: %w", username, err)
	}
	return nil
}
