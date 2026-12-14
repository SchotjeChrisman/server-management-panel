package logparse

import (
	"strconv"
	"strings"
)

// QueuedMessage is one message of Exim's queue as exim4 -bp lists it. Sender is what stands
// between "<" and ">", empty for the empty sender; Recipients are the addresses not delivered
// yet. Sender and recipients are what the sending side typed, as the listing has them.
type QueuedMessage struct {
	AgeMinutes int64
	SizeBytes  int64
	ID         string
	Sender     string
	IsFrozen   bool
	Recipients []string
}

const (
	frozenMark = " *** frozen ***"
	// deliveredMarks begin a recipient line of an address that is delivered already, itself or
	// through the address it was sent on to.
	deliveredMark       = "D "
	parentDeliveredMark = "+D "
	kibibyte            = 1024
	mebibyte            = 1024 * kibibyte
)

// minutesPerAgeUnit are the units of a message's age in the listing.
var minutesPerAgeUnit = map[byte]int64{'m': 1, 'h': 60, 'd': 24 * 60}

// ParseQueueListing reads what exim4 -bp printed: per message a line of its age, its size, its
// number, its sender between "<" and ">" and the frozen mark, then one indented line per
// recipient, then an empty line. A message whose first line does not fit that form is left out
// with its recipients.
func ParseQueueListing(listing string) []QueuedMessage {
	var messages []QueuedMessage
	var current *QueuedMessage
	for line := range strings.Lines(listing) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case strings.TrimSpace(line) == "":
			current = nil
		case current == nil:
			message, isMessage := parseQueueHeading(line)
			if !isMessage {
				// The lines up to the next empty one are its recipients.
				current = &QueuedMessage{}
				continue
			}
			messages = append(messages, message)
			current = &messages[len(messages)-1]
		case strings.HasPrefix(line, " "):
			recipient := strings.TrimLeft(line, " ")
			if !strings.HasPrefix(recipient, deliveredMark) && !strings.HasPrefix(recipient, parentDeliveredMark) {
				current.Recipients = append(current.Recipients, recipient)
			}
		}
	}
	return messages
}

// parseQueueHeading reads the first line of a message: " 0m   288 1xbrX5-0000000010w-0Xh5
// <alice@panel.test>", or with " *** frozen ***" after the sender. The sender is typed, so the
// frozen mark counts only at the line's end, and the sender ends at the line's last ">".
func parseQueueHeading(line string) (QueuedMessage, bool) {
	if isTooLong(line) {
		return QueuedMessage{}, false
	}
	fields := strings.SplitN(strings.TrimLeft(line, " "), " ", 2)
	if len(fields) < 2 {
		return QueuedMessage{}, false
	}
	age, isAge := parseQueueAge(fields[0])
	fields = strings.SplitN(strings.TrimLeft(fields[1], " "), " ", 2)
	if !isAge || len(fields) < 2 {
		return QueuedMessage{}, false
	}
	size, isSize := parseQueueSize(fields[0])
	fields = strings.SplitN(fields[1], " ", 2)
	if !isSize || len(fields) < 2 {
		return QueuedMessage{}, false
	}
	sender, isFrozen := strings.CutSuffix(fields[1], frozenMark)
	sender, isOpened := strings.CutPrefix(sender, "<")
	sender, isClosed := strings.CutSuffix(sender, ">")
	if !isOpened || !isClosed || fields[0] == "" {
		return QueuedMessage{}, false
	}
	return QueuedMessage{AgeMinutes: age, SizeBytes: size, ID: fields[0], Sender: sender, IsFrozen: isFrozen}, true
}

// parseQueueAge reads digits and m, h or d.
func parseQueueAge(text string) (int64, bool) {
	if text == "" {
		return 0, false
	}
	perUnit, isUnit := minutesPerAgeUnit[text[len(text)-1]]
	count, isCount := parseCount(text[:len(text)-1])
	return count * perUnit, isUnit && isCount
}

// parseQueueSize reads digits with an optional decimal and K or M: 288, 1.5K, 12M.
func parseQueueSize(text string) (int64, bool) {
	unit := int64(1)
	if number, isKibibytes := strings.CutSuffix(text, "K"); isKibibytes {
		text, unit = number, kibibyte
	} else if number, isMebibytes := strings.CutSuffix(text, "M"); isMebibytes {
		text, unit = number, mebibyte
	}
	whole, fraction, hasFraction := strings.Cut(text, ".")
	wholeCount, isWhole := parseCount(whole)
	if !isWhole || hasFraction && (len(fraction) != 1 || !hasOnly(fraction, digits)) {
		return 0, false
	}
	tenths := int64(0)
	if hasFraction {
		tenths, _ = strconv.ParseInt(fraction, 10, 64)
	}
	return wholeCount*unit + tenths*unit/10, true
}

// DeliveryState is what the last lines of a message's own log say of its delivery.
type DeliveryState int

const (
	// NotTried: the log holds no deferral.
	NotTried DeliveryState = iota
	// NoAnswer: the last deferral is one of a server that did not answer.
	NoAnswer
	// TryLater: the last deferral is one the remote server asked for.
	TryLater
	// Waiting: the last deferral is any other, and Exim tries again at its next run.
	Waiting
)

const (
	deferMark       = " defer ("
	remoteErrorMark = "SMTP error from remote mail server"
	frozenBounceLog = "*** Frozen (delivery error message)"
)

// noAnswerWords are what a deferral of a server that did not answer holds.
var noAnswerWords = []string{"Connection refused", "Connection timed out", "Network is unreachable", "No route to host"}

// ParseMessageLog reads the end of a message's own log under /var/spool/exim4/msglog: the state of
// its last deferral, and whether Exim froze it as a bounce that has nowhere to go. Exim writes
// "retry time not reached" to its main log alone, so every deferral that is no other kind is a
// message waiting for its next try.
func ParseMessageLog(logEnd string) (state DeliveryState, isFrozenBounce bool) {
	state = NotTried
	for line := range strings.Lines(logEnd) {
		switch {
		case strings.Contains(line, frozenBounceLog):
			isFrozenBounce = true
		case containsAny(line, noAnswerWords) && strings.Contains(line, deferMark):
			state = NoAnswer
		case strings.Contains(line, remoteErrorMark):
			state = TryLater
		case strings.Contains(line, deferMark):
			state = Waiting
		}
	}
	return state, isFrozenBounce
}

func containsAny(text string, words []string) bool {
	for _, word := range words {
		if strings.Contains(text, word) {
			return true
		}
	}
	return false
}
