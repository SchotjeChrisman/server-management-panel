package web

import (
	"errors"
	"log"
	"net/http"
	"net/url"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/lostpassword"
)

// This file holds "Forgot your password?": the form that asks for a link, its answer, and the page
// the link opens. None of them has a session, and all of them are gone while "Automatic lost
// password recovery" is off. What is stored and mailed is in the package lostpassword.

const forgotPasswordPath = "/forgot-password"

var backToSignIn = Link{Name: "Back to sign in", Path: signInPath}

// addLostPasswordRoutes registers the pages:
//
//	GET  /forgot-password          the form
//	POST /forgot-password          ask for a link
//	GET  /reset-password/{token}   choose a new password
//	POST /reset-password/{token}   save it
func (site *site) addLostPasswordRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+forgotPasswordPath, site.whileRecoveryIsOn(site.forgotPasswordForm))
	mux.HandleFunc("POST "+forgotPasswordPath, site.whileRecoveryIsOn(site.askForLink))
	mux.HandleFunc("GET "+lostpassword.ResetPath+"{token}", site.whileRecoveryIsOn(site.resetPasswordForm))
	mux.HandleFunc("POST "+lostpassword.ResetPath+"{token}", site.whileRecoveryIsOn(site.resetPassword))
}

// whileRecoveryIsOn answers 404 while the setting is off, as if the page were not there.
func (site *site) whileRecoveryIsOn(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		isOn, err := site.canRecoverPassword(r)
		if err != nil {
			fail(w, err)
			return
		}
		if !isOn {
			http.NotFound(w, r)
			return
		}
		next(w, r)
	}
}

// BarePage is the data of the page "bare-page": a page without a level that holds a form, or a
// sentence alone, with links under it.
type BarePage struct {
	Title       string
	Description string
	Form        *Form // none: the page is its description
	Links       []Link
}

func forgotPasswordPage() BarePage {
	return BarePage{
		Title:       "Forgot your password?",
		Description: "Give your username. A link to choose a new password goes to the e-mail address of the account.",
		Form: &Form{
			Action: forgotPasswordPath,
			Submit: "Send the link",
			Fields: []Field{{Kind: Text, Name: accounts.FieldUsername, Label: "Username", Required: true, Autocomplete: "username"}},
		},
		Links: []Link{backToSignIn},
	}
}

func (site *site) forgotPasswordForm(w http.ResponseWriter, r *http.Request) {
	showPage(w, http.StatusOK, "bare-page", forgotPasswordPage())
}

// askForLink answers with the same page for every request. Up to the answer only the client's
// brake is looked at; the account is read later, by lostpassword's Run.
func (site *site) askForLink(w http.ResponseWriter, r *http.Request) {
	asked := api.PasswordResetAsk{Username: r.PostFormValue(accounts.FieldUsername)}
	if err := site.callAPI(r, http.MethodPost, "/api/v1/password-resets", asked, nil); err != nil {
		log.Print(err)
	}
	showPage(w, http.StatusOK, "bare-page", BarePage{Title: "Forgot your password?", Description: api.MessageLinkSent, Links: []Link{backToSignIn}})
}

// resetPasswordAPIPath is the API's address of the link the request's address holds.
func resetPasswordAPIPath(r *http.Request) string {
	return "/api/v1/password-resets/" + url.PathEscape(r.PathValue("token"))
}

func resetPasswordPath(r *http.Request) string {
	return lostpassword.ResetPath + r.PathValue("token")
}

func resetPasswordPage(r *http.Request) BarePage {
	return BarePage{
		Title:       "Choose a new password",
		Description: "The new password replaces the old one, and every session of the account ends.",
		Form:        &Form{Action: resetPasswordPath(r), Submit: "Save", Fields: newPasswordFields()},
	}
}

func (site *site) resetPasswordForm(w http.ResponseWriter, r *http.Request) {
	if err := site.callAPI(r, http.MethodGet, resetPasswordAPIPath(r), nil, nil); err != nil {
		answerLinkError(w, err)
		return
	}
	showPage(w, http.StatusOK, "bare-page", resetPasswordPage(r))
}

func (site *site) resetPassword(w http.ResponseWriter, r *http.Request) {
	typed := api.NewPassword{
		Password:       r.PostFormValue(accounts.FieldPassword),
		RepeatPassword: r.PostFormValue(accounts.FieldRepeatPassword),
	}
	err := site.callAPI(r, http.MethodPost, resetPasswordAPIPath(r), typed, nil)
	var fieldError *accounts.FieldError
	if errors.As(err, &fieldError) {
		page := resetPasswordPage(r)
		refused := page.Form.withError(fieldError)
		page.Form = &refused
		showPage(w, statusRefusedForm, "bare-page", page)
		return
	}
	if err != nil {
		answerLinkError(w, err)
		return
	}
	sendOnWithNotice(w, r, signInPath, noticePasswordReset)
}

// answerLinkError answers a link that does not work with its page, and any other error as a
// failure of the panel.
func answerLinkError(w http.ResponseWriter, err error) {
	if !isAPIError(err, api.CodeLinkGone) {
		fail(w, err)
		return
	}
	showPage(w, http.StatusNotFound, "bare-page", BarePage{
		Title:       "This link does not work any more.",
		Description: "A link works once, for 1 hour, and only until a newer one is sent.",
		Links:       []Link{{Name: "Sign in", Path: signInPath}},
	})
}
