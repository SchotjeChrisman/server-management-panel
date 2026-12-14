package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"serverpanel/internal/accounts"
	"serverpanel/internal/plaintext"
)

// The ticket options belong to the side that answers: one set for the admins together, which
// is the row without an owner, and one for each account that answers tickets at Reseller level.
// A side without a row has not changed anything yet.
const optionsSchema = `
CREATE TABLE ticket_options (
	owner         TEXT REFERENCES accounts (username) ON DELETE CASCADE,
	is_enabled    INTEGER NOT NULL,
	text_when_off TEXT NOT NULL
) STRICT;
CREATE UNIQUE INDEX ticket_options_one_per_owner ON ticket_options (COALESCE(owner, ''));
`

// FieldTextWhenOff is the form field of the text shown while tickets are off.
const FieldTextWhenOff = "text_when_off"

// textWhenOffRule is what that text may be: one line, or nothing.
var textWhenOffRule = plaintext.Rule{MaxLength: 500}

// Options says whether a side takes new tickets, and what the people below see while it does not.
type Options struct {
	IsEnabled bool
	// TextWhenOff is shown in place of the ticket form; TextParts finds its links.
	TextWhenOff string
}

// OptionsForm is the Ticket options card as it was sent: the options of the side that answers,
// and where the copies of the actor's own messages go.
type OptionsForm struct {
	Options
	Copy CopyAddress
}

// Options returns the ticket options the actor keeps at this level.
func (service *Service) Options(ctx context.Context, actor accounts.Account, level accounts.Level) (Options, error) {
	answerer, err := answererAt(actor, level)
	if err != nil {
		return Options{}, err
	}
	return service.optionsOf(ctx, answerer)
}

// optionsOf reads the options of a side; tickets are on until somebody turns them off.
func (service *Service) optionsOf(ctx context.Context, answerer sql.NullString) (Options, error) {
	var options Options
	const query = "SELECT is_enabled, text_when_off FROM ticket_options WHERE owner IS ?"
	err := service.database.QueryRowContext(ctx, query, answerer).Scan(&options.IsEnabled, &options.TextWhenOff)
	if errors.Is(err, sql.ErrNoRows) {
		return Options{IsEnabled: true}, nil
	}
	if err != nil {
		return Options{}, fmt.Errorf("read the ticket options: %w", err)
	}
	return options, nil
}

// SetOptions handles the Ticket options card: it stores the options of the side the actor
// answers for at this level and the actor's own copy address, both or neither.
func (service *Service) SetOptions(ctx context.Context, actor accounts.Account, level accounts.Level, form OptionsForm) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	answerer, err := answererAt(actor, level)
	if err != nil {
		return err
	}
	textWhenOff, err := textWhenOffRule.Check(form.TextWhenOff)
	if err != nil {
		return &accounts.FieldError{Field: FieldTextWhenOff, Message: err.Error()}
	}
	if err := form.Copy.check(); err != nil {
		return err
	}
	return service.inTransaction(ctx, "store the ticket options", func(transaction *sql.Tx) error {
		// The admins' row has no owner, and a row without one cannot be found by ON CONFLICT.
		if _, err := transaction.ExecContext(ctx, "DELETE FROM ticket_options WHERE owner IS ?", answerer); err != nil {
			return err
		}
		const insert = "INSERT INTO ticket_options (owner, is_enabled, text_when_off) VALUES (?, ?, ?)"
		if _, err := transaction.ExecContext(ctx, insert, answerer, form.IsEnabled, textWhenOff); err != nil {
			return err
		}
		return writeCopyAddress(ctx, transaction, actor.Username, form.Copy)
	})
}
