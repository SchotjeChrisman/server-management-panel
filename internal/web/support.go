package web

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/messages"
)

// supportPages is Support requests of one level: the tickets of the accounts below, each with
// its page to answer it, and the ticket options. It goes by level like every other page: an
// admin answers the resellers' tickets at Admin level and those of its own users at Reseller
// level.
type supportPages struct {
	site  *site
	level accounts.Level
	// sender is what the accounts whose tickets are answered here are called: "Reseller".
	sender string
}

// addRoutes registers the pages. At Admin level they are:
//
//	GET  /admin/support                   the tickets and the ticket options
//	GET  /admin/support/{number}          one ticket
//	POST /admin/support/{number}/reply    answer it, and leave it open or closed
//	POST /admin/support/{number}/status   open or close it without an answer
//	POST /admin/support/options           save the ticket options
func (pages supportPages) addRoutes(mux *http.ServeMux) {
	// The pages call the API, which writes the Activity log.
	at := func(handler levelHandler) http.Handler {
		return pages.site.through(pages.level, handler)
	}
	mux.Handle("GET "+pages.list().Path, at(pages.show))
	mux.Handle("GET "+pages.ticketPath(pathNumber), at(pages.showTicket))
	mux.Handle("POST "+pages.replyPath(pathNumber), at(pages.reply))
	mux.Handle("POST "+pages.statusPath(pathNumber), at(pages.setStatus))
	mux.Handle("POST "+pages.optionsPath(), at(pages.saveOptions))
}

// list is Support requests itself, as the home page and a breadcrumb name it.
func (pages supportPages) list() Link {
	return Link{Name: "Support requests", Path: levelLink(pages.level).Path + "/support"}
}

func (pages supportPages) ticketPath(number string) string {
	return numberPath(pages.list().Path, number)
}

func (pages supportPages) replyPath(number string) string {
	return pages.ticketPath(number) + "/reply"
}

func (pages supportPages) statusPath(number string) string {
	return pages.ticketPath(number) + "/status"
}

// apiPath is where the API has the tickets of this level, or the one of this number.
func (pages supportPages) apiPath(number ...int64) string {
	path := supportAPIBase(pages.level) + "/tickets"
	for _, one := range number {
		path = numberPath(path, addressNumber(one))
	}
	return path
}

// supportAPIBase is where the API has Support requests of this level.
func supportAPIBase(level accounts.Level) string {
	return "/api/v1/" + string(level) + "/support"
}

func (pages supportPages) optionsPath() string {
	return pages.list().Path + "/options"
}

// Support is the data of the page "support".
type Support struct {
	Toolbar Toolbar
	Table   Table
	Options Form // the Ticket options card
}

func (pages supportPages) show(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	var options api.SupportOptions
	if err := pages.site.callAPI(r, http.MethodGet, supportAPIBase(pages.level)+"/options", nil, &options); err != nil {
		answerServiceError(w, err)
		return
	}
	pages.showWith(w, r, actor, http.StatusOK, pages.optionsForm(messages.OptionsForm{
		Options: messages.Options{IsEnabled: options.TicketsEnabled, TextWhenOff: options.TextWhenOff},
		Copy:    messages.CopyAddress{IsOn: options.CopyEnabled, Address: options.CopyAddress},
	}))
}

// showWith shows the tickets with this Ticket options form: what is stored, or after a refused
// request what was typed and what was wrong with it.
func (pages supportPages) showWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, options Form) {
	tickets, err := pages.site.ticketsAt(r, pages.apiPath())
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := pages.listView(wantsClosed(r))
	shown := list.show(list.query(r), tickets)
	table := Table{Label: pages.list().Name, Columns: shown.Columns}
	for _, ticket := range shown.Items {
		table.Rows = append(table.Rows, Row{Cells: list.cells(ticket)})
	}
	showInFrame(w, r, status, actor, pages.level, "support", Page{
		Title:      pages.list().Name,
		Breadcrumb: []Link{levelLink(pages.level)},
		Content: Support{
			Toolbar: Toolbar{Search: shown.Search, Links: []Link{otherTicketsLink(r, pages.list().Path)}, Paging: shown.Paging},
			Table:   table,
			Options: options,
		},
	})
}

// listView describes the tickets to the list view. They come newest first; the search looks at
// the subject. The list of closed tickets keeps closed=1 in every address of its own.
func (pages supportPages) listView(isOfClosed bool) list[messages.Ticket] {
	subject := func(ticket messages.Ticket) Cell {
		return Cell{Text: ticket.Subject, Path: pages.ticketPath(addressNumber(ticket.Number))}
	}
	list := list[messages.Ticket]{
		Path:        pages.list().Path,
		SearchLabel: "Find a ticket",
		SearchIn:    func(ticket messages.Ticket) string { return ticket.Subject },
		Columns: []listColumn[messages.Ticket]{
			{Key: "ticket", Title: "Ticket", Cell: func(ticket messages.Ticket) Cell { return Cell{Text: numberText(ticket.Number)} }},
			{Key: "subject", Title: "Subject", Cell: subject},
			{Key: "sender", Title: pages.sender, Cell: func(ticket messages.Ticket) Cell { return Cell{Text: ticket.Sender} }},
			{
				Key: "replies", Title: "Replies",
				Cell:    func(ticket messages.Ticket) Cell { return Cell{Text: strconv.Itoa(ticket.Replies)} },
				Compare: func(a, b messages.Ticket) int { return cmp.Compare(a.Replies, b.Replies) },
			},
			{Key: "status", Title: columnStatus, Cell: func(ticket messages.Ticket) Cell { return Cell{Status: ticketStatus(ticket)} }},
			{
				Key: "priority", Title: "Priority",
				Cell:    func(ticket messages.Ticket) Cell { return Cell{Status: priorityStatus(ticket.Priority)} },
				Compare: func(a, b messages.Ticket) int { return cmp.Compare(priorityRank(a.Priority), priorityRank(b.Priority)) },
			},
		},
	}
	if isOfClosed {
		list.Always = []HiddenField{{Name: paramClosed, Value: closedOnly}}
	}
	return list
}

// priorityRank orders the priorities from low to high.
func priorityRank(priority messages.Priority) int {
	return slices.Index([]messages.Priority{messages.PriorityLow, messages.PriorityMedium, messages.PriorityHigh}, priority)
}

// fieldTicketsEnabled is the tick "Ticket system enabled".
const fieldTicketsEnabled = "tickets_enabled"

// optionsForm builds the form of the Ticket options card; typed is what its fields hold.
func (pages supportPages) optionsForm(typed messages.OptionsForm) Form {
	fields := []Field{
		{Kind: Checkbox, Name: fieldTicketsEnabled, Label: "Ticket system enabled", Checked: typed.IsEnabled},
		{
			Kind: Text, Name: messages.FieldTextWhenOff, Label: "If disabled, show this instead", Value: typed.TextWhenOff, Autocomplete: "off",
			Help: `Text, not HTML: only <a href="https://...">words</a> becomes a link. People still see the link to the ticket system.`,
		},
	}
	return Form{Action: pages.optionsPath(), Submit: "Save", Fields: append(fields, copyAddressFields(typed.Copy, pages.site.mail.HasHostname())...)}
}

func (pages supportPages) saveOptions(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := messages.OptionsForm{
		Options: messages.Options{IsEnabled: r.PostForm.Has(fieldTicketsEnabled), TextWhenOff: r.PostFormValue(messages.FieldTextWhenOff)},
		Copy:    readCopyAddress(r),
	}
	body := api.SupportOptions{
		TicketsEnabled: typed.IsEnabled, TextWhenOff: typed.TextWhenOff, CopyEnabled: typed.Copy.IsOn, CopyAddress: typed.Copy.Address,
	}
	err := pages.site.callAPI(r, http.MethodPut, supportAPIBase(pages.level)+"/options", body, nil)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showWith(w, r, actor, statusRefusedForm, pages.optionsForm(typed).withError(fieldError))
		}
		return
	}
	sendOnWithNotice(w, r, pages.list().Path, noticeTicketOptionsSaved)
}

func (pages supportPages) showTicket(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	pages.showTicketWith(w, r, actor, http.StatusOK, number, answer{status: messages.StatusClosed}, nil)
}

// answer is the form under a ticket as it was posted: the text, and the status to leave the
// ticket in.
type answer struct {
	text   string
	status string
}

// showTicketWith shows a ticket to the side that answers it, with typed in the form under it.
// As drawn, that form closes the ticket unless its writer chooses otherwise. After a refused
// request, fieldError says what was wrong.
func (pages supportPages) showTicketWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, number int64, typed answer, fieldError *accounts.FieldError) {
	// Opening the ticket marks it seen, but not for somebody who works in the account's session.
	var opened api.Ticket
	if err := pages.site.callAPI(r, http.MethodGet, pages.apiPath(number), nil, &opened); err != nil {
		answerServiceError(w, err)
		return
	}
	ticket := opened.Stored()
	inAddress := addressNumber(number)
	// The line above the entries offers the status the ticket does not have.
	otherStatus := messages.StatusClosed
	if !ticket.IsOpen {
		otherStatus = messages.StatusOpen
	}
	content := TicketPage{
		SetStatus: StatusChoice{Action: pages.statusPath(inAddress), Name: messages.FieldStatus, Options: statusOptions, Chosen: otherStatus},
		Reply: Form{
			Action: pages.replyPath(inAddress),
			Submit: "Save",
			Fields: []Field{
				{Kind: Select, Name: messages.FieldStatus, Label: columnStatus, Value: typed.status, Options: statusOptions},
				replyField(typed.text),
			},
		},
	}
	if fieldError != nil {
		content.Reply = content.Reply.withError(fieldError)
	}
	showTicket(w, r, status, actor, pages.level, pages.list(), ticket, content)
}

func (pages supportPages) reply(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	typed := answer{text: r.PostFormValue(messages.FieldMessage), status: r.PostFormValue(messages.FieldStatus)}
	err := pages.site.callAPI(r, http.MethodPost, pages.apiPath(number)+"/replies", api.TicketAnswer{Message: typed.text, Status: typed.status}, nil)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showTicketWith(w, r, actor, statusRefusedForm, number, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.ticketPath(addressNumber(number)), noticeReplySaved)
}

func (pages supportPages) setStatus(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	err := pages.site.callAPI(r, http.MethodPatch, pages.apiPath(number), api.TicketStatus{Status: r.PostFormValue(messages.FieldStatus)}, nil)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showTicketWith(w, r, actor, statusRefusedForm, number, answer{status: messages.StatusClosed}, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.ticketPath(addressNumber(number)), noticeTicketStatusSaved)
}
