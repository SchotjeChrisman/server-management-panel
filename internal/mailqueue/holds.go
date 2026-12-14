package mailqueue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// The message an account gets when it reached its mails of the day.
const heldSubject = "Your account sends no more mail today"

var heldText = "Your account has sent " + strconv.Itoa(monitorrules.MaxMailsPerDay) + " mails today. Sending starts again at midnight."

// Hold has Exim refuse mail from the held accounts, in order of their names, and tells the newly
// held ones so. The whole list goes to the root service when it differs from the list it took
// last, and at the first look after the start; a server without the mail server holds nobody.
// The message is sent also when the list could not be written: the next look writes it again.
func (service *Service) Hold(ctx context.Context, held, newlyHeld []string) error {
	writeErr := service.writeHolds(ctx, held)
	if len(newlyHeld) == 0 {
		return writeErr
	}
	if err := service.reach.SendMessage(ctx, newlyHeld, heldSubject, heldText); err != nil {
		return errors.Join(writeErr, fmt.Errorf("tell the accounts held from sending: %w", err))
	}
	return writeErr
}

func (service *Service) writeHolds(ctx context.Context, held []string) error {
	service.holdLock.Lock()
	defer service.holdLock.Unlock()
	if service.hasWrittenHolds && slices.Equal(held, service.lastHeld) {
		return nil
	}
	_, err := service.rootService.WriteMailHolds(ctx, rootapi.MailHoldsFields{Usernames: held})
	if err != nil && !isNotInstalled(err) {
		return fmt.Errorf("hold the accounts from sending: %w", err)
	}
	service.lastHeld, service.hasWrittenHolds = slices.Clone(held), true
	return nil
}
