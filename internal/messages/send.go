package messages

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"serverpanel/internal/accounts"
)

// countedOver is the time over which a sender's messages are counted.
const countedOver = 24 * time.Hour

// Recipients looks up the accounts a message is to go to, each name once. The actor writes to
// finished accounts it may write to at this level; one name outside that refuses the whole
// request.
func (service *Service) Recipients(ctx context.Context, actor accounts.Account, level accounts.Level, usernames []string) ([]accounts.Account, error) {
	var recipients []accounts.Account
	for _, username := range usernames {
		if slices.ContainsFunc(recipients, func(recipient accounts.Account) bool { return recipient.Username == username }) {
			continue
		}
		account, found, err := service.accounts.Account(ctx, username)
		if err != nil {
			return nil, err
		}
		if !found || account.NotFinished || !accounts.May(actor, level, accounts.ActionSendMessage, account) {
			return nil, accounts.ErrNotAllowed
		}
		recipients = append(recipients, account)
	}
	return recipients, nil
}

// Send stores one message from the actor with a copy for each of the named accounts. The names
// are checked here again, whatever a form showed before.
func (service *Service) Send(ctx context.Context, actor accounts.Account, level accounts.Level, usernames []string, draft Draft) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	recipients, err := service.Recipients(ctx, actor, level, usernames)
	if err != nil {
		return err
	}
	if len(recipients) == 0 {
		return &accounts.FieldError{Message: "There is nobody to send this to."}
	}
	checked, err := draft.check()
	if err != nil {
		return err
	}
	sent, err := service.sentSince(ctx, actor.Username, service.now().Add(-countedOver))
	if err != nil {
		return err
	}
	if sent >= MaxMessagesADay {
		return ErrTooMany
	}
	if err := service.store(ctx, newRow{draft: checked, sender: actor.Username}, recipients); err != nil {
		return err
	}
	var receivers []string
	for _, recipient := range recipients {
		receivers = append(receivers, recipient.Username)
	}
	service.mailCopies(ctx, receivers, actor.Username, checked.subject, checked.text)
	return nil
}

// SendWelcome puts the welcome message of a new account into its Message system, from the
// account that created it. It does not count as one of the creator's messages of the day: each
// needs a new account. The texts come from the creator's stored welcome message with the new
// account's details filled in, so the lengths of a typed message do not apply.
func (service *Service) SendWelcome(ctx context.Context, creator, created accounts.Account, subject, text string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	draft := checkedDraft{priority: PriorityMedium, subject: subject, text: text}
	return service.store(ctx, newRow{draft: draft, sender: creator.Username, isWelcome: true}, []accounts.Account{created})
}

// sentSince counts the messages of a sender, by its name, that are stored and newer than the
// moment. Tickets and welcome messages are not among them.
func (service *Service) sentSince(ctx context.Context, sender string, moment time.Time) (int, error) {
	var count int
	const query = "SELECT COUNT(*) FROM messages WHERE sender = ? AND ticket_sender IS NULL AND is_welcome = 0 AND sent > ?"
	if err := service.database.QueryRowContext(ctx, query, sender, moment.Unix()).Scan(&count); err != nil {
		return 0, fmt.Errorf("count the messages of %s: %w", sender, err)
	}
	return count, nil
}

// store writes a message once, with one unread copy for each recipient.
func (service *Service) store(ctx context.Context, row newRow, recipients []accounts.Account) error {
	return service.inTransaction(ctx, "store a message of "+row.sender, func(transaction *sql.Tx) error {
		number, err := service.insert(ctx, transaction, row)
		if err != nil {
			return err
		}
		for _, recipient := range recipients {
			const insertCopy = "INSERT INTO message_copies (number, recipient, is_read) VALUES (?, ?, 0)"
			if _, err := transaction.ExecContext(ctx, insertCopy, number, recipient.Username); err != nil {
				return err
			}
		}
		return nil
	})
}
