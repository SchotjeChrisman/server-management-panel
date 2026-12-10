package web

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
)

const sessionCookieName = "panel_session"

// setSessionCookie hands the browser the token of a new session. The cookie has no end date:
// the browser drops it when it closes, and the session itself ends on the server.
// It is not marked Secure, because this milestone serves plain HTTP.
func setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// sessionToken returns the token the browser sent, or "" when it sent none.
func sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// levelHandler handles a request to a page of one level. actor is the signed-in account, read
// from the database for this request; hand it to the account service as it is.
type levelHandler func(w http.ResponseWriter, r *http.Request, actor accounts.Account)

// at guards a route of a level: the handler runs only for a session whose account has that level.
// A visitor without a session is sent to sign in; an account without the level is refused.
func (site *site) at(level accounts.Level, handler levelHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, err := site.sessions.Account(r.Context(), sessionToken(r))
		if errors.Is(err, signin.ErrNotSignedIn) {
			site.sendToSignIn(w, r)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		if !accounts.HasLevel(actor.Role, level) {
			refuse(w)
			return
		}
		handler(w, r, actor)
	})
}

// sendToSignIn sends a visitor without a session to the sign-in page, or to first run while
// there is no account to sign in to.
func (site *site) sendToSignIn(w http.ResponseWriter, r *http.Request) {
	isOpen, err := site.firstRun.IsOpen(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if isOpen {
		http.Redirect(w, r, "/first-run", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
}
