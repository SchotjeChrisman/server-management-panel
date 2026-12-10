package web

import (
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
	page.show(w, actor, http.StatusOK, page.form(""), Alert{})
}

// form builds the form; username is what its first field holds.
func (page passwordPage) form(username string) Form {
	return Form{
		Action: page.page.Path,
		Submit: "Submit",
		Fields: append([]Field{
			// Autocomplete is off so that a browser does not fill in the name of whoever is signed in.
			{Kind: Text, Name: accounts.FieldUsername, Label: "Username", Value: username, Required: true, Autocomplete: "off"},
		}, newPasswordFields()...),
	}
}

func (page passwordPage) show(w http.ResponseWriter, actor accounts.Account, status int, form Form, message Alert) {
	showInFrame(w, status, actor, page.level, "one-form", Page{
		Title:       page.page.Name,
		Description: page.description,
		Breadcrumb:  []Link{levelLink(page.level)},
		Message:     message,
		Content:     form,
	})
}

func (page passwordPage) setPassword(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	username := r.PostFormValue(accounts.FieldUsername)
	newPassword := accounts.NewPassword{
		Password: r.PostFormValue(accounts.FieldPassword),
		Repeat:   r.PostFormValue(accounts.FieldRepeatPassword),
	}
	err := page.site.accounts.SetPassword(r.Context(), actor, page.level, username, newPassword)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			page.show(w, actor, statusRefusedForm, page.form(username).withError(fieldError), Alert{})
		}
		return
	}
	// The form is shown again, empty, for the next account; the message says what happened.
	page.show(w, actor, http.StatusOK, page.form(""), Alert{Kind: Success, Title: "The password of " + username + " is set."})
}
