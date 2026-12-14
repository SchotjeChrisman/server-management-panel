package api

import (
	"context"
	"log"
	"net/http"
	"slices"

	"serverpanel/internal/activity"
)

// This file holds how the API writes to the Activity log. Every route that changes something has
// its phrase in the route table, and the API writes the entry around the handler, so the handlers
// and the packages they call do not know the log. What changes the server step by step is the
// exception: its handler hands the job a watcher of the log (watchJobs), which writes the entry
// while the job runs. "What" is a phrase of the program with a name the handler or the job
// accepted behind it; it is never text someone typed, except the name of an API token.

// activityWhen says for which callers a route is written to the log.
type activityWhen int

const (
	// fromActingCaller is written when somebody works as another account, so that "chris as
	// hostco" stands in the log for whatever hostco's users see as coming from hostco, and for
	// every API token, so that what a script did can be told from what its owner did.
	fromActingCaller activityWhen = iota + 1
	// always is written for every caller.
	always
	// asNoted is written for every caller by the handler, which names each thing it did with
	// noteActivity, or hands what changes the server step by step a watcher from watchJobs,
	// which writes the entry of each job while it runs. The API writes only that the request
	// failed, and only when no job has an entry that says so.
	asNoted
	// asNotedWhenActing is asNoted for the callers of fromActingCaller only.
	asNotedWhenActing
)

// activityPhrase is what the log says about one route that changes something.
type activityPhrase struct {
	// what is said was done. A route with a name in its address gets that name behind it:
	// "Modify reseller" becomes "Modify reseller hostco".
	what string
	when activityWhen
	// isAboutServer says the route changes the server and no account.
	isAboutServer bool
}

// addressNames are the names a route has for the one thing its address names: an account, a
// package, or a message or ticket.
var addressNames = []string{"username", "name", "number"}

// isWrittenFor says whether the route is written to the log for this caller.
func (phrase activityPhrase) isWrittenFor(from caller) bool {
	if phrase.when == fromActingCaller || phrase.when == asNotedWhenActing {
		return from.isActing() || from.isToken()
	}
	return true
}

// activityNote is one thing a handler says it did.
type activityNote struct {
	what    string
	doneFor string
}

// activityNotes collects what the handler of one request says it did.
type activityNotes struct {
	done []activityNote
	// jobs are the watchers the handler handed to jobs. Their entries are in the log already.
	jobs []*activity.Watcher
}

type activityNotesKey struct{}

func notesOf(r *http.Request) *activityNotes {
	return r.Context().Value(activityNotesKey{}).(*activityNotes)
}

// noteActivity is for the handler of a route whose phrase is asNoted: it says, once for each thing
// it has done, what that was and for which account. what is a phrase of the program with a name
// the service accepted, and doneFor that account's username.
func noteActivity(r *http.Request, what, doneFor string) {
	notes := notesOf(r)
	notes.done = append(notes.done, activityNote{what: what, doneFor: doneFor})
}

// watchJobs is for the handler of a route whose phrase is asNoted and that changes the server step
// by step: it returns the watcher to hand to the package that runs the jobs. Each job gets an entry
// of its own, written while it runs. what names the entry from the job's subject, a name that
// package has checked, and doneFor is the account the jobs are for, or activity.ForServer.
func (api *handler) watchJobs(r *http.Request, doneFor string, what func(subject string) string) *activity.Watcher {
	whoStarted := callerOf(r).startedBy()
	watcher := api.activity.Watch(func(subject string) activity.Entry {
		return activity.Entry{What: what(subject), For: doneFor, StartedBy: whoStarted}
	})
	notes := notesOf(r)
	notes.jobs = append(notes.jobs, watcher)
	return watcher
}

// statusRecorder keeps the status a handler answered with.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (recorder *statusRecorder) WriteHeader(status int) {
	if recorder.status == 0 {
		recorder.status = status
	}
	recorder.ResponseWriter.WriteHeader(status)
}

func (recorder *statusRecorder) Write(body []byte) (int, error) {
	if recorder.status == 0 {
		recorder.status = http.StatusOK
	}
	return recorder.ResponseWriter.Write(body)
}

// Unwrap lets http.ResponseController reach the connection: a transfer moves its deadlines.
func (recorder *statusRecorder) Unwrap() http.ResponseWriter {
	return recorder.ResponseWriter
}

// hasFailed says the panel could not do what was asked; a busy answer did nothing and is no failure.
func (recorder *statusRecorder) hasFailed() bool {
	return recorder.status >= http.StatusInternalServerError && recorder.status != http.StatusServiceUnavailable
}

// changedNothing says the request was refused, or waited in vain for the job that runs.
func (recorder *statusRecorder) changedNothing() bool {
	return (recorder.status >= http.StatusBadRequest && recorder.status < http.StatusInternalServerError) ||
		recorder.status == http.StatusServiceUnavailable
}

// recorded runs the handler of a route that changes something and writes what it did to the log.
// from is the caller as it was before the handler ran: signing out and signing in as somebody end
// its session.
func (api *handler) recorded(w http.ResponseWriter, r *http.Request, entry route, from caller, serve func(http.ResponseWriter, *http.Request)) {
	phrase := entry.activity
	notes := &activityNotes{}
	recorder := &statusRecorder{ResponseWriter: w}
	started := api.now()
	// A change once begun is carried out to the end, also when the caller goes away, so that it is
	// not left half done and its entry says what was done.
	changing := context.WithoutCancel(r.Context())
	serve(recorder, r.WithContext(context.WithValue(changing, activityNotesKey{}, notes)))
	if !phrase.isWrittenFor(from) {
		return
	}

	written := activity.Entry{StartedBy: from.startedBy(), Started: started, Took: api.now().Sub(started), Result: activity.Done}
	for _, note := range notes.done {
		written.What, written.For = note.what, note.doneFor
		api.recordActivity(r.Context(), written)
	}
	hasEntriesOfJobs := slices.ContainsFunc(notes.jobs, (*activity.Watcher).HasBegun)
	isNotedByHandler := phrase.when == asNoted || phrase.when == asNotedWhenActing || len(notes.done) > 0
	if recorder.changedNothing() || hasEntriesOfJobs || (!recorder.hasFailed() && isNotedByHandler) {
		return
	}
	written.What, written.For = phrase.what, from.account.Username
	if phrase.isAboutServer {
		written.For = activity.ForServer
	}
	if recorder.hasFailed() {
		// The handler may have failed before it looked at the name in the address, so the entry
		// does without it.
		written.Result = activity.Failed
	} else if name := nameInAddress(r); name != "" {
		written.What += " " + name
		if username := r.PathValue("username"); username != "" {
			written.For = username
		}
	}
	api.recordActivity(r.Context(), written)
}

// nameInAddress returns the name the address of a request carries, which its handler accepted
// when it did what was asked; "" for a route without one.
func nameInAddress(r *http.Request) string {
	for _, name := range addressNames {
		if value := r.PathValue(name); value != "" {
			return value
		}
	}
	return ""
}

// recordActivity writes one entry. What the entry tells of is done by then, so an entry that cannot
// be written goes to the server's log and the request is answered as it went.
func (api *handler) recordActivity(ctx context.Context, entry activity.Entry) {
	// The entry is written although the caller went away: what it tells of has happened.
	if err := api.activity.Record(context.WithoutCancel(ctx), entry); err != nil {
		log.Print(err)
	}
}
