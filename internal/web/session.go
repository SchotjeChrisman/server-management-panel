package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/signin"
)

// The "__Host-" prefix makes a browser take a cookie only from the panel itself, over HTTPS
// and without a Domain, so a site on a neighbouring name cannot plant one of these names.
const (
	sessionCookieName = "__Host-panel_session"
	// signInCookieName holds the token of a sign-in that waits for its second step.
	signInCookieName = "__Host-panel_signin"
	// deviceCookieName holds the token a browser is known by from one sign-in to the next.
	deviceCookieName = "__Host-panel_device"
)

// untilBrowserCloses is the life of a cookie without an end date: the browser drops it when it
// closes, and what it stands for ends on the server.
const untilBrowserCloses = time.Duration(0)

func setCookie(w http.ResponseWriter, name, value string, lasts time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   int(lasts / time.Second),
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// cookieValue returns what the browser sent under this name, or "" when it sent nothing.
func cookieValue(r *http.Request, name string) string {
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// setSessionCookie hands the browser the token of a session that has just begun. A session that
// is kept gets a cookie that lasts as long as the session can; any other cookie has no end date.
func setSessionCookie(w http.ResponseWriter, token string, isKept bool) {
	lasts := untilBrowserCloses
	if isKept {
		lasts = signin.KeptSessionLasts
	}
	setCookie(w, sessionCookieName, token, lasts)
}

func clearSessionCookie(w http.ResponseWriter) {
	clearCookie(w, sessionCookieName)
}

// sessionToken returns the token the browser sent, or "" when it sent none.
func sessionToken(r *http.Request) string {
	return cookieValue(r, sessionCookieName)
}

// levelHandler handles a request to a page of one level. actor is the signed-in account, read
// from the database for this request; hand it to the account service as it is.
type levelHandler func(w http.ResponseWriter, r *http.Request, actor accounts.Account)

// sessionKey is the key under which at keeps the request's session in the request's context.
type sessionKey struct{}

// sessionOf returns the session of a request that passed at: who works in it beside the account,
// and the name it has in the list of signed-in devices.
func sessionOf(r *http.Request) signin.Session {
	session, _ := r.Context().Value(sessionKey{}).(signin.Session)
	return session
}

// appearanceKey is the key under which at keeps whether the account chose the dark appearance.
type appearanceKey struct{}

// prefersDark says whether the account of a request that passed at chose the dark appearance,
// which the frame of every page shows.
func prefersDark(r *http.Request) bool {
	isDark, _ := r.Context().Value(appearanceKey{}).(bool)
	return isDark
}

// at guards a route of a level: the handler runs only for a session whose account has that level.
// A visitor without a session is sent to sign in; an account without the level is refused.
// A POST at User level passes the guard of the disk space limit (diskguard.go), and what a POST
// does is written to the Activity log (activitylog.go).
func (site *site) at(level accounts.Level, handler levelHandler) http.Handler {
	return site.guard(level, handler, false)
}

// through guards a route of a level whose handler does what it does through the API: as at, but
// the API writes the Activity log and holds the disk space limit, so the guard does neither.
func (site *site) through(level accounts.Level, handler levelHandler) http.Handler {
	return site.guard(level, handler, true)
}

// guard is at, or with isThroughAPI through.
func (site *site) guard(level accounts.Level, handler levelHandler, isThroughAPI bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := site.sessions.Session(r.Context(), sessionToken(r), r.RemoteAddr)
		if errors.Is(err, signin.ErrNotSignedIn) {
			site.sendToSignIn(w, r)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		if !accounts.HasLevel(session.Account.Role, level) {
			refuse(w)
			return
		}
		isDark, err := site.accounts.PrefersDark(r.Context(), session.Account)
		if err != nil {
			fail(w, err)
			return
		}
		ctx := context.WithValue(r.Context(), sessionKey{}, session)
		ctx = context.WithValue(ctx, appearanceKey{}, isDark)
		ctx = context.WithValue(ctx, waitingKey{}, site.waitingCountOf(r, session.Account))
		ctx = context.WithValue(ctx, bellKey{}, site.bellOf(r, session.Account))
		ctx = context.WithValue(ctx, groupsKey{}, site.groupsReader(r, session.Account))
		if r.Method == http.MethodPost && !isThroughAPI {
			if level == accounts.LevelUser && site.isRefusedForDisk(w, r.WithContext(ctx), session.Account) {
				return
			}
			site.recorded(w, r.WithContext(ctx), session, handler)
			return
		}
		handler(w, r.WithContext(ctx), session.Account)
	})
}

// highestLevel is the highest of the levels an account has.
func highestLevel(account accounts.Account) accounts.Level {
	return accounts.Levels(account.Role)[0]
}

// atHighestLevel guards a route of the Message system, which an account has at its highest level
// only: an admin's is at Admin level, and at Reseller and User level it has none.
func (site *site) atHighestLevel(level accounts.Level, handler levelHandler) http.Handler {
	return site.through(level, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		if highestLevel(actor) != level {
			refuse(w)
			return
		}
		handler(w, r, actor)
	})
}

// asItself guards a route about the account's own way in: its password, its second step and
// its devices. Those are for the account's owner and not for somebody who signed in as it.
func (site *site) asItself(handler levelHandler) http.Handler {
	return site.through(accounts.LevelUser, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		if sessionOf(r).IsActing() {
			refuse(w)
			return
		}
		handler(w, r, actor)
	})
}

// sendToSignIn sends a visitor without a session to the sign-in page, or to first run while
// there is no account to sign in to.
func (site *site) sendToSignIn(w http.ResponseWriter, r *http.Request) {
	var firstRun api.FirstRun
	if err := site.callAPI(r, http.MethodGet, "/api/v1/first-run", nil, &firstRun); err != nil {
		fail(w, err)
		return
	}
	if firstRun.IsOpen {
		http.Redirect(w, r, "/first-run", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/sign-in", http.StatusSeeOther)
}
