package web

import (
	"bytes"
	"errors"
	"log"
	"net/http"
	"slices"

	"serverpanel/internal/accounts"
)

// showPage answers with a page: the name of its file in templates/pages and the data it takes.
func showPage(w http.ResponseWriter, status int, name string, data any) {
	var html bytes.Buffer
	if err := Render(&html, name, data); err != nil {
		fail(w, err)
		return
	}
	writeHTML(w, status, html.Bytes())
}

func writeHTML(w http.ResponseWriter, status int, html []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(html)
}

// showInFrame answers with a page inside the frame. It fills in what the top bar shows: who is
// signed in, the levels that account has, and the level this page belongs to.
func showInFrame(w http.ResponseWriter, status int, actor accounts.Account, level accounts.Level, name string, page Page) {
	page.Username = actor.Username
	page.Level = levelLink(level)
	for _, held := range accounts.Levels(actor.Role) {
		page.Levels = append(page.Levels, levelLink(held))
	}
	showPage(w, status, name, page)
}

// levelLink returns the top bar's link to a level's home page.
func levelLink(level accounts.Level) Link {
	switch level {
	case accounts.LevelAdmin:
		return AdminLevel
	case accounts.LevelReseller:
		return ResellerLevel
	}
	return UserLevel
}

// statusRefusedForm is the status of a form shown again with what was wrong with it.
const statusRefusedForm = http.StatusUnprocessableEntity

// errorForForm sorts an error of the account service into its three kinds. A *accounts.FieldError
// is something the person can put right: it is returned, for the handler to show its form again
// with Form.withError (or, for a list, as the page's Message). Any other error is answered here,
// ErrNotAllowed as a refusal and the rest as a failure of the panel, and nil is returned.
func errorForForm(w http.ResponseWriter, err error) *accounts.FieldError {
	var fieldError *accounts.FieldError
	switch {
	case errors.As(err, &fieldError):
		return fieldError
	case errors.Is(err, accounts.ErrNotAllowed):
		refuse(w)
	default:
		fail(w, err)
	}
	return nil
}

// withError returns the form with the error shown where it belongs: under the field it names,
// or above the fields when it names none. For that the form's fields carry the names the account
// service uses (accounts.FieldUsername and the others). form is one built for this request.
func (form Form) withError(fieldError *accounts.FieldError) Form {
	position := slices.IndexFunc(form.Fields, func(field Field) bool { return field.Name == fieldError.Field })
	if position < 0 {
		form.Error = fieldError.Message
		return form
	}
	form.Fields[position].Error = fieldError.Message
	return form
}

// Problem is the data of the page "problem": a request that was refused or that failed.
type Problem struct {
	Title string
	Text  string
}

// refuse answers a request the signed-in account may not make. The answer is the same for an
// account that does not exist, so nobody learns which names do.
func refuse(w http.ResponseWriter) {
	showProblem(w, http.StatusForbidden, Problem{
		Title: "Not allowed",
		Text:  "Your account may not do this, or the account it names does not exist.",
	})
}

// fail answers a request the panel could not carry out. Why goes to the log, not to the visitor.
func fail(w http.ResponseWriter, err error) {
	log.Printf("a request failed: %v", err)
	showProblem(w, http.StatusInternalServerError, Problem{
		Title: "Something went wrong",
		Text:  "The panel could not do this. The log on the server says why.",
	})
}

func showProblem(w http.ResponseWriter, status int, problem Problem) {
	var html bytes.Buffer
	if err := Render(&html, "problem", problem); err != nil {
		// showPage would come back here through fail, so this page falls back to plain text.
		http.Error(w, problem.Title, status)
		return
	}
	writeHTML(w, status, html.Bytes())
}
