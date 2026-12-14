package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/accounts"
)

// Received is a message as one of its recipients sees it.
type Received struct {
	Number  int64
	Subject string
	// Sender is the name the sender had when it sent the message, kept as text.
	Sender string
	Sent   time.Time
	// Text is the message itself. A list leaves it out.
	Text string
}

// Received lists the messages the actor has a copy of, the newest first.
func (service *Service) Received(ctx context.Context, actor accounts.Account) ([]Received, error) {
	const query = `SELECT messages.number, subject, sender, sent FROM messages
		JOIN message_copies ON message_copies.number = messages.number
		WHERE recipient = ? ORDER BY messages.number DESC`
	rows, err := service.database.QueryContext(ctx, query, actor.Username)
	if err != nil {
		return nil, fmt.Errorf("read the messages of %s: %w", actor.Username, err)
	}
	defer rows.Close()

	var received []Received
	for rows.Next() {
		var message Received
		var sent int64
		if err := rows.Scan(&message.Number, &message.Subject, &message.Sender, &sent); err != nil {
			return nil, fmt.Errorf("read the messages of %s: %w", actor.Username, err)
		}
		message.Sent = momentOf(sent)
		received = append(received, message)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the messages of %s: %w", actor.Username, err)
	}
	return received, nil
}

// Open returns a message the actor has a copy of, with its text. markRead says whether opening
// it counts as reading it: it does not for somebody who works in the account's session.
func (service *Service) Open(ctx context.Context, actor accounts.Account, number int64, markRead bool) (Received, error) {
	message := Received{Number: number}
	var sent int64
	const query = `SELECT subject, sender, sent, text FROM messages
		JOIN message_copies ON message_copies.number = messages.number
		JOIN message_entries ON message_entries.number = messages.number
		WHERE messages.number = ? AND recipient = ?`
	err := service.database.QueryRowContext(ctx, query, number, actor.Username).Scan(&message.Subject, &message.Sender, &sent, &message.Text)
	if errors.Is(err, sql.ErrNoRows) {
		return Received{}, accounts.ErrNotAllowed
	}
	if err != nil {
		return Received{}, fmt.Errorf("read message %d: %w", number, err)
	}
	message.Sent = momentOf(sent)
	if !markRead {
		return message, nil
	}
	const read = "UPDATE message_copies SET is_read = 1 WHERE number = ? AND recipient = ?"
	if _, err := service.database.ExecContext(ctx, read, number, actor.Username); err != nil {
		return Received{}, fmt.Errorf("mark message %d read: %w", number, err)
	}
	return message, nil
}

// DeleteReceived removes the actor's own copies of the messages with these numbers. A number
// the actor has no copy of changes nothing. A message goes with its last copy.
func (service *Service) DeleteReceived(ctx context.Context, actor accounts.Account, numbers []int64) error {
	return service.inTransaction(ctx, "delete messages of "+actor.Username, func(transaction *sql.Tx) error {
		for _, number := range numbers {
			const statement = "DELETE FROM message_copies WHERE number = ? AND recipient = ?"
			if _, err := transaction.ExecContext(ctx, statement, number, actor.Username); err != nil {
				return err
			}
		}
		return nil
	})
}
