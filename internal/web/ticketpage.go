package web

import (
	"net/http"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/messages"
)

// This file holds the page "ticket", which both sides of a ticket see: the account that sent
// it, on its Message system, and whoever answers it, on Support requests.

// TicketPage is the data of the page "ticket".
type TicketPage struct {
	// SetStatus opens or closes the ticket without a reply; no Action: this side cannot.
	SetStatus StatusChoice
	Entries   []EntryCard
	// Reply is the form a reply is written on; no Action: the ticket takes none from this side.
	Reply Form
}

// StatusChoice is the line above a ticket that sets its status without a reply.
type StatusChoice struct {
	Action  string // where it posts
	Name    string // the name the chosen status is posted under
	Options []Option
	Chosen  string // the value of the option shown as chosen
}

// EntryCard is the data of the template "entry": one text of a ticket, or a message.
type EntryCard struct {
	Author string
	Moment string
	Text   string
}

var statusOptions = []Option{
	{Value: messages.StatusOpen, Label: string(Open)},
	{Value: messages.StatusClosed, Label: string(Closed)},
}

func ticketStatus(ticket messages.Ticket) Status {
	if ticket.IsOpen {
		return Open
	}
	return Closed
}

func priorityStatus(priority messages.Priority) Status {
	switch priority {
	case messages.PriorityLow:
		return Low
	case messages.PriorityHigh:
		return High
	}
	return Medium
}

// momentText writes a moment out in the server's time zone.
func momentText(moment time.Time) string {
	return moment.In(time.Local).Format(momentLayout)
}

// ownEntryAuthor heads the entries the reader wrote itself.
const ownEntryAuthor = "You"

// entryCards turns the entries of a ticket into what the page shows for its reader.
func entryCards(entries []messages.Entry, reader accounts.Account) []EntryCard {
	var cards []EntryCard
	for _, entry := range entries {
		card := EntryCard{Author: entry.Author, Moment: momentText(entry.Written), Text: entry.Text}
		if entry.Author == reader.Username {
			card.Author = ownEntryAuthor
		}
		cards = append(cards, card)
	}
	return cards
}

// replyField is the box a reply is written in; typed is what it holds.
func replyField(typed string) Field {
	return Field{Kind: Textarea, Name: messages.FieldMessage, Label: "Message", Value: typed, Required: true, Rows: 6}
}

// showTicket shows a ticket below the list it was opened from.
func showTicket(w http.ResponseWriter, r *http.Request, status int, actor accounts.Account, level accounts.Level, list Link, ticket messages.Ticket, content TicketPage) {
	content.Entries = entryCards(ticket.Entries, actor)
	showInFrame(w, r, status, actor, level, "ticket", Page{
		Title:       ticket.Subject,
		TitleLabel:  ticketStatus(ticket),
		Description: "Ticket " + numberText(ticket.Number) + " · priority " + string(priorityStatus(ticket.Priority)),
		Breadcrumb:  []Link{levelLink(level), list},
		Content:     content,
	})
}
