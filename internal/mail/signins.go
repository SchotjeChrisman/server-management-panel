package mail

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/mailrules"
)

// This file holds the mailboxes' last sign-ins, which Dovecot logged and E-mail accounts (113)
// shows, and whether a name is a mailbox of this server.

// SignInSchema is the step of milestone 11, for accounts.UpgradeSchemaTo after Schema ran: the
// moment of a mailbox's last sign-in, in seconds since 1970, 0 for never. The account's own
// mailbox has no row in mailboxes, so its moment is kept beside the account.
const SignInSchema = `
ALTER TABLE mailboxes ADD COLUMN last_sign_in INTEGER NOT NULL DEFAULT 0;
CREATE TABLE main_mailbox_sign_ins (
	username     TEXT    PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	last_sign_in INTEGER NOT NULL
) STRICT, WITHOUT ROWID;
`

// MailboxSignIn is a mailbox's newest sign-in that succeeded: the name it signed in with and when.
type MailboxSignIn struct {
	Name   string
	Moment time.Time
}

// NoteSignIns writes each sign-in's moment to its mailbox, when it is later than the one there.
// A name that is no mailbox of this server is dropped.
func (service *Service) NoteSignIns(ctx context.Context, signIns []MailboxSignIn) error {
	const mailboxStatement = "UPDATE mailboxes SET last_sign_in = max(last_sign_in, ?) WHERE domain = ? AND name = ?"
	const mainStatement = `INSERT INTO main_mailbox_sign_ins (username, last_sign_in) SELECT username, ? FROM accounts WHERE username = ?
		ON CONFLICT (username) DO UPDATE SET last_sign_in = max(last_sign_in, excluded.last_sign_in)`
	for _, signIn := range signIns {
		var err error
		if name, domain, isDomains := mailrules.SplitSignInName(signIn.Name); isDomains {
			_, err = service.database.ExecContext(ctx, mailboxStatement, signIn.Moment.Unix(), domain, name)
		} else {
			_, err = service.database.ExecContext(ctx, mainStatement, signIn.Moment.Unix(), signIn.Name)
		}
		if err != nil {
			return fmt.Errorf("write the last sign-in of %s: %w", signIn.Name, err)
		}
	}
	return nil
}

// IsMailboxName says whether a name is the sign-in name of a mailbox of a domain. The account's
// own mailbox signs in with its username, which the accounts know.
func (service *Service) IsMailboxName(ctx context.Context, signInName string) (bool, error) {
	name, domain, isDomains := mailrules.SplitSignInName(signInName)
	if !isDomains {
		return false, nil
	}
	var found int
	err := service.database.QueryRowContext(ctx, "SELECT 1 FROM mailboxes WHERE domain = ? AND name = ?", domain, name).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up the mailbox %s: %w", signInName, err)
	}
	return true, nil
}

// mainLastSignIn is the moment of the last sign-in of the account's own mailbox; the zero time:
// never.
func (service *Service) mainLastSignIn(ctx context.Context, username string) (time.Time, error) {
	var moment int64
	err := service.database.QueryRowContext(ctx, "SELECT last_sign_in FROM main_mailbox_sign_ins WHERE username = ?", username).Scan(&moment)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("read the last sign-in of the mailbox of %s: %w", username, err)
	}
	return momentOrNever(moment), nil
}

// momentOrNever is a stored moment of a last sign-in; 0 is never, the zero time.
func momentOrNever(moment int64) time.Time {
	if moment == 0 {
		return time.Time{}
	}
	return time.Unix(moment, 0)
}
