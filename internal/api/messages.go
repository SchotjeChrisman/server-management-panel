package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/messages"
)

// This file holds the Message system: messages that go down the levels and cannot be answered,
// and tickets that go up to the account above and are answered there. The caller's own side:
//
//	GET    /api/v1/messages                     the messages it received, newest first
//	GET    /api/v1/messages/{number}            one, which then counts as read
//	DELETE /api/v1/messages/{number}            delete its copy
//	GET    /api/v1/account/message-copies       where a copy of every message is mailed to
//	PUT    /api/v1/account/message-copies       mail them elsewhere, or not at all
//	GET    /api/v1/tickets                      its open tickets; ?closed=true the closed ones
//	POST   /api/v1/tickets                      send a ticket to the account above
//	GET    /api/v1/tickets/{number}             one, with its entries
//	POST   /api/v1/tickets/{number}/replies     reply to it
//	GET    /api/v1/support                      whether the account above takes tickets
//
// The side that answers, at Admin and Reseller level, with /api/v1/admin/support:
//
//	GET    /api/v1/admin/support/tickets                    the open tickets; ?closed=true the closed ones
//	GET    /api/v1/admin/support/tickets/{number}           one, with its entries
//	POST   /api/v1/admin/support/tickets/{number}/replies   answer it, leaving it open or closed
//	PATCH  /api/v1/admin/support/tickets/{number}           open or close it
//	GET    /api/v1/admin/support/options                    the ticket options
//	PUT    /api/v1/admin/support/options                    keep other ticket options
//
// And under the base of each set of accounts, POST {base}/messages sends a message to some of them.
// Opening a message or a ticket counts it as seen, but not for somebody who works as the account.
// A number the caller has nothing of answers 403.

// supportBases are where tickets are answered, by level.
var supportBases = map[accounts.Level]string{
	accounts.LevelAdmin:    "/api/v1/admin/support",
	accounts.LevelReseller: "/api/v1/reseller/support",
}

func (api *handler) addMessageRoutes() {
	api.addOwnMessageRoutes()
	api.addOwnTicketRoutes()
	for _, level := range []accounts.Level{accounts.LevelAdmin, accounts.LevelReseller} {
		api.addSupportRoutes(level, supportBases[level])
	}
	for _, set := range accountSets {
		api.addSendMessageRoute(set)
	}
}

func (api *handler) addOwnMessageRoutes() {
	api.add(route{
		method: http.MethodGet, path: "/api/v1/messages", level: accounts.LevelUser,
		summary: "List the messages the caller received, newest first, without their text.",
		status:  http.StatusOK, answer: MessageList{}, serve: plain(api.listMessages),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/messages/{number}", level: accounts.LevelUser,
		summary: "Show one message the caller received, with its text. It then counts as read, unless the caller works as the account.",
		status:  http.StatusOK, answer: Message{}, serve: plain(api.showMessage),
	})
	api.add(route{
		method: http.MethodDelete, path: "/api/v1/messages/{number}", level: accounts.LevelUser,
		activity: activityPhrase{what: "Delete message", when: fromActingCaller}, data: addsNoData,
		summary: "Delete the caller's copy of a message.",
		status:  http.StatusNoContent, serve: plain(api.deleteMessage),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/account/message-copies", level: accounts.LevelUser,
		summary: "Show whether a copy of every message and ticket entry the caller gets is mailed, and to which address.",
		status:  http.StatusOK, answer: MessageCopies{}, serve: plain(api.showMessageCopies),
	})
	api.add(route{
		method: http.MethodPut, path: "/api/v1/account/message-copies", level: accounts.LevelUser,
		activity: activityPhrase{what: "Save the copy address", when: fromActingCaller}, data: addsNoData,
		summary: "Set whether a copy of every message is mailed, and to which address; the address may stay while copies are off.",
		status:  http.StatusOK, answer: MessageCopies{}, serve: takes(api.saveMessageCopies),
	})
}

func (api *handler) addOwnTicketRoutes() {
	api.add(route{
		method: http.MethodGet, path: "/api/v1/tickets", level: accounts.LevelUser,
		summary: "List the caller's own open tickets, newest first; with ?closed=true the closed ones.",
		status:  http.StatusOK, answer: TicketList{}, serve: plain(api.listOwnTickets),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/tickets", level: accounts.LevelUser,
		activity: activityPhrase{what: "Create a ticket", when: fromActingCaller}, data: addsNoData,
		summary: "Send a ticket to the account above: an admin's reseller or the reseller of a user. An admin has nobody above it.",
		status:  http.StatusCreated, answer: Ticket{}, serve: takes(api.createTicket),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/tickets/{number}", level: accounts.LevelUser,
		summary: "Show one of the caller's own tickets with its entries.",
		status:  http.StatusOK, answer: Ticket{}, serve: plain(api.showOwnTicket),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/tickets/{number}/replies", level: accounts.LevelUser,
		activity: activityPhrase{what: "Reply to ticket", when: fromActingCaller}, data: addsNoData,
		summary: "Reply to one of the caller's own open tickets.",
		status:  http.StatusCreated, answer: Ticket{}, serve: takes(api.replyToOwnTicket),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/support", level: accounts.LevelUser,
		summary: "Show whether the account above takes tickets, and its text while it does not.",
		status:  http.StatusOK, answer: SupportAbove{}, serve: plain(api.showSupportAbove),
	})
}

func (api *handler) addSupportRoutes(level accounts.Level, base string) {
	one := base + "/tickets/{number}"
	serve := func(handle func(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level)) func(http.ResponseWriter, *http.Request, caller) {
		return func(w http.ResponseWriter, r *http.Request, from caller) { handle(w, r, from, level) }
	}
	api.add(route{
		method: http.MethodGet, path: base + "/tickets", level: level,
		summary: "List the open tickets the caller answers at this level, newest first; with ?closed=true the closed ones.",
		status:  http.StatusOK, answer: TicketList{}, serve: plain(serve(api.listTicketsToAnswer)),
	})
	api.add(route{
		method: http.MethodGet, path: one, level: level,
		summary: "Show one ticket the caller answers at this level, with its entries.",
		status:  http.StatusOK, answer: Ticket{}, serve: plain(serve(api.showTicketToAnswer)),
	})
	api.add(route{
		method: http.MethodPost, path: one + "/replies", level: level,
		activity: activityPhrase{what: "Answer ticket", when: fromActingCaller},
		summary:  "Answer a ticket, and leave it open or closed.",
		status:   http.StatusCreated, answer: Ticket{}, serve: takes(func(w http.ResponseWriter, r *http.Request, from caller, body TicketAnswer) {
			api.answerTicket(w, r, from, level, body)
		}),
	})
	api.add(route{
		method: http.MethodPatch, path: one, level: level,
		activity: activityPhrase{what: "Set the status of ticket", when: fromActingCaller},
		summary:  "Open or close a ticket without an answer.",
		status:   http.StatusOK, answer: Ticket{}, serve: takes(func(w http.ResponseWriter, r *http.Request, from caller, body TicketStatus) {
			api.setTicketStatus(w, r, from, level, body)
		}),
	})
	api.add(route{
		method: http.MethodGet, path: base + "/options", level: level,
		summary: "Show whether the caller takes tickets at this level, its text while it does not, and where copies of its messages go.",
		status:  http.StatusOK, answer: SupportOptions{}, serve: plain(serve(api.showSupportOptions)),
	})
	api.add(route{
		method: http.MethodPut, path: base + "/options", level: level,
		activity: activityPhrase{what: "Save the ticket options", when: fromActingCaller},
		summary:  "Keep other ticket options, and where copies of the caller's messages go.",
		status:   http.StatusOK, answer: SupportOptions{}, serve: takes(func(w http.ResponseWriter, r *http.Request, from caller, body SupportOptions) {
			api.saveSupportOptions(w, r, from, level, body)
		}),
	})
}

func (api *handler) addSendMessageRoute(set accountSet) {
	role := string(set.role)
	api.add(route{
		method: http.MethodPost, path: set.base + "/messages", level: set.level,
		activity: activityPhrase{what: "Send a message to " + role + "s", when: fromActingCaller},
		summary:  "Send one message to the " + role + "s named in to, each of them finished and reached at this level. One name outside that refuses the whole request.",
		status:   http.StatusNoContent, serve: takes(handleBody(set, api.sendMessage)),
	})
}

// Message is a message the caller received. The text is left out of a list.
type Message struct {
	Number  int64     `json:"number"`
	Subject string    `json:"subject"`
	Sender  string    `json:"sender"`
	Sent    time.Time `json:"sent"`
	Text    string    `json:"text,omitempty"`
}

// MessageList is the answer of the list of messages.
type MessageList struct {
	Messages []Message `json:"messages"`
}

// Stored returns the message as the messages package holds it, which the pages show.
func (message Message) Stored() messages.Received {
	return messages.Received{Number: message.Number, Subject: message.Subject, Sender: message.Sender, Sent: message.Sent, Text: message.Text}
}

func messageOf(received messages.Received) Message {
	return Message{Number: received.Number, Subject: received.Subject, Sender: received.Sender, Sent: received.Sent.UTC(), Text: received.Text}
}

// MessageCopies is where copies of the caller's messages are mailed: to Address while IsOn.
type MessageCopies struct {
	IsOn    bool   `json:"copy_enabled"`
	Address string `json:"copy_address"`
}

// Ticket is a ticket as either of its sides sees it. Replies counts the entries after the first;
// a list leaves the entries out.
type Ticket struct {
	Number   int64         `json:"number"`
	Subject  string        `json:"subject"`
	Priority string        `json:"priority"`
	Sender   string        `json:"sender"`
	IsOpen   bool          `json:"is_open"`
	Replies  int           `json:"replies"`
	Entries  []TicketEntry `json:"entries,omitempty"`
}

// TicketEntry is one text of a ticket.
type TicketEntry struct {
	Author  string    `json:"author"`
	Written time.Time `json:"written"`
	Text    string    `json:"text"`
}

// TicketList is the answer of a list of tickets.
type TicketList struct {
	Tickets []Ticket `json:"tickets"`
}

// Stored returns the ticket as the messages package holds it, which the pages show.
func (ticket Ticket) Stored() messages.Ticket {
	stored := messages.Ticket{
		Number: ticket.Number, Subject: ticket.Subject, Priority: messages.Priority(ticket.Priority),
		Sender: ticket.Sender, IsOpen: ticket.IsOpen, Replies: ticket.Replies,
	}
	for _, entry := range ticket.Entries {
		stored.Entries = append(stored.Entries, messages.Entry{Author: entry.Author, Written: entry.Written, Text: entry.Text})
	}
	return stored
}

func ticketOf(stored messages.Ticket) Ticket {
	ticket := Ticket{
		Number: stored.Number, Subject: stored.Subject, Priority: string(stored.Priority),
		Sender: stored.Sender, IsOpen: stored.IsOpen, Replies: stored.Replies,
	}
	for _, entry := range stored.Entries {
		ticket.Entries = append(ticket.Entries, TicketEntry{Author: entry.Author, Written: entry.Written.UTC(), Text: entry.Text})
	}
	return ticket
}

func ticketListOf(stored []messages.Ticket) TicketList {
	list := TicketList{Tickets: []Ticket{}}
	for _, ticket := range stored {
		list.Tickets = append(list.Tickets, ticketOf(ticket))
	}
	return list
}

// Draft is a message or a new ticket as it is written: priority is low, medium or high.
type Draft struct {
	Priority string `json:"priority"`
	Subject  string `json:"subject"`
	Message  string `json:"message"`
}

func (draft Draft) stored() messages.Draft {
	return messages.Draft{Priority: draft.Priority, Subject: draft.Subject, Text: draft.Message}
}

// MessageToAccounts is the body that sends a message to the accounts named in To.
type MessageToAccounts struct {
	To       []string `json:"to"`
	Priority string   `json:"priority"`
	Subject  string   `json:"subject"`
	Message  string   `json:"message"`
}

// Reply is the body of a reply to one's own ticket.
type Reply struct {
	Message string `json:"message"`
}

// TicketAnswer is the body of an answer to a ticket; status is open or closed.
type TicketAnswer struct {
	Message string `json:"message"`
	Status  string `json:"status"`
}

// TicketStatus is the body that opens or closes a ticket: open or closed.
type TicketStatus struct {
	Status string `json:"status"`
}

// SupportAbove is whether the account above takes tickets, and what it shows while it does not.
type SupportAbove struct {
	TicketsEnabled bool   `json:"tickets_enabled"`
	TextWhenOff    string `json:"text_when_off"`
}

// SupportOptions is the Ticket options card: whether the caller takes tickets at the level, its
// text while it does not, and where copies of the caller's own messages are mailed.
type SupportOptions struct {
	TicketsEnabled bool   `json:"tickets_enabled"`
	TextWhenOff    string `json:"text_when_off"`
	CopyEnabled    bool   `json:"copy_enabled"`
	CopyAddress    string `json:"copy_address"`
}

// numberIn returns the number in the path, or false for one that is no number of a row.
func numberIn(r *http.Request) (int64, bool) {
	number, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	return number, err == nil && number > 0
}

// countsAsSeen says whether what the caller opens counts as seen by the account. Not when
// somebody works as it, and not for a read token or a HEAD request, which change nothing (Chris,
// 2026-12-14).
func countsAsSeen(r *http.Request, from caller) bool {
	return !from.isActing() && from.token.Can != apitokens.CanRead && r.Method != http.MethodHead
}

func (api *handler) listMessages(w http.ResponseWriter, r *http.Request, from caller) {
	received, err := api.messages.Received(r.Context(), from.account)
	if err != nil {
		fail(w, err)
		return
	}
	list := MessageList{Messages: []Message{}}
	for _, message := range received {
		list.Messages = append(list.Messages, messageOf(message))
	}
	answer(w, http.StatusOK, list)
}

func (api *handler) showMessage(w http.ResponseWriter, r *http.Request, from caller) {
	number, isNumber := numberIn(r)
	if !isNumber {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	message, err := api.messages.Open(r.Context(), from.account, number, countsAsSeen(r, from))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, messageOf(message))
}

func (api *handler) deleteMessage(w http.ResponseWriter, r *http.Request, from caller) {
	number, isNumber := numberIn(r)
	if !isNumber {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	// Opening without counting it as read finds whether the caller has a copy.
	if _, err := api.messages.Open(r.Context(), from.account, number, false); err != nil {
		answerServiceError(w, err)
		return
	}
	if err := api.messages.DeleteReceived(r.Context(), from.account, []int64{number}); err != nil {
		fail(w, err)
		return
	}
	answerNothing(w)
}

func (api *handler) showMessageCopies(w http.ResponseWriter, r *http.Request, from caller) {
	copyTo, err := api.messages.CopyAddress(r.Context(), from.account)
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, http.StatusOK, MessageCopies{IsOn: copyTo.IsOn, Address: copyTo.Address})
}

func (api *handler) saveMessageCopies(w http.ResponseWriter, r *http.Request, from caller, body MessageCopies) {
	if err := api.messages.SetCopyAddress(r.Context(), from.account, messages.CopyAddress{IsOn: body.IsOn, Address: body.Address}); err != nil {
		answerServiceError(w, err)
		return
	}
	api.showMessageCopies(w, r, from)
}

// wantsClosed says whether a list of tickets is asked for the closed ones.
func wantsClosed(r *http.Request) bool {
	return r.URL.Query().Get("closed") == "true"
}

func (api *handler) listOwnTickets(w http.ResponseWriter, r *http.Request, from caller) {
	tickets, err := api.messages.OwnTickets(r.Context(), from.account, wantsClosed(r))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, ticketListOf(tickets))
}

func (api *handler) createTicket(w http.ResponseWriter, r *http.Request, from caller, body Draft) {
	number, err := api.messages.CreateTicket(r.Context(), from.account, body.stored())
	if err != nil {
		answerServiceError(w, err)
		return
	}
	api.answerOwnTicket(w, r, from, number, http.StatusCreated)
}

// answerOwnTicket answers with one of the caller's own tickets as it stands now.
func (api *handler) answerOwnTicket(w http.ResponseWriter, r *http.Request, from caller, number int64, status int) {
	ticket, err := api.messages.OwnTicket(r.Context(), from.account, number, countsAsSeen(r, from))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, status, ticketOf(ticket))
}

func (api *handler) showOwnTicket(w http.ResponseWriter, r *http.Request, from caller) {
	number, isNumber := numberIn(r)
	if !isNumber {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	api.answerOwnTicket(w, r, from, number, http.StatusOK)
}

func (api *handler) replyToOwnTicket(w http.ResponseWriter, r *http.Request, from caller, body Reply) {
	number, isNumber := numberIn(r)
	if !isNumber {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	if err := api.messages.Reply(r.Context(), from.account, number, body.Message); err != nil {
		answerServiceError(w, err)
		return
	}
	api.answerOwnTicket(w, r, from, number, http.StatusCreated)
}

func (api *handler) showSupportAbove(w http.ResponseWriter, r *http.Request, from caller) {
	options, err := api.messages.OptionsAbove(r.Context(), from.account)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, SupportAbove{TicketsEnabled: options.IsEnabled, TextWhenOff: options.TextWhenOff})
}

func (api *handler) listTicketsToAnswer(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level) {
	tickets, err := api.messages.TicketsToAnswer(r.Context(), from.account, level, wantsClosed(r))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, ticketListOf(tickets))
}

// answerTicketToAnswer answers with a ticket the caller answers at this level, as it stands now.
func (api *handler) answerTicketToAnswer(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level, number int64, status int) {
	ticket, err := api.messages.TicketToAnswer(r.Context(), from.account, level, number, countsAsSeen(r, from))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, status, ticketOf(ticket))
}

func (api *handler) showTicketToAnswer(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level) {
	number, isNumber := numberIn(r)
	if !isNumber {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	api.answerTicketToAnswer(w, r, from, level, number, http.StatusOK)
}

func (api *handler) answerTicket(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level, body TicketAnswer) {
	number, isNumber := numberIn(r)
	if !isNumber {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	if err := api.messages.Answer(r.Context(), from.account, level, number, body.Message, body.Status); err != nil {
		answerServiceError(w, err)
		return
	}
	api.answerTicketToAnswer(w, r, from, level, number, http.StatusCreated)
}

func (api *handler) setTicketStatus(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level, body TicketStatus) {
	number, isNumber := numberIn(r)
	if !isNumber {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	if err := api.messages.SetStatus(r.Context(), from.account, level, number, body.Status); err != nil {
		answerServiceError(w, err)
		return
	}
	api.answerTicketToAnswer(w, r, from, level, number, http.StatusOK)
}

func (api *handler) showSupportOptions(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level) {
	options, err := api.messages.Options(r.Context(), from.account, level)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	copyTo, err := api.messages.CopyAddress(r.Context(), from.account)
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, http.StatusOK, SupportOptions{
		TicketsEnabled: options.IsEnabled, TextWhenOff: options.TextWhenOff, CopyEnabled: copyTo.IsOn, CopyAddress: copyTo.Address,
	})
}

func (api *handler) saveSupportOptions(w http.ResponseWriter, r *http.Request, from caller, level accounts.Level, body SupportOptions) {
	form := messages.OptionsForm{
		Options: messages.Options{IsEnabled: body.TicketsEnabled, TextWhenOff: body.TextWhenOff},
		Copy:    messages.CopyAddress{IsOn: body.CopyEnabled, Address: body.CopyAddress},
	}
	if err := api.messages.SetOptions(r.Context(), from.account, level, form); err != nil {
		answerServiceError(w, err)
		return
	}
	api.showSupportOptions(w, r, from, level)
}

// TooManyMessagesText refuses a message from a sender that sent too many in the last day.
const TooManyMessagesText = "You have sent 100 messages in the last 24 hours. Wait before you send another."

// sendMessage sends one message to the accounts of the set the body names. A name of another role
// refuses the whole request, as one the caller does not reach.
func (api *handler) sendMessage(w http.ResponseWriter, r *http.Request, from caller, set accountSet, body MessageToAccounts) {
	recipients, err := api.messages.Recipients(r.Context(), from.account, set.level, body.To)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	for _, recipient := range recipients {
		if recipient.Role != set.role {
			answerServiceError(w, accounts.ErrNotAllowed)
			return
		}
	}
	draft := Draft{Priority: body.Priority, Subject: body.Subject, Message: body.Message}.stored()
	err = api.messages.Send(r.Context(), from.account, set.level, body.To, draft)
	if errors.Is(err, messages.ErrTooMany) {
		answer(w, http.StatusTooManyRequests, ErrorAnswer{Error: TooManyMessagesText, Code: CodeTooManyMessages})
		return
	}
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answerNothing(w)
}
