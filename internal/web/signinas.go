package web

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
)

func (pages accountPages) signInAsPath(username string) string {
	return pages.accountPath(username) + "/sign-in-as"
}

// maySignInAs says whether the request's session may go on as the account from these pages.
// Somebody who already works as another account does not go on to a third.
func (pages accountPages) maySignInAs(r *http.Request, actor, account accounts.Account) bool {
	return !sessionOf(r).IsActing() && accounts.May(actor, pages.level, accounts.ActionSignInAs, account)
}

// signInAsButtons is the "Sign in as" button of an account's page, for whoever may use it.
func (pages accountPages) signInAsButtons(r *http.Request, actor, account accounts.Account) []Link {
	if !pages.maySignInAs(r, actor, account) {
		return nil
	}
	return []Link{{Name: "Sign in as " + account.Username, Path: pages.signInAsPath(account.Username)}}
}

// signInAs ends the actor's own session and begins one of the account in the path, in which
// the actor works as that account. There is no way back but signing out and in again.
func (pages accountPages) signInAs(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	// These pages are about one role, so the address of a reseller does not sign in as a user.
	account, found := pages.accountInPath(w, r, actor)
	if !found {
		return
	}
	signedIn, err := pages.site.sessions.SignInAs(r.Context(), sessionToken(r), pages.level, account.Username, browserOf(r))
	switch {
	case errors.Is(err, accounts.ErrNotAllowed):
		refuse(w)
	case errors.Is(err, signin.ErrNotSignedIn):
		pages.site.sendToSignIn(w, r)
	case err != nil:
		fail(w, err)
	default:
		setSessionCookie(w, signedIn)
		http.Redirect(w, r, "/", http.StatusSeeOther)
	}
}
