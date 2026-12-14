package mailqueue

import (
	"context"

	"serverpanel/internal/rootapi"
)

// Queue is Exim's queue as one read found it: its own count of the messages that wait, and at
// most monitorrules.MaxListedMessages of them listed. IsInstalled is false on a server without the
// mail server, whose queue is empty.
type Queue struct {
	rootapi.MailQueue
	IsInstalled bool
}

// Queue reads Exim's queue, one read at a time.
func (service *Service) Queue(ctx context.Context) (Queue, error) {
	service.queueLock.Lock()
	defer service.queueLock.Unlock()
	read, err := service.rootService.ReadMailQueue(ctx)
	if isNotInstalled(err) {
		return Queue{}, nil
	}
	if err != nil {
		return Queue{}, err
	}
	return Queue{MailQueue: read, IsInstalled: true}, nil
}

// Frozen is how many of the listed messages Exim froze.
func (queue Queue) Frozen() int {
	frozen := 0
	for _, message := range queue.Messages {
		if message.IsFrozen {
			frozen++
		}
	}
	return frozen
}

// OldestMinutes is how long the oldest listed message has waited; isThere is false when none is
// listed.
func (queue Queue) OldestMinutes() (minutes int64, isThere bool) {
	for _, message := range queue.Messages {
		if !isThere || message.AgeMinutes > minutes {
			minutes, isThere = message.AgeMinutes, true
		}
	}
	return minutes, isThere
}

// whyTexts are the phrases of 055's Why, by the code the root service chose from the message's
// own log. No text of a remote server is ever shown.
var whyTexts = map[string]string{
	rootapi.WhyFrozenBounce: "Frozen: the bounce has nowhere to go",
	rootapi.WhyFrozen:       "Frozen",
	rootapi.WhyNoAnswer:     "Their server does not answer",
	rootapi.WhyTryLater:     "Their server asks to try later",
	rootapi.WhyWaiting:      "Waiting for the next try",
	rootapi.WhyNotTried:     "Not tried yet",
	rootapi.WhyOther:        "Not delivered yet",
}

// WhyText is the phrase of why a message waits; a code the panel does not know reads as the
// phrase of other.
func WhyText(code string) string {
	if text, isKnown := whyTexts[code]; isKnown {
		return text
	}
	return whyTexts[rootapi.WhyOther]
}
