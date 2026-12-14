package web

import (
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/settings"
	"serverpanel/internal/welcome"
)

// This file holds the page that edits the signed-in account's own welcome message for the
// accounts created on a create form. The API puts it into the Message system of a new account.

func (pages accountPages) welcomePath() string {
	return pages.list.Path + "/welcome-message"
}

func (pages accountPages) resetWelcomePath() string {
	return pages.welcomePath() + "/reset"
}

// welcomePage is the page that edits the text, as the create form links to it.
func (pages accountPages) welcomePage() Link {
	return Link{Name: "Edit " + strings.ToLower(pages.noun) + " message", Path: pages.welcomePath()}
}

// welcomeAPIPath is where the API has the signed-in account's welcome message of these pages.
func (pages accountPages) welcomeAPIPath() string {
	return api.WelcomePath(pages.level, pages.role)
}

func (pages accountPages) welcomeForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	var text api.WelcomeMessage
	if err := pages.site.callAPI(r, http.MethodGet, pages.welcomeAPIPath(), nil, &text); err != nil {
		answerServiceError(w, err)
		return
	}
	pages.showWelcomeForm(w, r, actor, http.StatusOK, welcome.Text{Subject: text.Subject, Message: text.Message}, nil)
}

// showWelcomeForm shows the page with this text in its fields. After a refused request that is
// what was typed, and fieldError says what was wrong with it.
func (pages accountPages) showWelcomeForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, text welcome.Text, fieldError *accounts.FieldError) {
	// The fields are not marked required: "Reset to default" posts them as well, filled in or not.
	form := Form{
		Action:       pages.welcomePath(),
		Submit:       "Save",
		OtherSubmits: []Link{{Name: "Reset to default", Path: pages.resetWelcomePath()}},
		Fields: []Field{
			{Kind: Text, Name: welcome.FieldSubject, Label: "Subject", Value: text.Subject, Autocomplete: "off"},
			{
				Kind: Textarea, Name: welcome.FieldMessage, Label: "Message", Value: text.Message, Rows: 14,
				Help: "Words between bars, such as |username| and |package|, are replaced with the new account's details.",
			},
		},
	}
	if fieldError != nil {
		form = form.withError(fieldError)
	}
	showInFrame(w, r, status, actor, pages.level, "one-form", Page{
		Title:      pages.welcomePage().Name,
		Breadcrumb: append(pages.aboveCreateForm(), pages.create),
		Content:    form,
	})
}

func (pages accountPages) saveWelcome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := welcome.Text{Subject: r.PostFormValue(welcome.FieldSubject), Message: r.PostFormValue(welcome.FieldMessage)}
	// The text is the session's own, for the role of these pages; no form field names either.
	body := api.WelcomeMessage{Subject: typed.Subject, Message: typed.Message}
	err := pages.site.callAPI(r, http.MethodPut, pages.welcomeAPIPath(), body, nil)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showWelcomeForm(w, r, actor, statusRefusedForm, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.welcomePath(), noticeWelcomeSaved)
}

func (pages accountPages) resetWelcome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if err := pages.site.callAPI(r, http.MethodDelete, pages.welcomeAPIPath(), nil, nil); err != nil {
		answerServiceError(w, err)
		return
	}
	sendOnWithNotice(w, r, pages.welcomePath(), noticeWelcomeReset)
}

// panelAddress is where an account signs in, as the API names it.
func (site *site) panelAddress(r *http.Request) string {
	return api.PanelAddress(site.settings.Current().Text(settings.Hostname), r)
}
