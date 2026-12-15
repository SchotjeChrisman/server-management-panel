// Package api holds the panel's JSON API: everything the panel does, for a third-party client and
// for the panel's own pages, which call it in-process. A client names itself with
// "Authorization: Bearer <secret>", an API token or a session token; cookies are not looked at
// here. A page hands the API the session its guard already resolved (WithSession). Each route
// does what it does through the same service methods as before, by the same rules, and the route
// table (route.go) holds who may call it, what the Activity log says of it and whether it adds
// data under the disk space limit. GET /api/v1/openapi.json describes every route.
//
// Where what is:
//
//	handler.go       the handler, the callers, the order of the guards
//	route.go         the route table
//	caller.go        who a request comes from and what it may reach
//	body.go          reading a JSON body
//	answer.go        answers and errors
//	activitylog.go   writing the Activity log around a route
//	schema.go        the JSON Schema of the Go types
//	openapi.go       the OpenAPI description
//	sessions.go      signing in and out, the signed-in devices, sign in as
//	account.go       the account's own password, two-step sign-in and appearance
//	tokens.go        API tokens
//	public.go        first run and lost password
//	accounts.go      the accounts of each role at each level, and their passwords
//	create.go        creating an account, with its first domain and welcome message
//	welcome.go       the welcome message of new accounts
//	messages.go      the Message system: messages, tickets and their answers
//	packages.go      the caller's own packages
//	limits.go        an account's limits and usage
//	bandwidth.go     the bandwidth per day
//	domains.go       the lists of domains
//	recentactivity.go  what the Activity log says was done for the caller's account
//	deployments.go   deployments
package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/deployments"
	"serverpanel/internal/dns"
	"serverpanel/internal/ips"
	"serverpanel/internal/lostpassword"
	"serverpanel/internal/mail"
	"serverpanel/internal/messages"
	"serverpanel/internal/notify"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/sites"
	"serverpanel/internal/usage"
	"serverpanel/internal/welcome"
)

// PathPrefix is the path every route of the API is under; register the handler for it.
const PathPrefix = "/api/"

// Parts is what the API is made of. The program puts it together and hands it to NewHandler.
type Parts struct {
	Accounts      *accounts.Service
	Tokens        *apitokens.Service
	Sessions      *signin.Sessions
	FirstRun      *signin.FirstRun
	LostPassword  *lostpassword.Service
	Settings      *settings.Store
	Notifications *notify.Service
	Activity      *activity.Log
	Sites         *sites.Service
	IPs           *ips.Service
	DNS           *dns.Service
	Usage         *usage.Service
	Deployments   *deployments.Service
	Welcome       *welcome.Store
	Messages      *messages.Service
	Mail          *mail.Service
	// IsOverDiskLimit says whether the last count found an account at or over its disk space limit.
	IsOverDiskLimit func(ctx context.Context, username string) (bool, error)
	// SetupCodePath is where first run's setup code is, which the API names to whoever asks.
	SetupCodePath string
	// Now is the clock.
	Now func() time.Time
}

type handler struct {
	accounts        *accounts.Service
	tokens          *apitokens.Service
	sessions        *signin.Sessions
	firstRun        *signin.FirstRun
	lostPassword    *lostpassword.Service
	settings        *settings.Store
	notifications   *notify.Service
	activity        *activity.Log
	sites           *sites.Service
	ips             *ips.Service
	dns             *dns.Service
	usage           *usage.Service
	deployments     *deployments.Service
	welcomes        *welcome.Store
	messages        *messages.Service
	mail            *mail.Service
	isOverDiskLimit func(ctx context.Context, username string) (bool, error)
	setupCodePath   string
	now             func() time.Time

	routes *http.ServeMux
	// table is every route, in the order they were added, for the OpenAPI description.
	table []route
}

// NewHandler returns the API with every route.
func NewHandler(parts Parts) http.Handler {
	api := &handler{
		accounts: parts.Accounts, tokens: parts.Tokens, sessions: parts.Sessions, firstRun: parts.FirstRun,
		lostPassword: parts.LostPassword, settings: parts.Settings, notifications: parts.Notifications,
		activity: parts.Activity, sites: parts.Sites, ips: parts.IPs, dns: parts.DNS, usage: parts.Usage, deployments: parts.Deployments,
		welcomes: parts.Welcome, messages: parts.Messages, mail: parts.Mail,
		isOverDiskLimit: parts.IsOverDiskLimit, setupCodePath: parts.SetupCodePath, now: parts.Now,
		routes: http.NewServeMux(),
	}
	api.addSessionRoutes()
	api.addAccountRoutes()
	api.addTokenRoutes()
	api.addPublicRoutes()
	api.addAccountsRoutes()
	api.addPackageRoutes()
	api.addMessageRoutes()
	api.addIPRoutes()
	api.addDeploymentRoutes()
	api.addBandwidthRoutes()
	api.addDomainRoutes()
	api.addRecentActivityRoutes()
	api.addDescriptionRoute()
	api.routes.HandleFunc(PathPrefix, api.answerNoRoute)
	return api
}

// add registers a route behind the guards its entry in the table asks for.
func (api *handler) add(entry route) {
	entry.check()
	if entry.bodyLimit == 0 {
		entry.bodyLimit = maxBodyBytes
	}
	api.table = append(api.table, entry)
	api.routes.HandleFunc(entry.pattern(), func(w http.ResponseWriter, r *http.Request) {
		api.serveRoute(w, r, entry)
	})
}

func (api *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	api.routes.ServeHTTP(w, r)
}

// serveRoute runs the guards of a route in their order: who the caller is, whether it may reach
// the route, the disk space limit, and the Activity log around the handler.
func (api *handler) serveRoute(w http.ResponseWriter, r *http.Request, entry route) {
	if entry.reach == reachAnyone {
		entry.serve.serve(w, r, caller{}, entry.bodyLimit)
		return
	}
	from, isKnown := api.identify(w, r)
	if !isKnown {
		return
	}
	if refusal := from.refusalOf(entry, r); refusal != "" {
		answerError(w, http.StatusForbidden, refusal)
		return
	}
	r = withCaller(r, from)
	if entry.data == addsData && api.isRefusedForDisk(w, r, from.account.Username) {
		return
	}
	serve := func(w http.ResponseWriter, r *http.Request) { entry.serve.serve(w, r, from, entry.bodyLimit) }
	if entry.isChanging() {
		api.recorded(w, r, entry, from, serve)
		return
	}
	serve(w, r)
}

// answerNoRoute answers an address the API has no route for, and says so only to a caller it knows.
func (api *handler) answerNoRoute(w http.ResponseWriter, r *http.Request) {
	if _, isKnown := api.identify(w, r); isKnown {
		answerError(w, http.StatusNotFound, messageNoRoute)
	}
}

// inProcessKey is the key under which a page hands the API the session its guard resolved.
type inProcessKey struct{}

// inProcess is a session a page resolved, with its secret.
type inProcess struct {
	session signin.Session
	token   string
}

// WithSession returns a context in which a request to the API comes from this session, which the
// page's guard has already resolved from the cookie that holds token. Nothing from the network can
// put a value in a request's context, so only the panel's own pages reach the API this way.
func WithSession(ctx context.Context, session signin.Session, token string) context.Context {
	return context.WithValue(ctx, inProcessKey{}, inProcess{session: session, token: token})
}

// identify returns the caller of a request, or answers the request itself and says the caller is
// not known. A request a page made in-process is its page's session. A secret that is missing or
// no API token that counts is counted against the address like a failed sign-in, and an address
// the brake holds is refused; a session token that finds no session is not counted, as it may
// have run out, and the brake does not stand before sessions, as it does not on the pages.
func (api *handler) identify(w http.ResponseWriter, r *http.Request) (caller, bool) {
	if page, isFromPage := r.Context().Value(inProcessKey{}).(inProcess); isFromPage {
		return caller{account: page.session.Account, session: page.session, sessionToken: page.token}, true
	}
	secret := secretOf(r)
	if signin.LooksLikeSessionToken(secret) {
		session, err := api.sessions.Session(r.Context(), secret, r.RemoteAddr)
		if errors.Is(err, signin.ErrNotSignedIn) {
			answerNoSecret(w)
			return caller{}, false
		}
		if err != nil {
			fail(w, err)
			return caller{}, false
		}
		return caller{account: session.Account, session: session, sessionToken: secret}, true
	}
	var found caller
	err := api.sessions.AttemptFrom(r.RemoteAddr, func() (credentialWasWrong bool, err error) {
		found.token, found.account, err = api.tokens.Authenticate(r.Context(), secret)
		return errors.Is(err, apitokens.ErrNoToken), err
	})
	switch {
	case errors.Is(err, signin.ErrBlocked):
		answerError(w, http.StatusTooManyRequests, messageBlocked)
	case errors.Is(err, apitokens.ErrNoToken):
		answerNoSecret(w)
	case err != nil:
		fail(w, err)
	default:
		return found, true
	}
	return caller{}, false
}

func answerNoSecret(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	answerError(w, http.StatusUnauthorized, messageNoSecret)
}

// isRefusedForDisk answers a route that adds data to an account at or over its disk space limit,
// and says whether it did.
func (api *handler) isRefusedForDisk(w http.ResponseWriter, r *http.Request, username string) bool {
	isOver, err := api.isOverDiskLimit(r.Context(), username)
	if err != nil {
		fail(w, err)
		return true
	}
	if isOver {
		answer(w, http.StatusUnprocessableEntity, ErrorAnswer{Error: usage.OverDiskLimitText, Code: CodeOverDiskLimit})
	}
	return isOver
}
