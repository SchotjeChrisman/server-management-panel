package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"serverpanel/internal/accounts"
)

// Ticket is a ticket as either of its sides sees it.
type Ticket struct {
	Number   int64
	Subject  string
	Priority Priority
	// Sender is the account the ticket came from.
	Sender string
	IsOpen bool
	// Replies is the number of entries after the first.
	Replies int
	// Entries are the texts of the ticket, the first one first. A list leaves them out.
	Entries []Entry
}

// The two states of a ticket, as a form names them in the field FieldStatus.
const (
	StatusOpen   = "open"
	StatusClosed = "closed"
	FieldStatus  = "status"
)

func parseStatus(typed string) (isOpen bool, err error) {
	switch typed {
	case StatusOpen:
		return true, nil
	case StatusClosed:
		return false, nil
	}
	return false, &accounts.FieldError{Field: FieldStatus, Message: "Choose open or closed."}
}

// side is one of the two sides a ticket is looked at from: the account that sent it, or
// whoever answers it. Its texts are constants of this package, never something typed.
type side struct {
	// condition picks the tickets of this side in a WHERE clause. It takes one value.
	condition string
	value     any
	// seenColumn holds how many entries of a ticket this side has seen.
	seenColumn string
}

const ticketColumns = "number, subject, priority, sender, is_open, entries"

type rowScanner interface {
	Scan(destinations ...any) error
}

func scanTicket(row rowScanner) (Ticket, error) {
	var ticket Ticket
	var entries int
	if err := row.Scan(&ticket.Number, &ticket.Subject, &ticket.Priority, &ticket.Sender, &ticket.IsOpen, &entries); err != nil {
		return Ticket{}, err
	}
	ticket.Replies = entries - 1
	return ticket, nil
}

// tickets lists the tickets of a side that are open, or the closed ones, the newest first.
func (service *Service) tickets(ctx context.Context, from side, wantClosed bool) ([]Ticket, error) {
	query := "SELECT " + ticketColumns + " FROM messages WHERE " + from.condition + " AND is_open = ? ORDER BY number DESC"
	rows, err := service.database.QueryContext(ctx, query, from.value, !wantClosed)
	if err != nil {
		return nil, fmt.Errorf("read the tickets: %w", err)
	}
	defer rows.Close()

	var tickets []Ticket
	for rows.Next() {
		ticket, err := scanTicket(rows)
		if err != nil {
			return nil, fmt.Errorf("read the tickets: %w", err)
		}
		tickets = append(tickets, ticket)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the tickets: %w", err)
	}
	return tickets, nil
}

// ticket returns one ticket of a side, without its entries. A number that is no ticket of that
// side is answered like one the actor may not touch.
func (service *Service) ticket(ctx context.Context, from side, number int64) (Ticket, error) {
	query := "SELECT " + ticketColumns + " FROM messages WHERE " + from.condition + " AND number = ?"
	ticket, err := scanTicket(service.database.QueryRowContext(ctx, query, from.value, number))
	if errors.Is(err, sql.ErrNoRows) {
		return Ticket{}, accounts.ErrNotAllowed
	}
	if err != nil {
		return Ticket{}, fmt.Errorf("read ticket %d: %w", number, err)
	}
	return ticket, nil
}

// open returns one ticket of a side with its entries. markSeen says whether opening it counts
// as seeing its entries: it does not for somebody who works in the account's session.
func (service *Service) open(ctx context.Context, from side, number int64, markSeen bool) (Ticket, error) {
	ticket, err := service.ticket(ctx, from, number)
	if err != nil {
		return Ticket{}, err
	}
	ticket.Entries, err = service.entries(ctx, number)
	if err != nil {
		return Ticket{}, err
	}
	if !markSeen {
		return ticket, nil
	}
	seen := "UPDATE messages SET " + from.seenColumn + " = entries WHERE number = ?"
	if _, err := service.database.ExecContext(ctx, seen, number); err != nil {
		return Ticket{}, fmt.Errorf("mark ticket %d seen: %w", number, err)
	}
	return ticket, nil
}

func (service *Service) entries(ctx context.Context, number int64) ([]Entry, error) {
	const query = "SELECT author, written, text FROM message_entries WHERE number = ? ORDER BY position"
	rows, err := service.database.QueryContext(ctx, query, number)
	if err != nil {
		return nil, fmt.Errorf("read the entries of ticket %d: %w", number, err)
	}
	defer rows.Close()

	var entries []Entry
	for rows.Next() {
		var entry Entry
		var written int64
		if err := rows.Scan(&entry.Author, &written, &entry.Text); err != nil {
			return nil, fmt.Errorf("read the entries of ticket %d: %w", number, err)
		}
		entry.Written = momentOf(written)
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the entries of ticket %d: %w", number, err)
	}
	return entries, nil
}

// addEntry puts a typed text under a ticket, from the side that wrote it, and leaves the ticket
// open or closed, and returns the text as it was stored. The writer has seen its own entry. The
// caller holds the lock and has read the ticket under it.
func (service *Service) addEntry(ctx context.Context, from side, ticket Ticket, author, typed string, isOpenAfter bool) (string, error) {
	text, err := checkText(typed)
	if err != nil {
		return "", err
	}
	if ticket.Replies+1 >= MaxEntries {
		return "", &accounts.FieldError{Field: FieldMessage, Message: fmt.Sprintf("This ticket has %d entries and takes no more.", MaxEntries)}
	}
	return text, service.inTransaction(ctx, fmt.Sprintf("add an entry to ticket %d", ticket.Number), func(transaction *sql.Tx) error {
		// SQLite reads every right-hand side before it writes, so both get the same new count.
		grow := "UPDATE messages SET entries = entries + 1, " + from.seenColumn + " = entries + 1, is_open = ? WHERE number = ?"
		if _, err := transaction.ExecContext(ctx, grow, isOpenAfter, ticket.Number); err != nil {
			return err
		}
		const insertEntry = `INSERT INTO message_entries (number, position, author, written, text)
			SELECT number, entries, ?, ?, ? FROM messages WHERE number = ?`
		_, err := transaction.ExecContext(ctx, insertEntry, author, service.now().Unix(), text, ticket.Number)
		return err
	})
}
