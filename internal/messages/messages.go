// Package messages holds the Message system: messages that go down the levels and cannot be
// answered, and tickets that go up to the account above and are answered there.
//
// Where what is:
//
//	messages.go     the tables, the service and what a typed message must be
//	send.go         sending a message to accounts below
//	received.go     what a recipient does with its copy: list, open, delete
//	tickets.go      a ticket seen from either side: list, open, add an entry
//	ownticket.go    the side that sent the ticket
//	support.go      the side that answers it
//	options.go      whether tickets are taken, and the text shown while they are not
//	offtext.go      the links in that text
//	copyaddress.go  the address a copy of every message is to go to
//	copies.go       mailing those copies
//	waiting.go      the count of what waits for an account
package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/plaintext"
)

// Schema holds the tables of this package, for accounts.UpgradeSchema.
//
// A message and a ticket are both a row of messages, so one counter numbers them and never gives
// a number twice. A ticket is the row with a ticket_sender. It goes with that account, and its
// answerer is the account that answers it: nobody for the ticket of a reseller, which the admins
// answer together. A message is kept alive by the copies of its recipients: the trigger removes
// it with the last one, also when that copy goes because its account does.
const Schema = `
CREATE TABLE messages (
	number           INTEGER PRIMARY KEY AUTOINCREMENT,
	subject          TEXT NOT NULL,
	priority         TEXT NOT NULL CHECK (priority IN ('low', 'medium', 'high')),
	sender           TEXT NOT NULL,
	sent             INTEGER NOT NULL,
	is_welcome       INTEGER NOT NULL,
	entries          INTEGER NOT NULL,
	ticket_sender    TEXT REFERENCES accounts (username) ON DELETE CASCADE,
	answerer         TEXT REFERENCES accounts (username) ON DELETE CASCADE,
	is_open          INTEGER NOT NULL,
	seen_by_sender   INTEGER NOT NULL,
	seen_by_answerer INTEGER NOT NULL
) STRICT;
CREATE INDEX messages_by_sender ON messages (sender);
CREATE INDEX messages_by_ticket_sender ON messages (ticket_sender);
CREATE INDEX messages_by_answerer ON messages (answerer);

CREATE TABLE message_entries (
	number   INTEGER NOT NULL REFERENCES messages (number) ON DELETE CASCADE,
	position INTEGER NOT NULL,
	author   TEXT NOT NULL,
	written  INTEGER NOT NULL,
	text     TEXT NOT NULL,
	PRIMARY KEY (number, position)
) STRICT;

CREATE TABLE message_copies (
	number    INTEGER NOT NULL REFERENCES messages (number) ON DELETE CASCADE,
	recipient TEXT NOT NULL REFERENCES accounts (username) ON DELETE CASCADE,
	is_read   INTEGER NOT NULL,
	PRIMARY KEY (number, recipient)
) STRICT;
CREATE INDEX message_copies_by_recipient ON message_copies (recipient);

CREATE TRIGGER message_goes_with_its_last_copy AFTER DELETE ON message_copies
BEGIN
	DELETE FROM messages WHERE number = OLD.number
		AND NOT EXISTS (SELECT 1 FROM message_copies WHERE number = OLD.number);
END;
` + optionsSchema + copyAddressSchema

// Priority is how urgent a message or a ticket is.
type Priority string

const (
	PriorityLow    Priority = "low"
	PriorityMedium Priority = "medium"
	PriorityHigh   Priority = "high"
)

// Names of form fields, as accounts.FieldError.Field carries them.
const (
	FieldPriority = "priority"
	FieldSubject  = "subject"
	FieldMessage  = "message"
)

// ErrTooMany means the sender already has MaxMessagesADay messages of the last day stored.
var ErrTooMany = errors.New("too many messages in one day")

const (
	// MaxMessagesADay is how many messages of one sender from the last 24 hours the database
	// holds, whatever the number of their recipients.
	MaxMessagesADay = 100
	// MaxOpenTickets is how many open tickets one sender has at most.
	MaxOpenTickets = 20
	// MaxEntries is how many entries one ticket takes, the first one included.
	MaxEntries = 200
)

var (
	subjectRule = plaintext.Rule{MinLength: 1, MaxLength: 200}
	textRule    = plaintext.Rule{MinLength: 1, MaxLength: 5000, SeveralLines: true}
)

// Service is what the pages call. Like the account service it answers with one of three kinds of
// error: an *accounts.FieldError to show in the form, accounts.ErrNotAllowed (also for a number
// that does not exist), or anything else, which is a failure of the panel itself. Send can also
// answer ErrTooMany.
type Service struct {
	database *sql.DB
	accounts *accounts.Store
	now      func() time.Time
	// copies mails the copies; nil until CallToMailCopies, and then none is mailed.
	copies *copyMailer

	// changes is held by every method that looks at what is stored and then writes, so two
	// requests cannot both pass a limit.
	changes sync.Mutex
}

// New builds the service on the panel's database. now is the clock.
func New(database *sql.DB, store *accounts.Store, now func() time.Time) *Service {
	return &Service{database: database, accounts: store, now: now}
}

// Draft is the form of a message or of a new ticket as it was sent.
type Draft struct {
	Priority string
	Subject  string
	Text     string
}

// checkedDraft is a draft that passed the rules, as it is stored.
type checkedDraft struct {
	priority Priority
	subject  string
	text     string
}

func (draft Draft) check() (checkedDraft, error) {
	priority, err := parsePriority(draft.Priority)
	if err != nil {
		return checkedDraft{}, err
	}
	subject, err := subjectRule.Check(draft.Subject)
	if err != nil {
		return checkedDraft{}, &accounts.FieldError{Field: FieldSubject, Message: err.Error()}
	}
	text, err := checkText(draft.Text)
	if err != nil {
		return checkedDraft{}, err
	}
	return checkedDraft{priority: priority, subject: subject, text: text}, nil
}

// parsePriority takes the priority a form names. A form that names none is refused like one
// that names another word: the form always sends one, so a request without it is not the form.
func parsePriority(typed string) (Priority, error) {
	switch priority := Priority(typed); priority {
	case PriorityLow, PriorityMedium, PriorityHigh:
		return priority, nil
	}
	return "", &accounts.FieldError{Field: FieldPriority, Message: "Choose low, medium or high."}
}

// checkText applies the text rule to a message, a ticket or a reply.
func checkText(typed string) (string, error) {
	text, err := textRule.Check(typed)
	if err != nil {
		return "", &accounts.FieldError{Field: FieldMessage, Message: err.Error()}
	}
	return text, nil
}

// Entry is one text of a ticket.
type Entry struct {
	Author  string
	Written time.Time
	Text    string
}

// newRow is a row of messages about to be written, with its first entry.
type newRow struct {
	draft     checkedDraft
	sender    string
	isWelcome bool
	// A ticket only: who sent it and who answers it.
	isTicket bool
	answerer sql.NullString
}

// insert writes the row and its first entry and returns the number it got. A ticket starts
// open, seen by its sender and not by the side that answers.
func (service *Service) insert(ctx context.Context, transaction *sql.Tx, row newRow) (number int64, err error) {
	var ticketSender sql.NullString
	if row.isTicket {
		ticketSender = sql.NullString{String: row.sender, Valid: true}
	}
	now := service.now().Unix()
	const insertRow = `INSERT INTO messages (subject, priority, sender, sent, is_welcome, entries,
			ticket_sender, answerer, is_open, seen_by_sender, seen_by_answerer)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, 1, 0)`
	result, err := transaction.ExecContext(ctx, insertRow,
		row.draft.subject, string(row.draft.priority), row.sender, now, row.isWelcome, ticketSender, row.answerer, row.isTicket)
	if err != nil {
		return 0, err
	}
	number, err = result.LastInsertId()
	if err != nil {
		return 0, err
	}
	const insertEntry = "INSERT INTO message_entries (number, position, author, written, text) VALUES (?, 1, ?, ?, ?)"
	if _, err := transaction.ExecContext(ctx, insertEntry, number, row.sender, now, row.draft.text); err != nil {
		return 0, err
	}
	return number, nil
}

// inTransaction runs write so that all of its statements happen or none.
func (service *Service) inTransaction(ctx context.Context, what string, write func(transaction *sql.Tx) error) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	defer transaction.Rollback()

	if err := write(transaction); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func momentOf(unixSeconds int64) time.Time {
	return time.Unix(unixSeconds, 0)
}
