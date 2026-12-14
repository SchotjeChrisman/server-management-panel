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
	pages.showMessageForm(w, r, actor, http.StatusOK, ticked, messages.Draft{}, nil)
}

// showMessageForm shows the form for a message to the ticked accounts. After a refused request,
// typed holds what was written and fieldError what was wrong with it.
func (pages accountPages) showMessageForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, typed messages.Draft, fieldError *accounts.FieldError) {
	recipients, err := pages.site.messages.Recipients(r.Context(), actor, pages.level, ticked)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	form := messageForm(pages.sendMessagePath(), pages.recipientsText(recipients), typed, pages.list.Path)
	for _, recipient := range recipients {
		form.Hidden = append(form.Hidden, HiddenField{Name: TickedField, Value: recipient.Username})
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
func (pages accountPages) recipientsText(recipients []accounts.Account) string {
	if len(recipients) == 1 {
		return recipients[0].Username
	}
	return "Multiple " + strings.ToLower(pages.noun) + "s (the " + strconv.Itoa(len(recipients)) + " ticked)"
}

func (pages accountPages) sendMessage(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	typed := readDraft(r)
	err := pages.site.messages.Send(r.Context(), actor, pages.level, ticked, typed)
	if err != nil {
		if fieldError, status := refusedDraft(w, err); fieldError != nil {
			pages.showMessageForm(w, r, actor, status, ticked, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.list.Path, noticeMessageSent)
}
