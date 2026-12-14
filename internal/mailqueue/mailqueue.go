// Package mailqueue keeps what the panel knows of the server's mail: Exim's queue as the root
// service's read_mail_queue lists it, its two actions (send on and delete), what the accounts sent
// and what of it bounced, read from Exim's log on from where the last look stopped, and the hold
// of every account that sent its 1000 mails of the day.
//
// Where what is:
//
//	mailqueue.go  the service and what it reaches through the program
//	queue.go      the queue, one read at a time, and why a message waits
//	actions.go    sending on and deleting queued messages
//	look.go       the look's read of the queue's counts and of what the accounts sent
//	holds.go      the accounts held from sending until midnight, and their message
package mailqueue

import (
	"context"
	"errors"
	"sync"

	"serverpanel/internal/rootapi"
)

// RootService is what the package asks of the root service.
type RootService interface {
	ReadMailQueue(ctx context.Context) (rootapi.MailQueue, error)
	SendQueuedMail(ctx context.Context, fields rootapi.QueuedMailFields) ([]string, error)
	RemoveQueuedMail(ctx context.Context, fields rootapi.QueuedMailFields) ([]string, error)
	WriteMailHolds(ctx context.Context, fields rootapi.MailHoldsFields) ([]string, error)
	ReadMailLog(ctx context.Context, fields rootapi.MailLogFields) (rootapi.MailLog, error)
}

// Reach is what the package reaches through the program.
type Reach struct {
	// Senders answers the account each key of Exim's log counts for: every username for itself,
	// and every domain and pointer for the account that has it.
	Senders func(ctx context.Context) (map[string]string, error)
	// SendMessage stores a message from "The server" for each receiver, by username.
	SendMessage func(ctx context.Context, receivers []string, subject, text string) error
}

// Service reads the queue and the log and holds the accounts.
type Service struct {
	rootService RootService
	reach       Reach

	// queueLock lets one read_mail_queue run at a time: the root service answers a second one
	// busy, and the look and the pages both read the queue.
	queueLock sync.Mutex

	holdLock sync.Mutex
	// lastHeld is the list write_mail_holds last took; hasWrittenHolds is false until the first
	// since the start, so the first look writes the list whatever it holds.
	lastHeld        []string
	hasWrittenHolds bool
}

// New returns the service.
func New(rootService RootService, reach Reach) *Service {
	return &Service{rootService: rootService, reach: reach}
}

// isNotInstalled says whether the root service refused because the mail server is not installed.
func isNotInstalled(err error) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable
}
