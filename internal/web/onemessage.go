package web

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/messages"
)

// This file holds what a number below the Message system leads to: a message the account
// received, or one of its own tickets with the form to reply.

// MessagePage is the data of the page "message".
type MessagePage struct {
	Entry      EntryCard
	DeletePath string // where Delete posts
	Number     string // what it posts as the one ticked row
}

func (pages messagePages) replyPath(number string) string {
	return numberPath(pages.list().Path, number) + "/reply"
}

// showOne shows the message or the ticket of the number in the path. Opening it marks it read
// or seen, but not for somebody who works in the account's session.
func (pages messagePages) showOne(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	countsAsSeen := !sessionOf(r).IsActing()
	message, err := pages.site.messages.Open(r.Context(), actor, number, countsAsSeen)
	// A number that is no message of the account may be one of its tickets.
	if errors.Is(err, accounts.ErrNotAllowed) && pages.sendsTickets() {
		pages.showOwnTicket(w, r, actor, http.StatusOK, number, "", nil)
		return
	}
	if err != nil {
		answerServiceError(w, err)
		return
	}
	showInFrame(w, r, http.StatusOK, actor, pages.level, "message", Page{
		Title:      message.Subject,
		Breadcrumb: []Link{levelLink(pages.level), pages.list()},
		Content: MessagePage{
			Entry:      EntryCard{Author: message.Sender, Moment: momentText(message.Sent), Text: message.Text},
			DeletePath: pages.deletePath(),
			Number:     addressNumber(message.Number),
		},
	})
}

// showOwnTicket shows a ticket the account sent. After a refused reply, typed holds what was
// written and fieldError what was wrong with it.
func (pages messagePages) showOwnTicket(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, number int64, typed string, fieldError *accounts.FieldError) {
	countsAsSeen := !sessionOf(r).IsActing()
	ticket, err := pages.site.messages.OwnTicket(r.Context(), actor, number, countsAsSeen)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	var content TicketPage
	// A closed ticket takes replies from above only, so its sender gets no form.
	if ticket.IsOpen || fieldError != nil {
		content.Reply = Form{
			Action: pages.replyPath(addressNumber(number)),
			Submit: "Save",
			Fields: []Field{replyField(typed)},
		}
	}
	if fieldError != nil {
		content.Reply = content.Reply.withError(fieldError)
	}
	showTicket(w, r, status, actor, pages.level, pages.list(), ticket, content)
}

func (pages messagePages) reply(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	typed := r.PostFormValue(messages.FieldMessage)
	err := pages.site.messages.Reply(r.Context(), actor, number, typed)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showOwnTicket(w, r, actor, statusRefusedForm, number, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, numberPath(pages.list().Path, addressNumber(number)), noticeReplySaved)
}
