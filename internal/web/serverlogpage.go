package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/serverlogs"
)

// This file holds Logs at Admin level (033): the newest lines of one of the server's logs,
// narrowed to a time and a text, read by the root service. The address carries only the log's
// key, the time choice and the text. The lines hold what visitors, senders and accounts sent, so
// the page shows them as text inside a pre element and in no other way, as 144 does.

var serverLogsPage = Link{Name: "Logs", Path: "/admin/logs"}

// paramSince is the time choice in the address: seconds back from now, empty for every line.
// The log travels as paramLog, the text as paramSearch and the switch as paramFollow, as on 144.
const paramSince = "since"

// logMissing is shown in place of the lines when the server has no file or unit of the log.
const logMissing = "This log does not exist on this server."

// serverLogTimes are the time choices of 144, by the seconds read_log takes for them.
var serverLogTimes = []Option{
	{Value: "3600", Label: "Last hour"},
	{Value: "86400", Label: "Last 24 hours"},
	{Value: "", Label: "Everything"},
}

// addServerLogRoutes registers Logs.
//
//	GET /admin/logs   033
func (site *site) addServerLogRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+serverLogsPage.Path, site.at(accounts.LevelAdmin, site.showServerLog))
}

func (site *site) showServerLog(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	values := r.URL.Query()
	fields, isKnownLog := serverLogFieldsOf(values)
	if !isKnownLog {
		http.NotFound(w, r)
		return
	}
	isFollowing := values.Has(paramFollow)
	searchError := carerules.CheckLogSearch(fields.Contains)
	content := SiteLog{Path: serverLogsPage.Path, Choices: serverLogChoices(fields, isFollowing, searchError)}
	status := http.StatusOK
	if searchError != nil {
		status = statusRefusedForm
	} else {
		lines, err := site.serverLogs.Read(r.Context(), fields)
		switch {
		case errors.Is(err, serverlogs.ErrMissing):
			content.Absent = logMissing
		case err != nil:
			fail(w, err)
			return
		}
		content.Lines = strings.Join(lines.Lines, "\n")
	}
	if isFollowing {
		w.Header().Set("Refresh", secondsBetweenLogReloads)
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "site-log", Page{
		Title:      serverLogsPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Content:    content,
	})
}

// serverLogFieldsOf reads what the address asks of read_log, and says whether it names a log of
// the list: no log means the first. A time outside the choices counts as not given, as on 144;
// the text is the caller's to check.
func serverLogFieldsOf(values url.Values) (rootapi.LogFields, bool) {
	fields := rootapi.LogFields{Log: carerules.Logs[0].Key, Contains: values.Get(paramSearch)}
	if values.Has(paramLog) {
		fields.Log = values.Get(paramLog)
	}
	if _, isKnown := carerules.LogOf(fields.Log); !isKnown {
		return rootapi.LogFields{}, false
	}
	if since, err := strconv.Atoi(values.Get(paramSince)); err == nil && carerules.IsLogSince(since) {
		fields.Since = since
	}
	return fields, true
}

// serverLogChoices are the controls of the page in the order drawn, each showing what the
// address asks for: the log, the time, the text with what is wrong with it, and the switch.
func serverLogChoices(fields rootapi.LogFields, isFollowing bool, searchError error) []Field {
	logChoice := Field{Kind: Select, Name: paramLog, Label: "Log", HidesLabel: true, Value: fields.Log}
	for _, log := range carerules.Logs {
		logChoice.Options = append(logChoice.Options, Option{Value: log.Key, Label: log.Name})
	}
	since := ""
	if fields.Since > 0 {
		since = strconv.Itoa(fields.Since)
	}
	search := Field{
		Kind: Text, Name: paramSearch, Label: "Only lines containing", HidesLabel: true, Placeholder: "Only lines containing...",
		Value: fields.Contains, Autocomplete: "off",
	}
	if searchError != nil {
		search.Error = searchError.Error()
	}
	return []Field{
		logChoice,
		{Kind: Select, Name: paramSince, Label: "Time", HidesLabel: true, Value: since, Options: serverLogTimes},
		search,
		{Kind: Switch, Name: paramFollow, Label: "Follow new lines", Checked: isFollowing},
	}
}
