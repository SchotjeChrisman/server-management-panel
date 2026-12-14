package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/messages"
)

// This file holds the form a ticket is written on: Create a ticket of User level and Contact
// server admin of Reseller level. While the side above has turned tickets off, the page shows
// that side's text in place of the form.

// TicketForm is the data of the page "ticket-form".
type TicketForm struct {
	Form Form
	// IsOff says that tickets are turned off, and OffText is what the side above has to say
	// about it, cut into words and links; no OffText: it says nothing.
	IsOff   bool
	OffText []messages.TextPart
}

func (pages messagePages) ticketForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	pages.showTicketForm(w, r, actor, http.StatusOK, messages.Draft{}, nil)
}

// showTicketForm shows the form. After a refused request, typed holds what was written and
// fieldError what was wrong with it.
func (pages messagePages) showTicketForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, typed messages.Draft, fieldError *accounts.FieldError) {
	var options api.SupportAbove
	if err := pages.site.callAPI(r, http.MethodGet, "/api/v1/support", nil, &options); err != nil {
		answerServiceError(w, err)
		return
	}
	form := messageForm(pages.createTicket.Path, pages.ticketsGoTo, typed, pages.list().Path)
	if fieldError != nil {
		form = form.withError(fieldError)
	}
	showInFrame(w, r, status, actor, pages.level, "ticket-form", Page{
		Title:      pages.createTicket.Name,
		Breadcrumb: pages.aboveTicketForm(),
		Content:    TicketForm{Form: form, IsOff: !options.TicketsEnabled, OffText: messages.TextParts(options.TextWhenOff)},
	})
}

// aboveTicketForm is the breadcrumb of the ticket form.
func (pages messagePages) aboveTicketForm() []Link {
	if pages.ticketFormIsUnderList {
		return []Link{levelLink(pages.level), pages.list()}
	}
	return []Link{levelLink(pages.level)}
}

func (pages messagePages) sendTicket(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := readDraft(r)
	body := api.Draft{Priority: typed.Priority, Subject: typed.Subject, Message: typed.Text}
	err := pages.site.callAPI(r, http.MethodPost, ticketsAPIPath, body, nil)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showTicketForm(w, r, actor, statusRefusedForm, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.list().Path, noticeTicketCreated)
}
