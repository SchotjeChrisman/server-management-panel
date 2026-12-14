package messages

import (
	"context"
	"database/sql"
	"fmt"

	"serverpanel/internal/accounts"
)

// answererAt returns the name tickets are answered under by the actor working at this level:
// no name at Admin level, where the admins answer the resellers' tickets together, and the
// actor's own at Reseller level, where it answers the users it created.
func answererAt(actor accounts.Account, level accounts.Level) (sql.NullString, error) {
	if !accounts.HasLevel(actor.Role, level) {
		return sql.NullString{}, accounts.ErrNotAllowed
	}
	switch level {
	case accounts.LevelAdmin:
		return sql.NullString{}, nil
	case accounts.LevelReseller:
		return sql.NullString{String: actor.Username, Valid: true}, nil
	}
	return sql.NullString{}, accounts.ErrNotAllowed
}

// answeringSide is the side of whoever answers tickets at this level.
func answeringSide(actor accounts.Account, level accounts.Level) (side, error) {
	answerer, err := answererAt(actor, level)
	if err != nil {
		return side{}, err
	}
	return side{condition: "ticket_sender IS NOT NULL AND answerer IS ?", value: answerer, seenColumn: "seen_by_answerer"}, nil
}

// TicketsToAnswer lists the tickets the actor answers at this level that are open, or the
// closed ones, newest first.
func (service *Service) TicketsToAnswer(ctx context.Context, actor accounts.Account, level accounts.Level, wantClosed bool) ([]Ticket, error) {
	from, err := answeringSide(actor, level)
	if err != nil {
		return nil, err
	}
	return service.tickets(ctx, from, wantClosed)
}

// TicketToAnswer returns a ticket the actor answers at this level, with its entries. See open
// for markSeen.
func (service *Service) TicketToAnswer(ctx context.Context, actor accounts.Account, level accounts.Level, number int64, markSeen bool) (Ticket, error) {
	from, err := answeringSide(actor, level)
	if err != nil {
		return Ticket{}, err
	}
	return service.open(ctx, from, number, markSeen)
}

// Answer adds the actor's text to a ticket it answers at this level and leaves the ticket in
// the status named: StatusOpen or StatusClosed.
func (service *Service) Answer(ctx context.Context, actor accounts.Account, level accounts.Level, number int64, typed, status string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	from, err := answeringSide(actor, level)
	if err != nil {
		return err
	}
	ticket, err := service.ticket(ctx, from, number)
	if err != nil {
		return err
	}
	isOpenAfter, err := parseStatus(status)
	if err != nil {
		return err
	}
	text, err := service.addEntry(ctx, from, ticket, actor.Username, typed, isOpenAfter)
	if err != nil {
		return err
	}
	service.mailCopies(ctx, []string{ticket.Sender}, actor.Username, ticket.Subject, text)
	return nil
}

// SetStatus opens or closes a ticket the actor answers at this level, without a reply.
func (service *Service) SetStatus(ctx context.Context, actor accounts.Account, level accounts.Level, number int64, status string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	from, err := answeringSide(actor, level)
	if err != nil {
		return err
	}
	ticket, err := service.ticket(ctx, from, number)
	if err != nil {
		return err
	}
	isOpen, err := parseStatus(status)
	if err != nil {
		return err
	}
	if _, err := service.database.ExecContext(ctx, "UPDATE messages SET is_open = ? WHERE number = ?", isOpen, ticket.Number); err != nil {
		return fmt.Errorf("set the status of ticket %d: %w", ticket.Number, err)
	}
	return nil
}
