package messages

import (
	"context"
	"database/sql"
	"fmt"

	"serverpanel/internal/accounts"
)

// senderSide is the side of the account that sent a ticket.
func senderSide(actor accounts.Account) side {
	return side{condition: "ticket_sender = ?", value: actor.Username, seenColumn: "seen_by_sender"}
}

// answererOf returns who answers the tickets of an account: the account that created a user,
// and nobody by name for a reseller, whose tickets the admins answer together. An admin has
// nobody above it and so no tickets.
func answererOf(sender accounts.Account) (answerer sql.NullString, hasOne bool) {
	switch sender.Role {
	case accounts.RoleUser:
		return sql.NullString{String: sender.Creator, Valid: true}, true
	case accounts.RoleReseller:
		return sql.NullString{}, true
	}
	return sql.NullString{}, false
}

// OptionsAbove returns the ticket options of whoever answers the actor's tickets: whether a
// new ticket is taken, and what the actor is shown while it is not.
func (service *Service) OptionsAbove(ctx context.Context, actor accounts.Account) (Options, error) {
	answerer, hasOne := answererOf(actor)
	if !hasOne {
		return Options{}, accounts.ErrNotAllowed
	}
	return service.optionsOf(ctx, answerer)
}

// CreateTicket sends a new ticket from the actor to whoever answers its tickets, and returns its
// number. A ticket whose copies could not be mailed is stored all the same: its number comes with
// the error.
func (service *Service) CreateTicket(ctx context.Context, actor accounts.Account, draft Draft) (int64, error) {
	service.changes.Lock()
	defer service.changes.Unlock()

	answerer, hasOne := answererOf(actor)
	if !hasOne {
		return 0, accounts.ErrNotAllowed
	}
	options, err := service.optionsOf(ctx, answerer)
	if err != nil {
		return 0, err
	}
	if !options.IsEnabled {
		return 0, &accounts.FieldError{Message: "The ticket system is turned off."}
	}
	checked, err := draft.check()
	if err != nil {
		return 0, err
	}
	open, err := service.openTicketsOf(ctx, actor.Username)
	if err != nil {
		return 0, err
	}
	if open >= MaxOpenTickets {
		return 0, &accounts.FieldError{Message: fmt.Sprintf("You have %d open tickets. Wait until one of them is closed.", MaxOpenTickets)}
	}
	row := newRow{draft: checked, sender: actor.Username, isTicket: true, answerer: answerer}
	var number int64
	err = service.inTransaction(ctx, "store a ticket of "+actor.Username, func(transaction *sql.Tx) error {
		number, err = service.insert(ctx, transaction, row)
		return err
	})
	if err != nil {
		return 0, err
	}
	return number, service.mailCopiesToAnswerers(ctx, answerer, actor.Username, checked.subject, checked.text)
}

// mailCopiesToAnswerers mails what a ticket's sender wrote to whoever answers it.
func (service *Service) mailCopiesToAnswerers(ctx context.Context, answerer sql.NullString, author, subject, text string) error {
	receivers, err := service.answerersOf(ctx, answerer)
	if err != nil {
		return err
	}
	service.mailCopies(ctx, receivers, author, subject, text)
	return nil
}

func (service *Service) openTicketsOf(ctx context.Context, sender string) (int, error) {
	var count int
	const query = "SELECT COUNT(*) FROM messages WHERE ticket_sender = ? AND is_open = 1"
	if err := service.database.QueryRowContext(ctx, query, sender).Scan(&count); err != nil {
		return 0, fmt.Errorf("count the open tickets of %s: %w", sender, err)
	}
	return count, nil
}

// OwnTickets lists the tickets the actor sent that are open, or the closed ones, newest first.
func (service *Service) OwnTickets(ctx context.Context, actor accounts.Account, wantClosed bool) ([]Ticket, error) {
	return service.tickets(ctx, senderSide(actor), wantClosed)
}

// OwnTicket returns a ticket the actor sent, with its entries. See open for markSeen.
func (service *Service) OwnTicket(ctx context.Context, actor accounts.Account, number int64, markSeen bool) (Ticket, error) {
	return service.open(ctx, senderSide(actor), number, markSeen)
}

// Reply adds the actor's text to a ticket it sent. A closed ticket takes replies from above only.
func (service *Service) Reply(ctx context.Context, actor accounts.Account, number int64, typed string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	from := senderSide(actor)
	ticket, err := service.ticket(ctx, from, number)
	if err != nil {
		return err
	}
	if !ticket.IsOpen {
		return &accounts.FieldError{Field: FieldMessage, Message: "This ticket is closed."}
	}
	text, err := service.addEntry(ctx, from, ticket, actor.Username, typed, true)
	if err != nil {
		return err
	}
	answerer, _ := answererOf(actor)
	return service.mailCopiesToAnswerers(ctx, answerer, actor.Username, ticket.Subject, text)
}
