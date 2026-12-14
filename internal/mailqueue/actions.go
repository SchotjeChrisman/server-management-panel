package mailqueue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

var (
	// ErrNotTickable refuses ticked rows that are no messages' numbers, more than
	// monitorrules.MaxTickedRows of them, or one twice; nothing is asked of the root service.
	ErrNotTickable = fmt.Errorf("tick 1 to %d messages of the queue, each once", monitorrules.MaxTickedRows)
	// ErrNotQueued says a ticked message left the queue since the page was shown; none of the
	// ticked ones was touched.
	ErrNotQueued = errors.New("A ticked message is no longer in the queue.")
)

// SendOnPhrase is what sending on is called in Activity: "Send on 3 queued messages".
func SendOnPhrase(count int) string {
	return "Send on " + queuedMessagesText(count)
}

// DeletePhrase is what deleting is called in Activity: "Delete 3 queued messages".
func DeletePhrase(count int) string {
	return "Delete " + queuedMessagesText(count)
}

func queuedMessagesText(count int) string {
	if count == 1 {
		return "1 queued message"
	}
	return strconv.Itoa(count) + " queued messages"
}

// SendOn has Exim try each ticked message again now, as one step the watcher follows. The
// delivery runs in a unit of its own for each message, so it does not wait for the receivers.
func (service *Service) SendOn(ctx context.Context, ids []string, watcher steps.Watcher) error {
	return service.act(ctx, ids, watcher, SendOnPhrase(len(ids)), service.rootService.SendQueuedMail)
}

// Delete removes the ticked messages for good, as one step the watcher follows, and tells nobody.
func (service *Service) Delete(ctx context.Context, ids []string, watcher steps.Watcher) error {
	return service.act(ctx, ids, watcher, DeletePhrase(len(ids)), service.rootService.RemoveQueuedMail)
}

// act checks the ticked numbers and hands them to the root service, which checks them again
// against the queue of that moment and does nothing unless all are there.
func (service *Service) act(ctx context.Context, ids []string, watcher steps.Watcher, phrase string, change func(context.Context, rootapi.QueuedMailFields) ([]string, error)) error {
	if !areTickable(ids) {
		return ErrNotTickable
	}
	step := steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		return change(ctx, rootapi.QueuedMailFields{IDs: ids})
	}}
	err := steps.Run(ctx, watcher, "", []steps.Step{step}, nil)
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeMissing {
		return ErrNotQueued
	}
	return err
}

// areTickable says whether the ticked rows are 1 to monitorrules.MaxTickedRows numbers of
// messages, none twice.
func areTickable(ids []string) bool {
	if len(ids) == 0 || len(ids) > monitorrules.MaxTickedRows || len(slices.Compact(slices.Sorted(slices.Values(ids)))) != len(ids) {
		return false
	}
	return !slices.ContainsFunc(ids, func(id string) bool { return !monitorrules.IsMessageID(id) })
}
