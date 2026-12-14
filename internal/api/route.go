package api

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"serverpanel/internal/accounts"
)

// This file holds the table of routes. A route is registered with everything the API needs to
// know about it: who may call it, what the Activity log says of it, whether it adds data under the
// disk space limit, and the types of its body and its answer for the OpenAPI description. A route
// cannot be added without them, so nothing about a route is kept in a second place to forget.

// reach says which callers a route lets in.
type reach int

const (
	// reachByMethod is the reach most routes have: a GET reads, and every other method changes.
	reachByMethod reach = iota
	// reachOwnSession lets in only a session of the account itself that nobody works in as it:
	// the routes about the account's own way in.
	reachOwnSession
	// reachSessions lets in every session, also one somebody works in as the account, and no
	// API token: signing out.
	reachSessions
	// reachDeployers also lets in a token that deploys the domain in the route's path.
	reachDeployers
	// reachAnyone lets in a request without a secret: the routes of the way in.
	reachAnyone
)

// dataUse says whether a route adds data to an account's home or databases.
type dataUse int

const (
	// dataUseNone is a route the disk space limit does not concern: a GET, or a route above User level.
	dataUseNone dataUse = iota
	addsNoData
	addsData
)

// route is one route of the API.
type route struct {
	method string
	// path is the address with its {names}, as http.ServeMux takes it.
	path string
	// level is the level the caller's account must have; "" for a route of reachAnyone.
	level accounts.Level
	reach reach
	// activity is what the Activity log says of a route that changes something.
	activity activityPhrase
	// data says whether a route at User level that changes something adds data.
	data dataUse
	// summary is the route's line in the OpenAPI description.
	summary string
	// status is the status of an answer that went well; answer is a value of its type, nil for none.
	status int
	answer any
	// bodyLimit is the most a body may hold; 0 is maxBodyBytes.
	bodyLimit int64
	serve     serving
}

// serving is a route's handler with the type of the body it reads, nil for none.
type serving struct {
	request reflect.Type
	serve   func(w http.ResponseWriter, r *http.Request, from caller, bodyLimit int64)
}

// plain serves a route that reads no body.
func plain(handle func(w http.ResponseWriter, r *http.Request, from caller)) serving {
	return serving{serve: func(w http.ResponseWriter, r *http.Request, from caller, _ int64) {
		handle(w, r, from)
	}}
}

// takes serves a route that reads a body of type T, which the handler gets only when it is one
// readBody accepts.
func takes[T any](handle func(w http.ResponseWriter, r *http.Request, from caller, body T)) serving {
	return serving{request: reflect.TypeFor[T](), serve: func(w http.ResponseWriter, r *http.Request, from caller, bodyLimit int64) {
		body, isRead := readBody[T](w, r, bodyLimit)
		if isRead {
			handle(w, r, from, body)
		}
	}}
}

// pattern is the route's pattern as http.ServeMux takes it and as Request.Pattern names it.
func (entry route) pattern() string {
	return entry.method + " " + entry.path
}

// isChanging says whether the route changes something, which is everything but a GET.
func (entry route) isChanging() bool {
	return entry.method != http.MethodGet
}

// check panics on a route registered without what its kind needs. It runs when the handler is
// made, so a forgotten phrase or disk rule stops the panel at its start, and every test with it.
func (entry route) check() {
	problem := ""
	switch {
	case !strings.HasPrefix(entry.path, PathPrefix):
		problem = "is not under " + PathPrefix
	case entry.summary == "":
		problem = "has no summary"
	case entry.status == 0:
		problem = "has no status"
	case entry.serve.serve == nil:
		problem = "has no handler"
	case (entry.reach == reachAnyone) != (entry.level == ""):
		problem = "has a level and lets anyone in, or neither"
	case entry.isChanging() && entry.reach != reachAnyone && entry.activity.when == 0:
		problem = "changes something without a phrase for the Activity log"
	case entry.isChanging() && entry.level == accounts.LevelUser && entry.data == dataUseNone:
		problem = "changes something at User level without saying whether it adds data"
	case (!entry.isChanging() || entry.level != accounts.LevelUser) && entry.data != dataUseNone:
		problem = "says whether it adds data, which only a changing route at User level does"
	}
	if problem != "" {
		panic(fmt.Sprintf("the API route %s %s", entry.pattern(), problem))
	}
}
