package web

import (
	"net/http"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/messages"
)

// messagePages is the Message system of one level: the messages the account received, the
// tickets it sent to the account above, and the form a new ticket is written on. An account
// has it at its highest level only. Admin level has nobody above it and so no tickets.
//
// The page of one message or ticket is in onemessage.go, the ticket form in createticket.go.
type messagePages struct {
	site  *site
	level accounts.Level

	// createTicket is the form a ticket is written on; no Path: this level sends no tickets.
	createTicket Link
	// ticketsGoTo is whom that form names as the one a ticket goes to: "Support".
	ticketsGoTo string
	// ticketFormIsUnderList says that the form is a page below the Message system. Otherwise
	// it is reached from the home page.
	ticketFormIsUnderList bool
}

const messageSystemDescription = "The top of every page counts the messages still waiting."

// addRoutes registers the pages. With the Message system at /user/messages they are:
//
//	GET  /user/messages                  the tickets and the messages
//	GET  /user/messages/{number}         one message, or one of the account's own tickets
//	POST /user/messages/delete           delete the ticked messages
//	POST /user/messages/copy-address     save where copies of messages are e-mailed to
//	POST /user/messages/{number}/reply   reply to one of the account's own tickets
//
// and the ticket form at its own path, with GET and POST. The last two are there only at a
// level that sends tickets.
func (pages messagePages) addRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler {
		return pages.site.atHighestLevel(pages.level, handler)
	}
	list := pages.list().Path
	mux.Handle("GET "+list, at(pages.show))
	mux.Handle("GET "+numberPath(list, pathNumber), at(pages.showOne))
	mux.Handle("POST "+pages.deletePath(), at(pages.delete))
	mux.Handle("POST "+pages.copyAddressPath(), at(pages.saveCopyAddress))
	if pages.sendsTickets() {
		mux.Handle("POST "+pages.replyPath(pathNumber), at(pages.reply))
		mux.Handle("GET "+pages.createTicket.Path, at(pages.ticketForm))
		mux.Handle("POST "+pages.createTicket.Path, at(pages.sendTicket))
	}
}

// list is the Message system itself, as a breadcrumb names it.
func (pages messagePages) list() Link {
	return Link{Name: "Message system", Path: messageSystemPath(pages.level)}
}

func (pages messagePages) deletePath() string {
	return pages.list().Path + "/delete"
}

func (pages messagePages) copyAddressPath() string {
	return pages.list().Path + "/copy-address"
}

func (pages messagePages) sendsTickets() bool {
	return pages.createTicket.Path != ""
}

// MessageSystem is the data of the page "message-system".
type MessageSystem struct {
	// SendsTickets says that the level has the part "Your tickets".
	SendsTickets bool
	CreateTicket Link  // the button that leads to the ticket form
	OtherTickets Link  // from the open tickets to the closed ones, or back
	Tickets      Table // the account's own tickets

	Messages    Table  // the messages it received, with a tick column
	DeletePath  string // where "Delete selected" posts the ticked messages
	CopyAddress Form   // "E-mail a copy of all messages to"
}

// closed=1 in its address asks a list of tickets for the closed ones in place of the open ones.
const (
	paramClosed = "closed"
	closedOnly  = "1"
)

// wantsClosed says whether the address of a request asks for the closed tickets.
func wantsClosed(r *http.Request) bool {
	return r.Method == http.MethodGet && r.URL.Query().Get(paramClosed) == closedOnly
}

func (pages messagePages) show(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	var copies api.MessageCopies
	if err := pages.site.callAPI(r, http.MethodGet, messageCopiesAPIPath, nil, &copies); err != nil {
		answerServiceError(w, err)
		return
	}
	pages.showWith(w, r, actor, http.StatusOK, pages.copyAddressForm(messages.CopyAddress{IsOn: copies.IsOn, Address: copies.Address}))
}

// The API's own side of the Message system.
const (
	messagesAPIPath      = "/api/v1/messages"
	messageCopiesAPIPath = "/api/v1/account/message-copies"
	ticketsAPIPath       = "/api/v1/tickets"
)

// received returns the messages the actor received, as the API lists them.
func (site *site) received(r *http.Request) ([]messages.Received, error) {
	var list api.MessageList
	if err := site.callAPI(r, http.MethodGet, messagesAPIPath, nil, &list); err != nil {
		return nil, err
	}
	var received []messages.Received
	for _, message := range list.Messages {
		received = append(received, message.Stored())
	}
	return received, nil
}

// ticketsAt returns the tickets of a list of the API: the open ones, or those wantsClosed asks for.
func (site *site) ticketsAt(r *http.Request, path string) ([]messages.Ticket, error) {
	if wantsClosed(r) {
		path += "?closed=true"
	}
	var list api.TicketList
	if err := site.callAPI(r, http.MethodGet, path, nil, &list); err != nil {
		return nil, err
	}
	var tickets []messages.Ticket
	for _, ticket := range list.Tickets {
		tickets = append(tickets, ticket.Stored())
	}
	return tickets, nil
}

// showWith shows the Message system with this copy-address form: the stored choice, or after
// a refused request what was typed and what was wrong with it.
func (pages messagePages) showWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, copyAddress Form) {
	received, err := pages.site.received(r)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	content := MessageSystem{
		Messages:    pages.messagesTable(received),
		DeletePath:  pages.deletePath(),
		CopyAddress: copyAddress,
	}
	if pages.sendsTickets() {
		tickets, err := pages.site.ticketsAt(r, ticketsAPIPath)
		if err != nil {
			answerServiceError(w, err)
			return
		}
		content.SendsTickets = true
		content.CreateTicket = Link{Name: "Create a ticket", Path: pages.createTicket.Path}
		content.OtherTickets = otherTicketsLink(r, pages.list().Path)
		content.Tickets = pages.ticketsTable(tickets)
	}
	showInFrame(w, r, status, actor, pages.level, "message-system", Page{
		Title:       pages.list().Name,
		Description: messageSystemDescription,
		Breadcrumb:  []Link{levelLink(pages.level)},
		Content:     content,
	})
}

// otherTicketsLink leads from a list of open tickets to the closed ones, and from those back.
func otherTicketsLink(r *http.Request, listPath string) Link {
	if wantsClosed(r) {
		return Link{Name: "View open tickets", Path: listPath}
	}
	return Link{Name: "View closed tickets", Path: listPath + "?" + paramClosed + "=" + closedOnly}
}

func (pages messagePages) ticketsTable(tickets []messages.Ticket) Table {
	table := Table{
		Label:   "Your tickets",
		Columns: []Column{{Title: "Ticket"}, {Title: "Subject"}, {Title: "Replies"}, {Title: columnStatus}},
	}
	for _, ticket := range tickets {
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: numberText(ticket.Number)},
			{Text: ticket.Subject, Path: numberPath(pages.list().Path, addressNumber(ticket.Number))},
			{Text: strconv.Itoa(ticket.Replies)},
			{Status: ticketStatus(ticket)},
		}})
	}
	return table
}

func (pages messagePages) messagesTable(received []messages.Received) Table {
	table := Table{
		Label:   "Messages",
		Form:    tickedRowsForm,
		Columns: []Column{{Title: "Message"}, {Title: "Subject"}, {Title: "From"}, {Title: "Received"}},
	}
	for _, message := range received {
		table.Rows = append(table.Rows, Row{
			Key: addressNumber(message.Number),
			Cells: []Cell{
				{Text: numberText(message.Number)},
				{Text: message.Subject, Path: numberPath(pages.list().Path, addressNumber(message.Number))},
				{Text: message.Sender},
				{Text: momentText(message.Sent)},
			},
		})
	}
	return table
}

// delete removes the account's own copies of the ticked messages, one request each. A tick that
// is no number names no message, like a number the account has no copy of: nothing happens for it.
func (pages messagePages) delete(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	received, err := pages.site.received(r)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	for _, message := range received {
		if !slices.Contains(ticked, addressNumber(message.Number)) {
			continue
		}
		if err := pages.site.callAPI(r, http.MethodDelete, numberPath(messagesAPIPath, addressNumber(message.Number)), nil, nil); err != nil {
			answerServiceError(w, err)
			return
		}
	}
	if len(ticked) == 0 {
		// Nothing was ticked, so nothing happened that a notice could tell of.
		http.Redirect(w, r, pages.list().Path, http.StatusSeeOther)
		return
	}
	sendOnWithNotice(w, r, pages.list().Path, noticeMessagesDeleted)
}

func (pages messagePages) copyAddressForm(copyTo messages.CopyAddress) Form {
	return Form{Action: pages.copyAddressPath(), Submit: "Save", Fields: copyAddressFields(copyTo, pages.site.mail.HasHostname())}
}

func (pages messagePages) saveCopyAddress(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := readCopyAddress(r)
	err := pages.site.callAPI(r, http.MethodPut, messageCopiesAPIPath, api.MessageCopies{IsOn: typed.IsOn, Address: typed.Address}, nil)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showWith(w, r, actor, statusRefusedForm, pages.copyAddressForm(typed).withError(fieldError))
		}
		return
	}
	sendOnWithNotice(w, r, pages.list().Path, noticeCopyAddressSaved)
}
