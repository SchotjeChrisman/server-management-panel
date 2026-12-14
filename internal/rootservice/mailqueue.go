package rootservice

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// This file holds read_mail_queue and the two actions on queued mail. A message's number is the
// one value of a request that reaches a command line and a path: as a whole argument of exim4, as
// the instance of a unit, and as the one path element of the message's log, each only after
// monitorrules.IsMessageID. Senders and recipients are what the sending side typed: they are cut
// and made printable.

const (
	eximMessageLogFolder = "/var/spool/exim4/msglog"
	mailSendUnitPrefix   = "server-panel-mail-send@"
	mailSendUnitSuffix   = ".service"
	eximQueueLimit       = 20 * time.Second
	maxQueueListingBytes = 4194304
	// maxMessageLogBytes is how much of the end of a message's own log tells why it waits.
	maxMessageLogBytes = 4096
)

var (
	errNoQueuedMessages   = fmt.Errorf("Tick 1 to %d messages, none twice.", monitorrules.MaxTickedRows)
	errNoMessageID        = errors.New("a message's number has the form of Exim's numbers")
	errMessageNotQueued   = errors.New("A ticked message is no longer in the queue.")
	errQueueCountNotRead  = errors.New("exim4 -bpc did not answer a number")
	listQueueArguments    = []string{"-bp"}
	countQueueArguments   = []string{"-bpc"}
	removeQueuedArguments = []string{"-Mrm"}
)

// serveReadMailQueue answers read_mail_queue as a conversation.
func (server *Server) serveReadMailQueue(conn *net.UnixConn, request rootapi.Request) rootapi.Answer {
	read := func(job *job) ([]rootapi.QueuedMessage, any, error) {
		messages, count, err := job.readMailQueue()
		return messages, count, err
	}
	return serveListingRead(server, conn, request, read, func(part []rootapi.QueuedMessage) rootapi.Line {
		return rootapi.Line{Messages: part}
	})
}

// readMailQueue answers Exim's count and lists at most MaxListedMessages, each with why it waits.
func (job *job) readMailQueue() ([]rootapi.QueuedMessage, rootapi.MailQueueCount, error) {
	if err := job.checkMailServerIsInstalled(); err != nil {
		return nil, rootapi.MailQueueCount{}, err
	}
	countOutput, err := job.runEximQueue(countQueueArguments)
	if err != nil {
		return nil, rootapi.MailQueueCount{}, err
	}
	waiting, err := strconv.Atoi(strings.TrimSpace(countOutput))
	if err != nil || waiting < 0 {
		return nil, rootapi.MailQueueCount{}, withCode(rootapi.CodeFailed, errQueueCountNotRead)
	}
	listed, err := job.listQueue()
	if err != nil {
		return nil, rootapi.MailQueueCount{}, err
	}
	messages := []rootapi.QueuedMessage{}
	for _, message := range listed[:min(len(listed), monitorrules.MaxListedMessages)] {
		messages = append(messages, job.queuedMessageOf(message))
	}
	return messages, rootapi.MailQueueCount{Waiting: waiting}, nil
}

// listQueue answers the messages of exim4 -bp whose numbers pass their rule.
func (job *job) listQueue() ([]logparse.QueuedMessage, error) {
	output, err := job.runEximQueue(listQueueArguments)
	if err != nil {
		return nil, err
	}
	listed := logparse.ParseQueueListing(output[:min(len(output), maxQueueListingBytes)])
	return slices.DeleteFunc(listed, func(message logparse.QueuedMessage) bool { return !monitorrules.IsMessageID(message.ID) }), nil
}

func (job *job) runEximQueue(arguments []string) (string, error) {
	output, err := job.system.Run(Command{Program: eximProgram, Arguments: arguments, Timeout: eximQueueLimit})
	if err != nil {
		job.sayOutputOf(output)
		return "", withCode(rootapi.CodeFailed, err)
	}
	return string(output), nil
}

func (job *job) queuedMessageOf(message logparse.QueuedMessage) rootapi.QueuedMessage {
	recipients := []string{}
	for _, recipient := range message.Recipients[:min(len(message.Recipients), rootapi.MaxListedRecipients)] {
		recipients = append(recipients, printableASCII(recipient, rootapi.MaxAddressBytes))
	}
	return rootapi.QueuedMessage{
		ID: message.ID, AgeMinutes: message.AgeMinutes, SizeBytes: message.SizeBytes,
		Sender: printableASCII(message.Sender, rootapi.MaxAddressBytes), IsFrozen: message.IsFrozen,
		Recipients: recipients, RecipientCount: len(message.Recipients), Why: job.whyMessageWaits(message),
	}
}

// whyMessageWaits reads the end of the message's own log, a regular file reached without a link.
func (job *job) whyMessageWaits(message logparse.QueuedMessage) string {
	logEnd, err := readTail(job.path(eximMessageLogFolder+"/"+message.ID), maxMessageLogBytes)
	state, isFrozenBounce := logparse.ParseMessageLog(logEnd)
	switch {
	case message.IsFrozen && isFrozenBounce:
		return rootapi.WhyFrozenBounce
	case message.IsFrozen:
		return rootapi.WhyFrozen
	case err != nil:
		return rootapi.WhyOther
	}
	return whyOfState[state]
}

var whyOfState = map[logparse.DeliveryState]string{
	logparse.NotTried: rootapi.WhyNotTried,
	logparse.NoAnswer: rootapi.WhyNoAnswer,
	logparse.TryLater: rootapi.WhyTryLater,
	logparse.Waiting:  rootapi.WhyWaiting,
}

// sendQueuedMail starts a unit per message that has Exim deliver it: the root service's own unit
// has no network, and a try from there would fail and count against the receiver.
func (job *job) sendQueuedMail(fields rootapi.QueuedMailFields) error {
	if err := job.checkQueuedMessages(fields.IDs); err != nil {
		return err
	}
	for _, id := range fields.IDs {
		if err := job.run(Command{Program: systemctlProgram, Arguments: []string{"start", "--no-block", mailSendUnitPrefix + id + mailSendUnitSuffix}}); err != nil {
			return withCode(rootapi.CodeFailed, err)
		}
		job.say("started the delivery of %s", id)
	}
	return nil
}

// removeQueuedMail removes the messages for good.
func (job *job) removeQueuedMail(fields rootapi.QueuedMailFields) error {
	if err := job.checkQueuedMessages(fields.IDs); err != nil {
		return err
	}
	if err := job.run(Command{Program: eximProgram, Arguments: append(slices.Clone(removeQueuedArguments), fields.IDs...), Timeout: eximQueueLimit}); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("removed %d queued messages", len(fields.IDs))
	return nil
}

// checkQueuedMessages takes 1 to MaxTickedRows numbers by their rule, none twice, and each listed
// in the queue at this moment; otherwise nothing is started for any of them.
func (job *job) checkQueuedMessages(ids []string) error {
	if len(ids) == 0 || len(ids) > monitorrules.MaxTickedRows || len(slices.Compact(slices.Sorted(slices.Values(ids)))) != len(ids) {
		return errNoQueuedMessages
	}
	for _, id := range ids {
		if !monitorrules.IsMessageID(id) {
			return errNoMessageID
		}
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return err
	}
	listed, err := job.listQueue()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !slices.ContainsFunc(listed, func(message logparse.QueuedMessage) bool { return message.ID == id }) {
			return withCode(rootapi.CodeMissing, errMessageNotQueued)
		}
	}
	return nil
}
