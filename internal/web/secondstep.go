package web

import (
	"errors"
	"net/http"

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
	isPending, err := site.sessions.HasPendingSignIn(r.Context(), cookieValue(r, signInCookieName))
	if err != nil {
		fail(w, err)
		return
	}
	if !isPending {
		http.Redirect(w, r, signInPath, http.StatusSeeOther)
		return
	}
	showPage(w, http.StatusOK, page, SecondStep{})
}

func (site *site) enterCode(w http.ResponseWriter, r *http.Request) {
	signedIn, err := site.sessions.EnterCode(r.Context(), cookieValue(r, signInCookieName),
		r.PostFormValue(signin.FieldCode), r.PostForm.Has(fieldTrustDevice), browserOf(r))
	site.answerSecondStep(w, r, "sign-in-code", "This is not the code your authenticator app shows now.", signedIn, err)
}

func (site *site) enterRecoveryCode(w http.ResponseWriter, r *http.Request) {
	signedIn, err := site.sessions.EnterRecoveryCode(r.Context(), cookieValue(r, signInCookieName),
		r.PostFormValue(fieldRecoveryCode), browserOf(r))
	site.answerSecondStep(w, r, "sign-in-recovery-code", "This is not a recovery code of your account that is still unused.", signedIn, err)
}

// answerSecondStep answers either form of the second step: into the panel, the form again with
// what was wrong, or back to the sign-in page when no sign-in waits any more.
func (site *site) answerSecondStep(w http.ResponseWriter, r *http.Request, page, wrongCodeMessage string, signedIn signin.SignedIn, err error) {
	switch {
	case errors.Is(err, signin.ErrNoPendingSignIn):
		clearCookie(w, signInCookieName)
		http.Redirect(w, r, signInPath, http.StatusSeeOther)
	case errors.Is(err, signin.ErrWrongCode):
		showPage(w, statusRefusedForm, page, SecondStep{Error: wrongCodeMessage})
	case errors.Is(err, signin.ErrBlocked):
		showPage(w, http.StatusTooManyRequests, page, SecondStep{Error: blockedAddressMessage})
	case errors.Is(err, signin.ErrAccountBlocked):
		showPage(w, http.StatusTooManyRequests, page, SecondStep{Error: blockedAccountMessage})
	case err != nil:
		fail(w, err)
	default:
		clearCookie(w, signInCookieName)
		site.letIn(w, r, signedIn)
	}
}
