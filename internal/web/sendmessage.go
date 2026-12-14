package web

import (
	"net/http"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/messages"
)

// This file holds "Send a message" of a list of accounts: the form for the ticked rows, and
// sending what was written to them. The ticked names travel in the form; who may be written
// to is decided again when the message is sent.

const sendMessageTitle = "Send a message"

func (pages accountPages) messagePath() string {
	return pages.list.Path + "/message"
}

func (pages accountPages) sendMessagePath() string {
	return pages.messagePath() + "/send"
}

// writeMessage answers the list's "Send a message" with the form for the ticked rows.
func (pages accountPages) writeMessage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		nobodyTicked := Alert{Kind: Failure, Title: "Tick the accounts to write to first."}
		pages.showListWith(w, r, actor, statusRefusedForm, nil, nobodyTicked, TypedConfirm{})
		return
	}
	recipients, isAllowed := pages.recipients(w, r, actor)
	if !isAllowed {
		return
	}
	pages.showMessageForm(w, r, actor, http.StatusOK, recipients, messages.Draft{}, nil)
}

// recipients returns the listed accounts of the ticked rows, or refuses the whole request when one
// of them is not on the list, not finished, or not one the actor may write to.
func (pages accountPages) recipients(w http.ResponseWriter, r *http.Request, actor accounts.Account) ([]string, bool) {
	rows, isAllowed := pages.tickedRows(w, r, actor, accounts.ActionSendMessage)
	if !isAllowed {
		return nil, false
	}
	var usernames []string
	for _, account := range rows {
		if account.NotFinished {
			refuse(w)
			return nil, false
		}
		usernames = append(usernames, account.Username)
	}
	return usernames, true
}

// showMessageForm shows the form for a message to the ticked accounts. After a refused request,
// typed holds what was written and fieldError what was wrong with it.
func (pages accountPages) showMessageForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, recipients []string, typed messages.Draft, fieldError *accounts.FieldError) {
	form := messageForm(pages.sendMessagePath(), pages.recipientsText(recipients), typed, pages.list.Path)
	for _, recipient := range recipients {
		form.Hidden = append(form.Hidden, HiddenField{Name: TickedField, Value: recipient})
	}
	if fieldError != nil {
		form = form.withError(fieldError)
	}
	showInFrame(w, r, status, actor, pages.level, "one-form", Page{
		Title:      sendMessageTitle,
		Breadcrumb: []Link{pages.home(), pages.list},
		Content:    form,
	})
}

// recipientsText is what the form's To field says: the one name, or how many were ticked.
func (pages accountPages) recipientsText(recipients []string) string {
	if len(recipients) == 1 {
		return recipients[0]
	}
	return "Multiple " + strings.ToLower(pages.noun) + "s (the " + strconv.Itoa(len(recipients)) + " ticked)"
}

func (pages accountPages) sendMessage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	recipients, isAllowed := pages.recipients(w, r, actor)
	if !isAllowed {
		return
	}
	typed := readDraft(r)
	err := pages.site.callAPI(r, http.MethodPost, pages.apiPath("messages"), messageBody(recipients, typed), nil)
	if err != nil {
		if fieldError, status := refusedDraft(w, err); fieldError != nil {
			pages.showMessageForm(w, r, actor, status, recipients, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.list.Path, noticeMessageSent)
}
