package messages

import (
	"context"
	"database/sql"

	"serverpanel/internal/accounts"
)

// "E-mail a copy of all messages to": copies.go mails the copies.
const copyAddressSchema = `
CREATE TABLE message_copy_addresses (
	username TEXT PRIMARY KEY REFERENCES accounts (username) ON DELETE CASCADE,
	is_on    INTEGER NOT NULL,
	address  TEXT NOT NULL
) STRICT;
`

// FieldCopyAddress is the form field of the address copies go to.
const FieldCopyAddress = "copy_address"

// CopyAddress is an account's choice to get a copy of every message by e-mail.
type CopyAddress struct {
	IsOn    bool
	Address string
}

// check wants an address when the tick is set; without the tick the address may be left out.
func (copyTo CopyAddress) check() error {
	if copyTo.Address == "" && !copyTo.IsOn {
		return nil
	}
	if !accounts.IsEmailAddress(copyTo.Address) {
		return &accounts.FieldError{Field: FieldCopyAddress, Message: "Give an e-mail address, such as name@example.com."}
	}
	return nil
}

// CopyAddress returns the actor's own choice; an account that never saved one has none.
func (service *Service) CopyAddress(ctx context.Context, actor accounts.Account) (CopyAddress, error) {
	return service.copyAddressOf(ctx, actor.Username)
}

// SetCopyAddress stores the actor's own choice.
func (service *Service) SetCopyAddress(ctx context.Context, actor accounts.Account, copyTo CopyAddress) error {
	if err := copyTo.check(); err != nil {
		return err
	}
	return service.inTransaction(ctx, "store the copy address of "+actor.Username, func(transaction *sql.Tx) error {
		return writeCopyAddress(ctx, transaction, actor.Username, copyTo)
	})
}

func writeCopyAddress(ctx context.Context, transaction *sql.Tx, username string, copyTo CopyAddress) error {
	const statement = `INSERT INTO message_copy_addresses (username, is_on, address) VALUES (?, ?, ?)
		ON CONFLICT (username) DO UPDATE SET is_on = excluded.is_on, address = excluded.address`
	_, err := transaction.ExecContext(ctx, statement, username, copyTo.IsOn, copyTo.Address)
	return err
}
