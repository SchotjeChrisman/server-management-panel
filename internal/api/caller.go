package api

import (
	"context"
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/signin"
)

// This file holds who a request comes from. A request names its caller with
// "Authorization: Bearer <secret>", and the secret is either an API token or the token of a
// session: the one a page's cookie holds, which the pages pass on when they call the API, or one
// a client got by signing in through the API. Cookies are not looked at here.

const authorizationScheme = "Bearer "

// caller is who a request comes from.
type caller struct {
	// account is the account the request acts as: the token's owner, or the account of the session.
	account accounts.Account
	// token is the API token the request came with; its zero value for a session.
	token apitokens.Token
	// session is the session the request came with, and sessionToken its secret; their zero
	// values for an API token.
	session      signin.Session
	sessionToken string
}

type callerKey struct{}

func callerOf(r *http.Request) caller {
	found, _ := r.Context().Value(callerKey{}).(caller)
	return found
}

func withCaller(r *http.Request, from caller) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), callerKey{}, from))
}

// isToken says whether the request came with an API token rather than a session.
func (from caller) isToken() bool {
	return from.token.ID != 0
}

// isActing says whether somebody works as the account: in a session begun with Sign in as.
func (from caller) isActing() bool {
	return from.session.IsActing()
}

// startedBy names the caller in the Activity log: the account, "chris as hostco", or
// "chris (token Deploy from CI)".
func (from caller) startedBy() string {
	switch {
	case from.isToken():
		return activity.StartedByToken(from.account.Username, from.token.Name)
	case from.isActing():
		return activity.StartedByActing(from.session.ActingFor, from.account.Username)
	}
	return from.account.Username
}

// refusalOf says why the caller may not call this route at all, before the route looks at what it
// is asked, or "" when it may: its account must have the route's level, and its kind of secret
// must reach the route.
func (from caller) refusalOf(entry route, r *http.Request) string {
	if !accounts.HasLevel(from.account.Role, entry.level) {
		return messageNotAllowed
	}
	switch entry.reach {
	case reachOwnSession:
		if from.isToken() || from.isActing() {
			return messageOwnSession
		}
		return ""
	case reachSessions:
		if from.isToken() {
			return messageSessionsOnly
		}
		return ""
	case reachDeployers:
		if from.token.Can == apitokens.CanDeploy && from.token.Domain == r.PathValue("domain") {
			return ""
		}
	}
	switch {
	case from.token.Can == apitokens.CanDeploy:
		return messageOnlyDeploy
	case from.token.Can == apitokens.CanRead && entry.isChanging():
		return messageReadOnly
	}
	return ""
}

// secretOf returns the secret a request names its caller with, or "" when it names none.
func secretOf(r *http.Request) string {
	// A header without the scheme leaves no secret: CutPrefix would hand back the whole header.
	secret, hasScheme := strings.CutPrefix(r.Header.Get("Authorization"), authorizationScheme)
	if !hasScheme {
		return ""
	}
	return secret
}
