package web

import (
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
	"serverpanel/internal/welcome"
)

// This file holds the welcome message of the accounts created on a create form: the page that
// edits the signed-in account's own text for them, and putting that text into the Message
// system of an account that was just created.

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

func (pages accountPages) welcomeForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	text, err := pages.site.welcome.Text(r.Context(), actor.Username, pages.role)
	if err != nil {
		fail(w, err)
		return
	}
	pages.showWelcomeForm(w, r, actor, http.StatusOK, text, nil)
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
	err := pages.site.welcome.Save(r.Context(), actor.Username, pages.role, typed)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			pages.showWelcomeForm(w, r, actor, statusRefusedForm, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, pages.welcomePath(), noticeWelcomeSaved)
}

func (pages accountPages) resetWelcome(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	if err := pages.site.welcome.Reset(r.Context(), actor.Username, pages.role); err != nil {
		fail(w, err)
		return
	}
	sendOnWithNotice(w, r, pages.welcomePath(), noticeWelcomeReset)
}

const welcomeNotStored = "The welcome message was not stored in the new account's Message system. The log on the server says why."

// welcome puts the creator's welcome message, with the new account's details in it, into the
// Message system of the account that was just created. made is the domain and the address the
// account got. The account exists by now and stays whatever happens here, so a failure goes to
// the log and the answer says that the message was not stored.
func (pages accountPages) welcome(r *http.Request, actor, created accounts.Account, made madeWithAccount) (wasStored bool) {
	text, err := pages.site.welcome.Text(r.Context(), actor.Username, pages.role)
	if err == nil {
		filled := text.For(created, welcome.Details{PanelAddress: pages.site.panelAddress(r), Domain: made.domain, IP: made.address})
		err = pages.site.messages.SendWelcome(r.Context(), actor, created, filled.Subject, filled.Message)
	}
	if err != nil {
		log.Printf("the welcome message of %s was not stored: %v", created.Username, err)
		return false
	}
	return true
}

// panelAddress is where an account signs in: the panel's hostname with the port this request
// came in on, which is the port the panel listens on. It is empty while the panel has no hostname.
func (site *site) panelAddress(r *http.Request) string {
	hostname := site.settings.Current().Text(settings.Hostname)
	if hostname == "" {
		return ""
	}
	local, isTCP := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !isTCP {
		return "https://" + hostname
	}
	return "https://" + net.JoinHostPort(hostname, strconv.Itoa(local.Port))
}
