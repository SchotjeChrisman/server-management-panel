package web

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
)

// passwordPage is the form on which the signed-in account sets the password of another
// account: Edit passwords at Admin level, Change user passwords at Reseller level.
type passwordPage struct {
	site        *site
	level       accounts.Level
	page        Link
	description string
}

func (page passwordPage) addRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+page.page.Path, page.site.at(page.level, page.showForm))
	mux.Handle("POST "+page.page.Path, page.site.at(page.level, page.setPassword))
}

func (page passwordPage) showForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	page.show(w, r, actor, http.StatusOK, page.form("", false), Alert{})
}

// fieldTurnOffTwoStep is the tick that turns off the account's two-step sign-in with the new
// password: the way back for someone who lost phone and recovery codes.
const fieldTurnOffTwoStep = "turn_off_two_step"

// form builds the form; username is what its first field holds.
func (page passwordPage) form(username string, turnsOffTwoStep bool) Form {
	fields := []Field{
		// Autocomplete is off so that a browser does not fill in the name of whoever is signed in.
		{Kind: Text, Name: accounts.FieldUsername, Label: "Username", Value: username, Required: true, Autocomplete: "off"},
	}
	fields = append(fields, newPasswordFields()...)
	fields = append(fields, Field{
		Kind: Checkbox, Name: fieldTurnOffTwoStep, Label: "Turn off two-step sign-in as well", Checked: turnsOffTwoStep,
		Help: "For a reseller or a user who lost the phone and the recovery codes.",
	})
	return Form{Action: page.page.Path, Submit: "Submit", Fields: fields}
}

func (page passwordPage) show(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, form Form, message Alert) {
	showInFrame(w, r, status, actor, page.level, "one-form", Page{
		Title:       page.page.Name,
		Description: page.description,
		Breadcrumb:  []Link{levelLink(page.level)},
		Message:     message,
		Content:     form,
	})
}

func (page passwordPage) setPassword(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	username := r.PostFormValue(accounts.FieldUsername)
	turnsOffTwoStep := r.PostForm.Has(fieldTurnOffTwoStep)
	newPassword := accounts.NewPassword{
		Password: r.PostFormValue(accounts.FieldPassword),
		Repeat:   r.PostFormValue(accounts.FieldRepeatPassword),
	}
	err := page.checkTwoStepTick(r, actor, username, turnsOffTwoStep)
	if err == nil {
		err = page.site.accounts.SetPassword(r.Context(), actor, page.level, username, newPassword)
	}
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			page.show(w, r, actor, statusRefusedForm, page.form(username, turnsOffTwoStep).withError(fieldError), Alert{})
		}
		return
	}
	// The account service found the account, so the name is a username and no longer typed text.
	noteActivity(r, "Set the password of "+username, username)
	done := "The password of " + username + " is set."
	if turnsOffTwoStep {
		if err := page.site.sessions.RemoveTwoStep(r.Context(), username); err != nil {
			fail(w, err)
			return
		}
		noteActivity(r, "Turn off the two-step sign-in of "+username, username)
		done += " Its two-step sign-in is off."
	}
	// The form is shown again, empty, for the next account; the message says what happened.
	page.show(w, r, actor, http.StatusOK, page.form("", false), Alert{Kind: Success, Title: done})
}

// checkTwoStepTick refuses the whole form, before anything is set, when the tick is set for an
// admin: a new password from another admin must not get past that admin's second step. A name
// the actor does not see at this level passes here, and the account service answers for it.
func (page passwordPage) checkTwoStepTick(r *http.Request, actor accounts.Account, username string, turnsOffTwoStep bool) error {
	if !turnsOffTwoStep {
		return nil
	}
	account, err := page.site.accounts.Account(r.Context(), actor, page.level, username)
	if errors.Is(err, accounts.ErrNotAllowed) {
		return nil
	}
	if err != nil {
		return err
	}
	if account.Role == accounts.RoleAdmin {
		const message = "The two-step sign-in of an admin is turned off by that admin, or on the server with panel-web two-step-off."
		return &accounts.FieldError{Field: fieldTurnOffTwoStep, Message: message}
	}
	return nil
}
