package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/signin"
	"serverpanel/internal/sites"
)

// This file holds how the pages call the API: in-process, through its handler, as the session
// the page's guard resolved. The API decides and does everything; a page turns what it answers
// into HTML. An error the API answers comes back as the error the services return, so the pages
// show it as they always have: a refusal of a field under that field, a refusal of the account as
// "Not allowed", a failure of the root service with its reason.

// apiError is an error of the API that has no service error to stand for it: its status, its
// sentence and its code.
type apiError struct {
	status int
	answer api.ErrorAnswer
}

func (failure *apiError) Error() string {
	return fmt.Sprintf("the API answered %d: %s", failure.status, failure.answer.Error)
}

// callAPI calls the API as the request's session, or as nobody for a page without one, and
// decodes an answer that went well into answer, which may be nil. body is sent as JSON; nil sends
// none.
func (site *site) callAPI(r *http.Request, method, path string, body, answer any) error {
	called, err := site.apiRequest(r, method, path, body)
	if err != nil {
		return err
	}
	recorder := &answerRecorder{header: http.Header{}}
	site.api.ServeHTTP(recorder, called)
	if recorder.status >= http.StatusBadRequest {
		return errorOfAnswer(recorder.status, recorder.body.Bytes())
	}
	if answer == nil || recorder.body.Len() == 0 {
		return nil
	}
	if err := json.Unmarshal(recorder.body.Bytes(), answer); err != nil {
		return fmt.Errorf("read the answer of %s %s: %w", method, path, err)
	}
	return nil
}

// apiRequest builds the request to the API from the page's: its context, with the page's session
// when it has one, the address it came from, the name it asked for, and its browser.
func (site *site) apiRequest(r *http.Request, method, path string, body any) (*http.Request, error) {
	var sent bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&sent).Encode(body); err != nil {
			return nil, fmt.Errorf("write the body of %s %s: %w", method, path, err)
		}
	}
	ctx := r.Context()
	if session := sessionOf(r); session.PublicID != "" {
		ctx = api.WithSession(ctx, session, sessionToken(r))
	}
	called, err := http.NewRequestWithContext(ctx, method, path, &sent)
	if err != nil {
		return nil, err
	}
	called.RemoteAddr = r.RemoteAddr
	called.Host = r.Host
	called.Header.Set("User-Agent", r.UserAgent())
	if body != nil {
		called.Header.Set("Content-Type", "application/json")
	}
	return called, nil
}

// errorOfAnswer turns an error the API answered into the error the services return for it.
func errorOfAnswer(status int, body []byte) error {
	var answered api.ErrorAnswer
	if err := json.Unmarshal(body, &answered); err != nil {
		return fmt.Errorf("the API answered %d with a body that is no error: %w", status, err)
	}
	switch {
	case answered.Code == api.CodeAccountBlocked:
		return signin.ErrAccountBlocked
	case answered.Code == api.CodeBusy:
		return sites.ErrBusy
	case answered.Code == api.CodeChangeNotFollowed:
		return accounts.ErrChangeNotFollowed
	case status == http.StatusForbidden:
		return accounts.ErrNotAllowed
	case status == http.StatusUnprocessableEntity && (answered.Field != "" || answered.Code == ""):
		return &accounts.FieldError{Field: answered.Field, Message: answered.Error}
	case status == http.StatusBadGateway:
		return sites.Failed(answered.Error)
	}
	return &apiError{status: status, answer: answered}
}

// answerAPIError answers an error of the API that no service error stands for: over the disk
// space limit, a brake, or a failure.
func answerAPIError(w http.ResponseWriter, failure *apiError) {
	switch {
	case failure.answer.Code == api.CodeOverDiskLimit:
		showProblem(w, http.StatusUnprocessableEntity, Problem{Title: "Over the disk space limit", Text: failure.answer.Error})
	case failure.status == http.StatusTooManyRequests:
		showProblem(w, http.StatusTooManyRequests, Problem{Title: "Too many attempts", Text: failure.answer.Error})
	default:
		fail(w, failure)
	}
}

// isAPIError says whether err is an error of the API with this code.
func isAPIError(err error, code string) bool {
	var failure *apiError
	return errors.As(err, &failure) && failure.answer.Code == code
}

// answerRecorder keeps the API's answer for the page to read.
type answerRecorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (recorder *answerRecorder) Header() http.Header { return recorder.header }

func (recorder *answerRecorder) WriteHeader(status int) {
	if recorder.status == 0 {
		recorder.status = status
	}
}

func (recorder *answerRecorder) Write(data []byte) (int, error) {
	if recorder.status == 0 {
		recorder.status = http.StatusOK
	}
	return recorder.body.Write(data)
}
