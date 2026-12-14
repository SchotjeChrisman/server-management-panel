package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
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
	mux.Handle("POST "+page.page.Path, page.site.through(page.level, page.setPassword))
}

func (page passwordPage) showForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	page.show(w, r, actor, http.StatusOK, page.form("", false), Alert{})
}

// form builds the form; username is what its first field holds.
func (page passwordPage) form(username string, turnsOffTwoStep bool) Form {
	fields := []Field{
		// Autocomplete is off so that a browser does not fill in the name of whoever is signed in.
		{Kind: Text, Name: accounts.FieldUsername, Label: "Username", Value: username, Required: true, Autocomplete: "off"},
	}
	fields = append(fields, newPasswordFields()...)
	fields = append(fields, Field{
		Kind: Checkbox, Name: api.FieldTurnOffTwoStep, Label: "Turn off two-step sign-in as well", Checked: turnsOffTwoStep,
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
	form := api.PasswordForm{
		Username:       r.PostFormValue(accounts.FieldUsername),
		Password:       r.PostFormValue(accounts.FieldPassword),
		RepeatPassword: r.PostFormValue(accounts.FieldRepeatPassword),
		TurnOffTwoStep: r.PostForm.Has(api.FieldTurnOffTwoStep),
	}
	err := page.site.callAPI(r, http.MethodPost, "/api/v1/"+string(page.level)+"/passwords", form, nil)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			page.show(w, r, actor, statusRefusedForm, page.form(form.Username, form.TurnOffTwoStep).withError(fieldError), Alert{})
		}
		return
	}
	// The API found the account, so the name is a username and no longer typed text.
	done := "The password of " + form.Username + " is set."
	if form.TurnOffTwoStep {
		done += " Its two-step sign-in is off."
	}
	// The form is shown again, empty, for the next account; the message says what happened.
	page.show(w, r, actor, http.StatusOK, page.form("", false), Alert{Kind: Success, Title: done})
}
