package messages

import (
	"context"
	"fmt"

	"serverpanel/internal/accounts"
)

// Waiting counts what waits for an account: the messages it has not read, its own tickets with
// an entry from above it has not seen, and the open tickets it answers whose newest entry it
// has not seen. A ticket to the admins that one admin has seen waits for none of them.
func (service *Service) Waiting(ctx context.Context, actor accounts.Account) (int, error) {
	// A side has seen its own entries, so a ticket has more entries than its sender has seen
	// only when the newest came from above.
	const query = `SELECT
		(SELECT COUNT(*) FROM message_copies WHERE recipient = ?1 AND is_read = 0)
		+ (SELECT COUNT(*) FROM messages WHERE ticket_sender = ?1 AND entries > seen_by_sender)
		+ (SELECT COUNT(*) FROM messages WHERE ticket_sender IS NOT NULL AND is_open = 1
			AND entries > seen_by_answerer AND (answerer = ?1 OR (?2 AND answerer IS NULL)))`
	answersForTheAdmins := accounts.HasLevel(actor.Role, accounts.LevelAdmin)
	var waiting int
	if err := service.database.QueryRowContext(ctx, query, actor.Username, answersForTheAdmins).Scan(&waiting); err != nil {
		return 0, fmt.Errorf("count what waits for %s: %w", actor.Username, err)
	}
	return waiting, nil
}
