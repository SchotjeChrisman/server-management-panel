package web

import (
	"bytes"
	"errors"
	"log"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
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

// showInFrame answers with a page inside the frame. It fills in what the frame shows: who is
// signed in and who works in that session, the levels that account has, the level this page
// belongs to, the appearance the account chose, how much waits for the account, an admin's bell,
// and the notice the address asks for when the page has no message of its own. r is the request
// as its level guard handed it on.
func showInFrame(w http.ResponseWriter, r *http.Request, status int, actor accounts.Account, level accounts.Level, name string, page Page) {
	waiting, err := waitingFor(r)
	if err != nil {
		fail(w, err)
		return
	}
	page.Waiting = waitingText(waiting)
	page.WaitingCount = waiting
	if page.Bell, err = bellFor(r); err != nil {
		fail(w, err)
		return
	}
	page.MessagesPath = messageSystemPath(highestLevel(actor))
	page.Username = actor.Username
	page.ActingFor = sessionOf(r).ActingFor
	page.Level = levelLink(level)
	for _, held := range accounts.Levels(actor.Role) {
		page.Levels = append(page.Levels, levelLink(held))
	}
	groups, err := groupsFor(r, level)
	if err != nil {
		fail(w, err)
		return
	}
	page.Sidebar = sidebarOf(page.Level, groups, r.URL.Path)
	page.Initials = initialsOf(actor.Username)
	page.PrefersDark = prefersDark(r)
	page.ReturnPath = returnPath(r)
	if page.Message.Title == "" {
		page.Message = noticeOf(r)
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
	var fromAPI *apiError
	switch {
	case errors.As(err, &fieldError):
		return fieldError
	case errors.Is(err, accounts.ErrNotAllowed):
		refuse(w)
	case errors.As(err, &fromAPI):
		answerAPIError(w, fromAPI)
	default:
		fail(w, err)
	}
	return nil
}

// answerServiceError answers a request whose page could not be put together because the account
// service returned an error: ErrNotAllowed as a refusal, anything else as a failure of the panel.
func answerServiceError(w http.ResponseWriter, err error) {
	var fromAPI *apiError
	switch {
	case errors.Is(err, accounts.ErrNotAllowed):
		refuse(w)
	case errors.As(err, &fromAPI):
		answerAPIError(w, fromAPI)
	default:
		fail(w, err)
	}
}

// withError returns the form with the error shown where it belongs: under the field it names,
// or above the fields when it names none. For that the form's fields carry the names the account
// service uses (accounts.FieldUsername and the others). form is one built for this request.
func (form Form) withError(fieldError *accounts.FieldError) Form {
	if !showErrorUnder(form.Fields, fieldError) {
		form.Error = fieldError.Message
	}
	return form
}

// showErrorUnder puts an error under the field it names, among these fields and the inputs of
// their sentences, and says whether one of them has that name.
func showErrorUnder(fields []Field, fieldError *accounts.FieldError) bool {
	for position := range fields {
		if fields[position].Name == fieldError.Field {
			fields[position].Error = fieldError.Message
			return true
		}
		if showErrorUnder(fields[position].Inputs, fieldError) {
			return true
		}
	}
	return false
}

// Problem is the data of the page "problem": a request that was refused or that failed.
type Problem struct {
	Title string
	Text  string
	// Back is where the button under the text leads; no Path: back to the panel.
	Back Link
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
// Two failures have an answer of their own, because the request is not simply lost: a change
// that is stored while the server does not follow it yet, and a server that was busy.
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, accounts.ErrChangeNotFollowed):
		log.Printf("a request failed: %v", err)
		showProblem(w, http.StatusInternalServerError, Problem{
			Title: "The change is stored, but the server does not follow it yet",
			Text:  "The server could not bring the sites or the FTP accounts of the account in step. They follow at the account's next change or when the panel starts; until then they work as before. The log on the server says why.",
		})
		return
	case errors.Is(err, sites.ErrBusy):
		answerBusy(w)
		return
	}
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
