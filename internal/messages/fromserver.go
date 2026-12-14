package messages

import (
	"context"

	"serverpanel/internal/accounts"
)

// ServerSender is the sender of the panel's own messages. No username can be it: a username has
// no capital and no space.
const ServerSender = "The server"

// SendFromServerToAdmins stores one message from the server with a copy for every finished
// admin, and mails the copies of those with the copy tick. subject and text are the panel's own
// phrases with checked names, so the rules of a typed message do not apply, and the server's
// messages count against no limit.
func (service *Service) SendFromServerToAdmins(ctx context.Context, subject, text string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	everyone, err := service.accounts.All(ctx)
	if err != nil {
		return err
	}
	var admins []accounts.Account
	var receivers []string
	for _, account := range everyone {
		if account.Role == accounts.RoleAdmin && !account.NotFinished {
			admins = append(admins, account)
			receivers = append(receivers, account.Username)
		}
	}
	if len(admins) == 0 {
		return nil
	}
	draft := checkedDraft{priority: PriorityMedium, subject: subject, text: text}
	if err := service.store(ctx, newRow{draft: draft, sender: ServerSender}, admins); err != nil {
		return err
	}
	service.mailCopies(ctx, receivers, ServerSender, subject, text)
	return nil
}

// SendFromServer stores one message from the server with a copy for each receiver, by username;
// a name that is no account is left out. It mails no copies: the caller mails the account
// itself where the message calls for it, to the address the account gave.
func (service *Service) SendFromServer(ctx context.Context, receivers []string, subject, text string) error {
	service.changes.Lock()
	defer service.changes.Unlock()

	var recipients []accounts.Account
	for _, username := range receivers {
		account, found, err := service.accounts.Account(ctx, username)
		if err != nil {
			return err
		}
		if found {
			recipients = append(recipients, account)
		}
	}
	if len(recipients) == 0 {
		return nil
	}
	draft := checkedDraft{priority: PriorityMedium, subject: subject, text: text}
	return service.store(ctx, newRow{draft: draft, sender: ServerSender}, recipients)
}
