package mail

import (
	"context"
	"errors"
	"strings"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
)

// The most send_mail takes of a subject and of a text, in bytes (mailrules' rules).
const (
	maxSubjectBytes = 200
	maxTextBytes    = 16384
)

// ErrCannotSend means that nothing was sent because the server cannot send mail: the mail server is
// not installed or no hostname is set. Every use of Send then goes on as it did before the panel
// sent mail.
var ErrCannotSend = errors.New("the server cannot send e-mail: the mail server is not installed or no hostname is set")

// errNoReceiver refuses a receiver send_mail would refuse, before the root service is asked.
var errNoReceiver = errors.New("the address breaks the rule of addresses the mail server takes")

// Send hands one plain text message of the panel to the mail server, from noreply at the
// hostname. to is an address stored for an account; the subject and the text are the caller's,
// from fixed sentences and texts that passed their rules, and are cut at the end of a character
// where they are longer than send_mail takes. Besides ErrCannotSend it answers with the errors of
// rootapi.Client, a *rootapi.RefusedError with CodeTooMany among them.
func (service *Service) Send(ctx context.Context, to, subject, text string) error {
	if !service.HasHostname() {
		return ErrCannotSend
	}
	if err := mailrules.CheckOutsideAddress(to); err != nil {
		return errNoReceiver
	}
	fields := rootapi.MailMessageFields{To: to, Subject: cutAfter(subject, maxSubjectBytes), Text: cutAfter(text, maxTextBytes)}
	_, err := service.rootService.SendMail(ctx, fields)
	if refusalCode(err) == rootapi.CodeUnreachable {
		return ErrCannotSend
	}
	return err
}

// cutAfter cuts a valid UTF-8 text after at most maxBytes without leaving half a character.
func cutAfter(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	return strings.ToValidUTF8(text[:maxBytes], "")
}
