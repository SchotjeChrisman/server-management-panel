package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sitelogs"
	"serverpanel/internal/sites"
)

// This file holds Logs of User level (144): the last lines of a log of the chosen domain's
// site or of one of its subdomains, narrowed to a time and a text. The panel reads the files
// itself. The lines hold what visitors sent, so the page shows them as text inside a pre
// element and in no other way.

var siteLogPage = domainPage{name: "Logs", segment: "logs"}

// The names the choices of the page travel under in its address, beside paramSearch for the
// text, and the values they take. The first value of each is what the page shows unasked.
const (
	paramLog    = "log"
	paramTime   = "time"
	paramSite   = "site"
	paramFollow = "follow"

	logOfVisits = "visits"
	logOfErrors = "errors"

	sinceLastHour  = "hour"
	sinceLastDay   = "day"
	sinceBeginning = "all"
)

// secondsBetweenLogReloads is how often the page loads itself again with "Follow new lines" on.
const secondsBetweenLogReloads = "5"

// logTime is one choice of how far back the lines go.
type logTime struct {
	value string
	label string
	// back is how long ago the oldest line shown was written; 0: every line, those that do
	// not say when they were written included.
	back time.Duration
}

var logTimes = []logTime{
	{value: sinceLastHour, label: "Last hour", back: time.Hour},
	{value: sinceLastDay, label: "Last 24 hours", back: 24 * time.Hour},
	{value: sinceBeginning, label: "Everything"},
}

// logQuery is what the address of the page asks for.
type logQuery struct {
	subdomain string // the label of the subdomain whose log is shown; empty: the domain's own
	log       string // logOfVisits or logOfErrors
	time      logTime
	contains  string // lines must hold this text; empty: every line
	follows   bool   // the page loads itself again every few seconds
}

// logQueryOf reads what the address asks for. A value outside what the page takes counts as
// not given, as on a list; the subdomain is the caller's to check.
func logQueryOf(values url.Values) logQuery {
	query := logQuery{subdomain: values.Get(paramSite), log: logOfVisits, time: logTimes[0], follows: values.Has(paramFollow)}
	if values.Get(paramLog) == logOfErrors {
		query.log = logOfErrors
	}
	if position := slices.IndexFunc(logTimes, func(choice logTime) bool { return choice.value == values.Get(paramTime) }); position >= 0 {
		query.time = logTimes[position]
	}
	if contains := values.Get(paramSearch); utf8.RuneCountInString(contains) <= maxSearchLength {
		query.contains = contains
	}
	return query
}

func (query logQuery) kind() sitelogs.Kind {
	if query.log == logOfErrors {
		return sitelogs.Errors
	}
	return sitelogs.Visits
}

// filter is what the lines must pass at this moment.
func (query logQuery) filter(now time.Time) sitelogs.Filter {
	filter := sitelogs.Filter{Contains: query.contains}
	if query.time.back > 0 {
		filter.Since = now.Add(-query.time.back)
	}
	return filter
}

// siteLogPath is the page for one log of a domain: of a subdomain when label names one, and
// the visits or the errors.
func siteLogPath(domain, label, log string) string {
	values := url.Values{}
	if label != "" {
		values.Set(paramSite, label)
	}
	if log != logOfVisits {
		values.Set(paramLog, log)
	}
	if len(values) == 0 {
		return siteLogPage.path(domain)
	}
	return siteLogPage.path(domain) + "?" + values.Encode()
}

// SiteLog is the data of the page "site-log".
type SiteLog struct {
	// Path is where the choices are sent, with GET, and Kept what is sent along unseen: the
	// subdomain.
	Path string
	Kept []HiddenField
	// Choices are the two lists, the box for the text and the switch, in the order drawn.
	Choices []Field
	// Lines are the lines of the log, oldest first, each on a line of its own; empty: none.
	Lines string
	// Absent is shown in place of the lines when the log itself is not there; empty: it is.
	Absent string
}

// addSiteLogRoutes registers the page and the backed up logs.
//
//	GET /user/domains/{domain}/logs                  the last lines of a log
//	GET /user/domains/{domain}/logs/backups          the rotated logs
//	GET /user/domains/{domain}/logs/backups/{file}   download one of them
func (site *site) addSiteLogRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+domainPagesPath+siteLogPage.segment, site.atDomain(site.showSiteLog))
	mux.Handle("GET "+domainPagesPath+logBackupsPage.segment, site.atDomain(site.showLogBackups))
	mux.Handle("GET "+domainPagesPath+logBackupsPage.segment+"/{file}", site.atDomain(site.downloadLogBackup))
}

func (site *site) showSiteLog(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	query := logQueryOf(r.URL.Query())
	content := SiteLog{Path: siteLogPage.path(domain.Name), Choices: query.choices()}
	description := ""
	if query.subdomain != "" {
		labels, err := site.sites.Subdomains(r.Context(), domain.Name)
		if err != nil {
			fail(w, err)
			return
		}
		if !slices.Contains(labels, query.subdomain) {
			http.NotFound(w, r)
			return
		}
		content.Kept = []HiddenField{{Name: paramSite, Value: query.subdomain}}
		description = "The site of the subdomain " + sites.SubdomainName(query.subdomain, domain.Name) + "."
	}
	lines, err := site.siteLogs.Tail(sitelogs.Log{Domain: domain.Name, Subdomain: query.subdomain, Kind: query.kind()}, query.filter(site.now()))
	if err != nil {
		fail(w, err)
		return
	}
	content.Lines = strings.Join(lines, "\n")
	if query.follows {
		w.Header().Set("Refresh", secondsBetweenLogReloads)
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "site-log", Page{
		Title:       siteLogPage.name,
		Description: description,
		Breadcrumb:  domainBreadcrumb(domain.Name, statisticsPage.link(domain.Name)),
		Content:     content,
	})
}

// choices are the controls of the page, each showing what the query asks for.
func (query logQuery) choices() []Field {
	since := Field{Kind: Select, Name: paramTime, Label: "Time", HidesLabel: true, Value: query.time.value}
	for _, choice := range logTimes {
		since.Options = append(since.Options, Option{Value: choice.value, Label: choice.label})
	}
	return []Field{
		{
			Kind: Select, Name: paramLog, Label: "Log", HidesLabel: true, Value: query.log,
			Options: []Option{{Value: logOfVisits, Label: "Visits"}, {Value: logOfErrors, Label: "Errors"}},
		},
		since,
		{
			Kind: Text, Name: paramSearch, Label: "Only lines containing", HidesLabel: true, Placeholder: "Only lines containing...",
			Value: query.contains, Autocomplete: "off",
		},
		{Kind: Switch, Name: paramFollow, Label: "Follow new lines", Checked: query.follows},
	}
}
