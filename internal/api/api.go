// Package api holds the JSON routes a script uses with an API token. A request is taken by its
// header "Authorization: Bearer <token>" alone: cookies are not looked at here. The token acts
// as its owner at Admin level, through the same methods of the account service and so by the
// same rules as the pages.
//
//	GET  /api/v1/accounts                                every account, or those of ?role=admin|reseller|user
//	GET  /api/v1/accounts/{username}                     one account
//	POST /api/v1/accounts/{username}/suspend             set its suspended mark
//	POST /api/v1/accounts/{username}/unsuspend           take its suspended mark away
//	POST /api/v1/domains/{domain}/deployments            start a deployment, as "Deploy now" does
//	GET  /api/v1/domains/{domain}/deployments/{number}   how one deployment of the domain went
//
// A deploy token reaches the two routes of its own domain and nothing else.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/deployments"
	"serverpanel/internal/signin"
	"serverpanel/internal/sites"
)

// PathPrefix is the path every route of the API is under; register the handler for it.
const PathPrefix = "/api/"

const authorizationScheme = "Bearer "

// The sentences of the answers that are no refusal of the account service.
const (
	messageNoToken    = "Send an API token that counts as: Authorization: Bearer <token>."
	messageBlocked    = "Too many requests without a token that counts came from this address. Try again in an hour."
	messageNotAllowed = "Not allowed, or there is no such account."
	messageReadOnly   = "This token can only read."
	messageNoRoute    = "The API has no such route."
	messageWrongRole  = "The role is admin, reseller or user."
	messageFailed     = "The panel could not do this. The log on the server says why."
	messageOnlyDeploy = "This token can only deploy its own domain."
)

// The paths of the deployment routes, which a deploy token reaches too.
const (
	startDeploymentPath = "POST /api/v1/domains/{domain}/deployments"
	showDeploymentPath  = "GET /api/v1/domains/{domain}/deployments/{number}"
)

type handler struct {
	accounts    *accounts.Service
	tokens      *apitokens.Service
	sessions    *signin.Sessions
	activity    *activity.Log
	sites       *sites.Service
	deployments *deployments.Service
	now         func() time.Time
	// routes are every route, for a token that reads or does everything; deployRoutes are the
	// routes of a deploy token.
	routes       *http.ServeMux
	deployRoutes *http.ServeMux
}

// NewHandler returns the API. The sessions lend it the brake of the address: a request without
// a token that counts is counted like a failed sign-in. now is the clock.
func NewHandler(accountService *accounts.Service, tokens *apitokens.Service, sessions *signin.Sessions, activityLog *activity.Log,
	domains *sites.Service, deploymentService *deployments.Service, now func() time.Time) http.Handler {
	api := &handler{
		accounts: accountService, tokens: tokens, sessions: sessions, activity: activityLog, sites: domains, deployments: deploymentService,
		now: now, routes: http.NewServeMux(), deployRoutes: http.NewServeMux(),
	}
	api.routes.HandleFunc("GET /api/v1/accounts", api.listAccounts)
	api.routes.HandleFunc("GET /api/v1/accounts/{username}", api.showAccount)
	api.routes.HandleFunc("POST /api/v1/accounts/{username}/suspend", api.setSuspended(true))
	api.routes.HandleFunc("POST /api/v1/accounts/{username}/unsuspend", api.setSuspended(false))
	api.routes.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		answerError(w, http.StatusNotFound, messageNoRoute)
	})
	for _, routes := range []*http.ServeMux{api.routes, api.deployRoutes} {
		routes.HandleFunc(startDeploymentPath, api.startDeployment)
		routes.HandleFunc(showDeploymentPath, api.showDeployment)
	}
	api.deployRoutes.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		answerError(w, http.StatusForbidden, messageOnlyDeploy)
	})
	return api
}

// caller is who a request comes from: the token it carried, and the token's owner as that
// account stands at this moment.
type caller struct {
	token apitokens.Token
	owner accounts.Account
}

type callerKey struct{}

func callerOf(r *http.Request) caller {
	found, _ := r.Context().Value(callerKey{}).(caller)
	return found
}

// ServeHTTP lets a request through to its route only with a token that counts. A missing,
// unknown, revoked or ended token all get the same answer.
func (api *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A header without the scheme leaves no token: CutPrefix would hand back the whole header.
	secret, hasScheme := strings.CutPrefix(r.Header.Get("Authorization"), authorizationScheme)
	if !hasScheme {
		secret = ""
	}
	var found caller
	err := api.sessions.AttemptFrom(r.RemoteAddr, func() (credentialWasWrong bool, err error) {
		found.token, found.owner, err = api.tokens.Authenticate(r.Context(), secret)
		return errors.Is(err, apitokens.ErrNoToken), err
	})
	switch {
	case errors.Is(err, signin.ErrBlocked):
		answerError(w, http.StatusTooManyRequests, messageBlocked)
	case errors.Is(err, apitokens.ErrNoToken):
		w.Header().Set("WWW-Authenticate", "Bearer")
		answerError(w, http.StatusUnauthorized, messageNoToken)
	case err != nil:
		fail(w, err)
	case found.token.Can == apitokens.CanDeploy:
		api.deployRoutes.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, found)))
	default:
		api.routes.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, found)))
	}
}

// account is one account as the API gives it. It holds no password hash and no comment.
type account struct {
	Username    string `json:"username"`
	Role        string `json:"role"`
	Creator     string `json:"creator"`
	Email       string `json:"email"`
	Package     string `json:"package"`
	Suspended   bool   `json:"suspended"`
	NotFinished bool   `json:"not_finished"`
}

func accountOf(stored accounts.Account) account {
	return account{
		Username:    stored.Username,
		Role:        string(stored.Role),
		Creator:     stored.Creator,
		Email:       stored.Email,
		Package:     stored.PackageName,
		Suspended:   stored.Suspended,
		NotFinished: stored.NotFinished,
	}
}

// accountList is the answer of the list. It is an object so that it can grow, by paging for one.
type accountList struct {
	Accounts []account `json:"accounts"`
}

var everyRole = []accounts.Role{accounts.RoleAdmin, accounts.RoleReseller, accounts.RoleUser}

func (api *handler) listAccounts(w http.ResponseWriter, r *http.Request) {
	roles := everyRole
	if asked := accounts.Role(r.URL.Query().Get("role")); asked != "" {
		if asked != accounts.RoleAdmin && asked != accounts.RoleReseller && asked != accounts.RoleUser {
			answerError(w, http.StatusUnprocessableEntity, messageWrongRole)
			return
		}
		roles = []accounts.Role{asked}
	}
	list := accountList{Accounts: []account{}}
	for _, role := range roles {
		withRole, err := api.accounts.Accounts(r.Context(), callerOf(r).owner, accounts.LevelAdmin, role)
		if err != nil {
			answerServiceError(w, err)
			return
		}
		for _, stored := range withRole {
			list.Accounts = append(list.Accounts, accountOf(stored))
		}
	}
	answer(w, http.StatusOK, list)
}

func (api *handler) showAccount(w http.ResponseWriter, r *http.Request) {
	stored, err := api.accounts.Account(r.Context(), callerOf(r).owner, accounts.LevelAdmin, r.PathValue("username"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, accountOf(stored))
}

// setSuspended returns the route that sets the suspended mark to what its name says, whatever
// the mark was. It needs a token that can do everything.
func (api *handler) setSuspended(suspended bool) http.HandlerFunc {
	verb := "Unsuspend"
	if suspended {
		verb = "Suspend"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		from := callerOf(r)
		if from.token.Can != apitokens.CanEverything {
			answerError(w, http.StatusForbidden, messageReadOnly)
			return
		}
		username := r.PathValue("username")
		started := api.now()
		err := api.accounts.SetSuspended(r.Context(), from.owner, accounts.LevelAdmin, username, suspended)
		if err != nil {
			if !isRefusal(err) {
				// The name in the address was not checked, so the entry does without it.
				api.record(r, from, verb+" an account", activity.ForServer, started, activity.Failed)
			}
			answerServiceError(w, err)
			return
		}
		// The account service found the account, so the name in the address is a username as stored.
		stored, err := api.accounts.Account(r.Context(), from.owner, accounts.LevelAdmin, username)
		if err != nil {
			answerServiceError(w, err)
			return
		}
		api.record(r, from, verb+" "+string(stored.Role)+" "+username, username, started, activity.Done)
		answer(w, http.StatusOK, accountOf(stored))
	}
}

// record writes what a token did to Activity. The change is made by then, so an entry that
// cannot be written goes to the log and the request is answered as it went.
func (api *handler) record(r *http.Request, from caller, what, forWhom string, started time.Time, result activity.Result) {
	err := api.activity.Record(r.Context(), activity.Entry{
		What:      what,
		For:       forWhom,
		StartedBy: activity.StartedByToken(from.owner.Username, from.token.Name),
		Started:   started,
		Took:      api.now().Sub(started),
		Result:    result,
	})
	if err != nil {
		log.Print(err)
	}
}

// isRefusal says whether the account service refused what was asked, as opposed to failing at it.
func isRefusal(err error) bool {
	var fieldError *accounts.FieldError
	return errors.As(err, &fieldError) || errors.Is(err, accounts.ErrNotAllowed)
}

// answerServiceError answers a request the account service did not carry out: 403 when the owner
// may not do this or no such account exists, 422 with the reason when a rule refuses it, and
// 500 for a failure of the panel.
func answerServiceError(w http.ResponseWriter, err error) {
	var fieldError *accounts.FieldError
	switch {
	case errors.Is(err, accounts.ErrNotAllowed):
		answerError(w, http.StatusForbidden, messageNotAllowed)
	case errors.As(err, &fieldError):
		answerError(w, http.StatusUnprocessableEntity, fieldError.Message)
	default:
		fail(w, err)
	}
}

// fail answers a request the panel could not carry out. Why goes to the log, not to the script.
func fail(w http.ResponseWriter, err error) {
	log.Printf("a request of the API failed: %v", err)
	answerError(w, http.StatusInternalServerError, messageFailed)
}

// errorAnswer is the body of every answer that is an error.
type errorAnswer struct {
	Error string `json:"error"`
}

func answerError(w http.ResponseWriter, status int, sentence string) {
	answer(w, status, errorAnswer{Error: sentence})
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("an answer of the API could not be written: %v", err)
	}
}
