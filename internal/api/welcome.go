package api

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/welcome"
)

// This file holds the caller's own welcome message for the accounts of one role it creates. With
// the admins it is at /api/v1/admin/welcome-messages/admins:
//
//	GET    the text, the caller's own or the default
//	PUT    keep another text
//	DELETE go back to the default

// welcomePath is where the welcome message of the accounts of a set is.
func (set accountSet) welcomePath() string {
	return "/api/v1/" + string(set.level) + "/welcome-messages/" + string(set.role) + "s"
}

// WelcomePath is where the caller's welcome message for new accounts of this role at this level is.
func WelcomePath(level accounts.Level, role accounts.Role) string {
	return accountSet{level: level, role: role}.welcomePath()
}

func (api *handler) addWelcomeRoutes(set accountSet) {
	path, role := set.welcomePath(), string(set.role)
	api.add(route{
		method: http.MethodGet, path: path, level: set.level,
		summary: "Show the caller's welcome message for new " + role + "s: its own text, or the default.",
		status:  http.StatusOK, answer: WelcomeMessage{}, serve: plain(set.handle(api.showWelcome)),
	})
	api.add(route{
		method: http.MethodPut, path: path, level: set.level,
		activity: activityPhrase{what: "Save the welcome message of " + role + "s", when: fromActingCaller},
		summary:  "Keep another welcome message for new " + role + "s. Words between bars, such as |username|, are replaced with the new account's details.",
		status:   http.StatusOK, answer: WelcomeMessage{}, serve: takes(handleBody(set, api.saveWelcome)),
	})
	api.add(route{
		method: http.MethodDelete, path: path, level: set.level,
		activity: activityPhrase{what: "Reset the welcome message of " + role + "s", when: fromActingCaller},
		summary:  "Go back to the default welcome message for new " + role + "s.",
		status:   http.StatusNoContent, serve: plain(set.handle(api.resetWelcome)),
	})
}

// WelcomeMessage is a welcome message: its subject and its text.
type WelcomeMessage struct {
	Subject string `json:"subject"`
	Message string `json:"message"`
}

func (api *handler) showWelcome(w http.ResponseWriter, r *http.Request, from caller, set accountSet) {
	text, err := api.welcomes.Text(r.Context(), from.account.Username, set.role)
	if err != nil {
		fail(w, err)
		return
	}
	answer(w, http.StatusOK, WelcomeMessage{Subject: text.Subject, Message: text.Message})
}

func (api *handler) saveWelcome(w http.ResponseWriter, r *http.Request, from caller, set accountSet, body WelcomeMessage) {
	typed := welcome.Text{Subject: body.Subject, Message: body.Message}
	if err := api.welcomes.Save(r.Context(), from.account.Username, set.role, typed); err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, body)
}

func (api *handler) resetWelcome(w http.ResponseWriter, r *http.Request, from caller, set accountSet) {
	if err := api.welcomes.Reset(r.Context(), from.account.Username, set.role); err != nil {
		fail(w, err)
		return
	}
	answerNothing(w)
}
