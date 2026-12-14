package mailqueue

import (
	"context"
	"errors"
	"fmt"
	"time"

	"serverpanel/internal/rootapi"
)

// maxLogReadsPerLook bounds the reads of Exim's log in one look; the next look goes on where the
// last one stopped.
const maxLogReadsPerLook = 10

// Look is what one look read of the mail: the queue's two counts when the queue was read, and,
// when the log was read, what the accounts sent, what bounced and the failed sign-ins to send
// since the place the look began at, with the place after the last line taken.
type Look struct {
	IsQueueRead bool
	// Waiting is Exim's own count; Frozen counts the listed messages Exim froze.
	Waiting, Frozen int

	IsLogRead bool
	Position  rootapi.MailLogFields
	Sent      []Sent
	Bounces   []Bounce
	// SignInFailures are as the root service answered them; the firewall keeps or empties their
	// names.
	SignInFailures []rootapi.SignInFailure
}

// Sent is a message an account sent, with the number of its recipients.
type Sent struct {
	Message    string
	Username   string
	Moment     time.Time
	Recipients int
}

// Bounce is an address Exim gave up of a message, which counts for the account that sent it when
// its number is kept.
type Bounce struct {
	Message string
	Moment  time.Time
}

// LookAt reads the queue's counts and Exim's log on from the place the last look stopped, at most
// maxLogReadsPerLook reads while more is left. An arrival counts for the account its key names;
// one of no account is dropped. A server without the mail server reads as nothing and fails
// nothing. A read that fails ends the reads; what the reads before it took stands with their
// place, and the failure comes back beside it.
func (service *Service) LookAt(ctx context.Context, from rootapi.MailLogFields) (Look, error) {
	var look Look
	queue, queueErr := service.Queue(ctx)
	if queueErr != nil {
		queueErr = fmt.Errorf("read the mail queue: %w", queueErr)
	} else if queue.IsInstalled {
		look.IsQueueRead, look.Waiting, look.Frozen = true, queue.Waiting, queue.Frozen()
	}
	return look, errors.Join(queueErr, service.readLog(ctx, from, &look))
}

// readLog adds to the look what the log gained since the place.
func (service *Service) readLog(ctx context.Context, from rootapi.MailLogFields, look *Look) error {
	senders, err := service.reach.Senders(ctx)
	if err != nil {
		return fmt.Errorf("list who may send: %w", err)
	}
	look.Position = from
	for range maxLogReadsPerLook {
		read, err := service.rootService.ReadMailLog(ctx, look.Position)
		if isNotInstalled(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read the mail log: %w", err)
		}
		look.IsLogRead = true
		look.Position = rootapi.MailLogFields{Inode: read.Inode, Offset: read.Offset}
		for _, arrival := range read.Arrivals {
			if username, isAccount := senders[arrival.Key]; isAccount {
				look.Sent = append(look.Sent, Sent{Message: arrival.Message, Username: username, Moment: time.Unix(arrival.MomentUnix, 0), Recipients: arrival.Recipients})
			}
		}
		for _, bounce := range read.Bounces {
			look.Bounces = append(look.Bounces, Bounce{Message: bounce.Message, Moment: time.Unix(bounce.MomentUnix, 0)})
		}
		look.SignInFailures = append(look.SignInFailures, read.SignInFailures...)
		if !read.HasMore {
			return nil
		}
	}
	return nil
}
