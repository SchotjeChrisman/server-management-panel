package api

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// The sentences of the answers that are no refusal of a service.
const (
	messageNoSecret     = "Send an API token or a session token that counts as: Authorization: Bearer <secret>."
	messageBlocked      = "Too many requests without a token that counts came from this address. Try again in an hour."
	messageNotAllowed   = "Not allowed, or there is no such thing."
	messageReadOnly     = "This token can only read."
	messageOnlyDeploy   = "This token can only deploy its own domain."
	messageOwnSession   = "Only a session of the account itself can do this, not an API token or a session somebody works in as the account."
	messageSessionsOnly = "Only a session can do this, not an API token."
	messageNoRoute      = "The API has no such route."
	messageFailed       = "The panel could not do this. The log on the server says why."
)

// The codes an error carries where a client must tell it apart from others of its status.
const (
	// CodeOverDiskLimit is a route that adds data, refused to an account over its disk space limit.
	CodeOverDiskLimit = "over_disk_limit"
	// CodeAccountBlocked is a check of a password or code refused while the account's brake holds.
	CodeAccountBlocked = "account_blocked"
	// CodeBusy is a change refused because the server is busy with another; Retry-After says when to ask again.
	CodeBusy = "busy"
	// CodeChangeNotFollowed is a change that is stored, which the server does not follow yet.
	CodeChangeNotFollowed = "change_not_followed"
	// CodeTooManyMessages is a message refused to a sender that sent too many in the last day.
	CodeTooManyMessages = "too_many_messages"
)

// The sentences of the errors with a code of their own.
const (
	messageBusy              = "The server is busy with another change. Try again in a moment."
	messageChangeNotFollowed = "The change is stored, but the server does not follow it yet. It follows at the account's next change or when the panel starts. The log on the server says why."
)

// ErrorAnswer is the body of every answer that is an error. Field names the field of the body a
// refusal is about; Code tells some errors apart from others of their status.
type ErrorAnswer struct {
	Error string `json:"error"`
	Field string `json:"field,omitempty"`
	Code  string `json:"code,omitempty"`
}

func answerError(w http.ResponseWriter, status int, sentence string) {
	answer(w, status, ErrorAnswer{Error: sentence})
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("an answer of the API could not be written: %v", err)
	}
}

// answerNothing answers a request that went well and has nothing to give back.
func answerNothing(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// answerServiceError answers a request a service did not carry out: 403 when the caller may not
// do this or no such thing exists, 422 with the reason and its field when a rule refuses it, 502
// with the reason when the root service did not do it, 503 while the server is busy with another
// change, and 500 for a failure of the panel.
func answerServiceError(w http.ResponseWriter, err error) {
	var fieldError *accounts.FieldError
	var failed *sites.FailedError
	switch {
	case errors.Is(err, accounts.ErrNotAllowed):
		answerError(w, http.StatusForbidden, messageNotAllowed)
	case errors.As(err, &fieldError):
		answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: fieldError.Message, Field: fieldError.Field})
	// A change that is stored says so before the reason the server did not follow it: the caller
	// must not take it for one that was not done.
	case errors.Is(err, accounts.ErrChangeNotFollowed):
		log.Printf("a request of the API failed: %v", err)
		answer(w, http.StatusInternalServerError, ErrorAnswer{Error: messageChangeNotFollowed, Code: CodeChangeNotFollowed})
	case errors.As(err, &failed):
		log.Printf("a request of the API was not done by the server: %v", err)
		answerError(w, http.StatusBadGateway, failed.Reason)
	case errors.Is(err, sites.ErrBusy):
		w.Header().Set("Retry-After", strconv.Itoa(int(sites.LockWait/time.Second)))
		answer(w, http.StatusServiceUnavailable, ErrorAnswer{Error: messageBusy, Code: CodeBusy})
	default:
		fail(w, err)
	}
}

// fail answers a request the panel could not carry out. Why goes to the log, not to the caller.
func fail(w http.ResponseWriter, err error) {
	log.Printf("a request of the API failed: %v", err)
	answerError(w, http.StatusInternalServerError, messageFailed)
}
