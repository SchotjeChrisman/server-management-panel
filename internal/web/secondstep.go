package web

import (
	"errors"
	"net/http"
	"net/url"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/signin"
)

// This file holds the second step of a sign-in to an account with two-step sign-in: the code
// of the authenticator app, or a recovery code in the same card. Both pages belong to a sign-in
// that already gave the right password; without one they lead back to the sign-in page.

func (site *site) codeForm(w http.ResponseWriter, r *http.Request) {
	site.showSecondStep(w, r, "sign-in-code")
}

func (site *site) recoveryCodeForm(w http.ResponseWriter, r *http.Request) {
	site.showSecondStep(w, r, "sign-in-recovery-code")
}

func (site *site) showSecondStep(w http.ResponseWriter, r *http.Request, page string) {
	pendingToken := cookieValue(r, signInCookieName)
	if pendingToken == "" {
		http.Redirect(w, r, signInPath, http.StatusSeeOther)
		return
	}
	err := site.callAPI(r, http.MethodGet, "/api/v1/sessions/second-step/"+url.PathEscape(pendingToken), nil, nil)
	if isAPIError(err, api.CodeNoSecondStep) {
		http.Redirect(w, r, signInPath, http.StatusSeeOther)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	showPage(w, http.StatusOK, page, SecondStep{})
}

func (site *site) enterCode(w http.ResponseWriter, r *http.Request) {
	site.enterSecondStep(w, r, "sign-in-code", api.SecondStepForm{Code: r.PostFormValue(signin.FieldCode), TrustDevice: r.PostForm.Has(fieldTrustDevice)})
}

func (site *site) enterRecoveryCode(w http.ResponseWriter, r *http.Request) {
	site.enterSecondStep(w, r, "sign-in-recovery-code", api.SecondStepForm{RecoveryCode: r.PostFormValue(fieldRecoveryCode)})
}

// enterSecondStep answers either form of the second step: into the panel, the form again with
// what was wrong, or back to the sign-in page when no sign-in waits any more.
func (site *site) enterSecondStep(w http.ResponseWriter, r *http.Request, page string, form api.SecondStepForm) {
	form.SecondStepToken = cookieValue(r, signInCookieName)
	form.DeviceToken = cookieValue(r, deviceCookieName)
	var signedIn api.SignedIn
	err := site.callAPI(r, http.MethodPost, "/api/v1/sessions/second-step", form, &signedIn)
	var refused *apiError
	switch {
	case isAPIError(err, api.CodeNoSecondStep):
		clearCookie(w, signInCookieName)
		http.Redirect(w, r, signInPath, http.StatusSeeOther)
	case errors.Is(err, signin.ErrAccountBlocked):
		showPage(w, http.StatusTooManyRequests, page, SecondStep{Error: api.MessageAccountBlocked})
	case errors.As(err, &refused) && refused.answer.Code == api.CodeAddressBlocked:
		showPage(w, http.StatusTooManyRequests, page, SecondStep{Error: refused.answer.Error})
	case isFieldError(err):
		showPage(w, statusRefusedForm, page, SecondStep{Error: wrongCodeOf(page)})
	case err != nil:
		fail(w, err)
	default:
		clearCookie(w, signInCookieName)
		letIn(w, r, signedIn)
	}
}

// wrongCodeOf is what a form of the second step says of a code that is not right.
func wrongCodeOf(page string) string {
	if page == "sign-in-recovery-code" {
		return api.MessageWrongRecoveryCode
	}
	return api.MessageWrongCode
}

// isFieldError says whether err is a refusal of a field.
func isFieldError(err error) bool {
	var fieldError *accounts.FieldError
	return errors.As(err, &fieldError)
}
