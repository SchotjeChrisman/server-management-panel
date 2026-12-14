package web

import (
	"cmp"
	"errors"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/carerules"
	"serverpanel/internal/charts"
	"serverpanel/internal/databases"
	"serverpanel/internal/figures"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/processes"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

// This file holds Web server status (053) and Database server status (054) of Admin level: the
// charts of each server over the chosen period, the busiest sites and the PHP pools of today, the
// statements MariaDB runs now with a stop for each, and its largest databases.

var (
	webServerPage      = Link{Name: "Web server status", Path: "/admin/monitoring/web-server"}
	databaseServerPage = Link{Name: "Database server status", Path: "/admin/monitoring/database-server"}
)

const (
	stopQueryPath = "/admin/monitoring/database-server/stop-query"
	fieldQueryID  = "id"
	// busiestSitesShown and largestDatabasesShown are the rows of 053's and 054's lists.
	busiestSitesShown     = 20
	largestDatabasesShown = 20
	// redErrorPercent is the share of errors from which a site's errors are red.
	redErrorPercent = 1
)

// addServerStatusRoutes registers the two pages of the servers.
//
//	GET  /admin/monitoring/web-server                       053, ?period=
//	GET  /admin/monitoring/database-server                  054, ?period=
//	POST /admin/monitoring/database-server/stop-query       stop one statement
func (site *site) addServerStatusRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+webServerPage.Path, site.at(accounts.LevelAdmin, site.showWebServerStatus))
	mux.Handle("GET "+databaseServerPage.Path, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showDatabaseServerStatus(w, r, actor, http.StatusOK, Alert{})
	}))
	mux.Handle("POST "+stopQueryPath, site.at(accounts.LevelAdmin, site.stopQuery))
}

func (site *site) showWebServerStatus(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	period, isPeriod := periodAsked(r)
	if !isPeriod {
		http.NotFound(w, r)
		return
	}
	history, err := site.figures.History(r.Context(), period)
	if err != nil {
		fail(w, err)
		return
	}
	today, err := site.figures.SitesOfDay(r.Context(), site.now())
	if err != nil {
		fail(w, err)
		return
	}
	shown, err := site.processes.Shown(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	domains, err := site.sites.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	workers, isLimitKnown := site.figures.WebServerWorkerLimit()
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "monitoring-charts", Page{
		Title:       webServerPage.Name,
		Description: "How busy the web server and PHP are. A pool that reaches its limit makes that account's sites wait.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Content: MonitoringCharts{
			Period: periodChoice(webServerPage.Path, period),
			Cards:  webServerCards(history, workers, isLimitKnown),
			Sections: []ChartsSection{
				{Heading: "Busiest sites", Table: busiestSitesTable(today), Empty: "No site was asked for anything today."},
				{Heading: "PHP pools", Table: phpPoolsTable(domains, today, shown.Pools), Empty: "No PHP pool runs a worker now or reached its limit today."},
			},
		},
	})
}

// webServerCards are 053's three charts; the busy workers name the most the web server runs when
// its configuration says.
func webServerCards(history figures.History[figures.Figures], workers int64, isLimitKnown bool) []ChartCard {
	busyWorkers := chartOf[figures.Figures]{title: "Busy workers", valueOf: figures.Figures.BusyWorkers, floor: unitFloor, write: wholeText}
	if isLimitKnown {
		busyWorkers.nowOf = func(latest figures.Figures) string { return ofTotalText(latest.BusyWorkers(), workers) }
	}
	return []ChartCard{
		cardOf(chartOf[figures.Figures]{title: "Requests", valueOf: figures.Figures.RequestsPerSecond, floor: unitFloor, write: aSecondText}, history),
		cardOf(busyWorkers, history),
		cardOf(chartOf[figures.Figures]{title: "Answered with an error", valueOf: figures.Figures.ErrorPercent, floor: shareFloor, write: errorPercentText}, history),
	}
}

// busiestSitesTable lists the sites with the most requests today: their errors as a share, red
// from redErrorPercent, the average time of the answers that had one, and the bytes sent.
func busiestSitesTable(today []figures.SiteDay) Table {
	table := Table{Label: "Busiest sites", Columns: []Column{
		{Title: "Site"}, {Title: "Owner"}, {Title: "Requests today"}, {Title: "Errors"}, {Title: "Answer time"}, {Title: "Bandwidth today"},
	}}
	for _, site := range today {
		if site.Requests == 0 || len(table.Rows) == busiestSitesShown {
			break
		}
		errorShare := shareOfRequests(site.Errors, site.Requests)
		errorsCell := Cell{Text: errorPercentText(errorShare)}
		if errorShare >= redErrorPercent {
			errorsCell = Cell{Status: Status(errorsCell.Text)}
		}
		answerTime := noFigure
		if site.RequestsWithTime > 0 {
			answerTime = millisecondsText(float64(site.AnswerMicroseconds) / float64(site.RequestsWithTime) / microsecondsPerMillisecond)
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: site.Domain}, {Text: site.Username}, {Text: strconv.FormatInt(site.Requests, 10)},
			errorsCell, {Text: answerTime}, {Text: carerules.SizeText(site.Bytes)},
		}})
	}
	return table
}

func shareOfRequests(part, requests int64) float64 {
	return float64(part) / float64(requests) * 100
}

// phpPoolsTable lists the PHP pool of every finished domain that has a worker now or had all its
// workers at a look of today, by the domain's name. A pool counts only with workers its own
// account runs.
func phpPoolsTable(domains []sites.Domain, today []figures.SiteDay, workers map[processes.Pool]int) Table {
	minutesAtLimit := map[string]int64{}
	for _, site := range today {
		minutesAtLimit[site.Domain] = site.MinutesAtLimit
	}
	table := Table{Label: "PHP pools", Columns: []Column{{Title: "PHP pool"}, {Title: "PHP"}, {Title: "Workers"}, {Title: "At its limit"}}}
	byName := slices.SortedFunc(slices.Values(domains), func(one, other sites.Domain) int { return cmp.Compare(one.Name, other.Name) })
	for _, domain := range byName {
		running := workers[processes.Pool{Username: domain.Username, Domain: domain.Name}]
		minutes := minutesAtLimit[domain.Name]
		if domain.NotFinished || (running == 0 && minutes == 0) {
			continue
		}
		atLimit := Cell{Text: "Never"}
		if minutes > 0 {
			atLimit = Cell{Status: Status(carerules.DurationText(time.Duration(minutes)*time.Minute) + " today")}
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: domain.Name + " (" + domain.Username + ")"}, {Text: sites.PHPVersion},
			{Text: strconv.Itoa(running) + " of " + strconv.Itoa(monitorrules.PHPWorkersPerPool)}, atLimit,
		}})
	}
	return table
}

func (site *site) showDatabaseServerStatus(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, message Alert) {
	period, isPeriod := periodAsked(r)
	if !isPeriod {
		http.NotFound(w, r)
		return
	}
	history, err := site.figures.History(r.Context(), period)
	if err != nil {
		fail(w, err)
		return
	}
	server, err := site.databases.ServerStatus(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	slowInLastHour, err := site.figures.SlowQueriesInLastHour(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	content := MonitoringCharts{
		Period:   periodChoice(databaseServerPage.Path, period),
		Cards:    databaseServerCards(history, server, slowInLastHour.Int64, slowInLastHour.Valid),
		Sections: []ChartsSection{{Empty: "The database server is not installed."}},
	}
	slowQuerySeconds := float64(monitorrules.SlowQuerySeconds)
	if server.IsInstalled {
		slowQuerySeconds = float64(server.LongQueryMicroseconds) / microsecondsPerSecond
		running, dialogs := runningQueriesTable(server.DatabaseStatus)
		content.Sections = []ChartsSection{
			{Heading: "Running now", Line: cutQueriesLine(server.DatabaseStatus), Table: running, Empty: "No statement runs at the moment."},
			{Heading: "Largest databases", Table: largestDatabasesTable(server.Sizes), Empty: "The database server holds no database of the panel."},
		}
		content.Dialogs = dialogs
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "monitoring-charts", Page{
		Title: databaseServerPage.Name,
		Description: "A slow query is one that takes more than " + secondsText(slowQuerySeconds) +
			". A row's menu under Running now stops the query.",
		Breadcrumb: []Link{AdminLevel, monitoringPage},
		Message:    message,
		Content:    content,
	})
}

// databaseServerCards are 054's three charts: the connections of the last look of the most
// MariaDB allows, the queries a second, and the slow queries of the last hour.
func databaseServerCards(history figures.History[figures.Figures], server databases.ServerStatus, slowInLastHour int64, isSlowCounted bool) []ChartCard {
	connections := chartOf[figures.Figures]{title: "Connections", valueOf: figures.Figures.DatabaseConnections, floor: unitFloor, write: wholeText}
	if server.IsInstalled {
		connections.nowOf = func(latest figures.Figures) string {
			return ofTotalText(latest.DatabaseConnections(), server.MaxConnections)
		}
	}
	slowQueries := chartOf[figures.Figures]{title: "Slow queries", valueOf: figures.Figures.SlowQueriesPerHour, floor: unitFloor, write: anHourText,
		nowOf: func(figures.Figures) string {
			if !isSlowCounted {
				return noFigure
			}
			return strconv.FormatInt(slowInLastHour, 10) + " this hour"
		}}
	return []ChartCard{
		cardOf(connections, history),
		cardOf(chartOf[figures.Figures]{title: "Queries", valueOf: figures.Figures.QueriesPerSecond, floor: unitFloor, write: aSecondText}, history),
		cardOf(slowQueries, history),
	}
}

// runningQueriesTable lists the statements that run, the longest running first as the root
// service answers them. A statement of a database user the panel made has a row menu with Stop.
func runningQueriesTable(status rootapi.DatabaseStatus) (Table, []ConfirmDialog) {
	table := Table{Label: "Running now", Columns: []Column{{Title: "ID"}, {Title: "User"}, {Title: "Database"}, {Title: "For"}, {Title: "Query"}}}
	var dialogs []ConfirmDialog
	for _, query := range status.Queries {
		id := strconv.FormatInt(query.ID, 10)
		row := Row{Cells: []Cell{
			{Text: id}, {Text: query.User}, {Text: query.Database}, {Text: strconv.FormatInt(query.Seconds, 10) + " s"}, {Text: query.Query, IsCode: true},
		}}
		if _, isPanelMade := databases.OwnerOf(query.User); isPanelMade {
			dialog := ConfirmDialog{
				ID:      "stop-query-" + id,
				Title:   "Stop query " + id + "?",
				Text:    "The statement of " + query.User + " ends; its connection stays open.",
				Confirm: "Stop",
				PostsTo: stopQueryPath,
				Fields:  []HiddenField{{Name: fieldQueryID, Value: id}},
			}
			dialogs = append(dialogs, dialog)
			row.Menu = RowMenu{ID: "row-menu-" + dialog.ID, Label: "Actions for query " + id, Items: []MenuItem{{Label: "Stop", Opens: dialog.ID, IsDanger: true}}}
		}
		table.Rows = append(table.Rows, row)
	}
	return table, dialogs
}

// cutQueriesLine says so when more statements run than the root service lists.
func cutQueriesLine(status rootapi.DatabaseStatus) string {
	if status.QueriesRunning <= len(status.Queries) {
		return ""
	}
	return strconv.Itoa(status.QueriesRunning) + " statements run; the " + strconv.Itoa(len(status.Queries)) + " running longest are listed."
}

// largestDatabasesTable lists the largest databases, the largest first as the root service
// answers them, with the account each belongs to by its name.
func largestDatabasesTable(sizes []rootapi.SchemaSize) Table {
	table := Table{Label: "Largest databases", Columns: []Column{{Title: "Database"}, {Title: "Owner"}, {Title: "Size"}, {Title: "Tables"}}}
	for _, size := range sizes[:min(len(sizes), largestDatabasesShown)] {
		owner, _ := databases.OwnerOf(size.Name)
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: size.Name}, {Text: owner}, {Text: carerules.SizeText(size.Bytes)}, {Text: strconv.FormatInt(size.Tables, 10)},
		}})
	}
	return table
}

// stopQuery stops a statement of a database user the panel made. The statement must be in a read
// made for the stop; one that is not runs no more. A statement of any other user is refused before
// the root service is asked to stop it, by the databases' own rows of the users the panel made.
func (site *site) stopQuery(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	text := r.PostFormValue(fieldQueryID)
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || id < 1 || strconv.FormatInt(id, 10) != text {
		refuse(w)
		return
	}
	status, err := site.databases.ReadServerFigures(r.Context())
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable {
		refuse(w)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	position := slices.IndexFunc(status.Queries, func(query rootapi.RunningQuery) bool { return query.ID == id })
	if position < 0 {
		site.showDatabaseServerStatus(w, r, actor, statusRefusedForm, Alert{Kind: Failure, Title: databases.ErrQueryNotRunning.Error()})
		return
	}
	user := status.Queries[position].User
	phrase := databases.StopQueryPhrase(id, user)
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return phrase })
	err = site.databases.StopQuery(r.Context(), id, user, watcher)
	switch {
	case errors.Is(err, accounts.ErrNotAllowed):
		refuse(w)
	case errors.Is(err, databases.ErrQueryNotRunning):
		site.showDatabaseServerStatus(w, r, actor, statusRefusedForm, Alert{Kind: Failure, Title: databases.ErrQueryNotRunning.Error()})
	case err != nil:
		log.Printf("%s failed: %v", phrase, err)
		message := Alert{Kind: Failure, Title: "This query could not be stopped."}
		if watcher.Entry() != 0 {
			message.Link = Link{Name: "Show details", Path: activityEntryPath(addressNumber(watcher.Entry()))}
		}
		site.showDatabaseServerStatus(w, r, actor, http.StatusInternalServerError, message)
	default:
		sendOnWithNotice(w, r, databaseServerPage.Path, noticeQueryStopped)
	}
}

// How 053 and 054 write their figures.
const (
	microsecondsPerMillisecond = 1000
	microsecondsPerSecond      = 1000000
)

// aSecondText is a rate: "18 a second", "0.4 a second".
func aSecondText(rate float64) string {
	return oneDecimal(rate) + " a second"
}

// anHourText is a count at the pace of an hour: "37 an hour".
func anHourText(rate float64) string {
	return wholeText(rate) + " an hour"
}

// errorPercentText is a share of errors with one decimal: "0.2%", "4.1%". A whole per cent would
// show the usual share of a site below 1 % as "0%".
func errorPercentText(share float64) string {
	return strconv.FormatFloat(math.Round(share*10)/10, 'f', 1, 64) + "%"
}

// millisecondsText is an answer time in whole milliseconds: "380 ms".
func millisecondsText(milliseconds float64) string {
	return wholeText(milliseconds) + " ms"
}

// secondsText is a length in seconds as MariaDB's long_query_time holds it: "2 seconds".
func secondsText(seconds float64) string {
	if seconds == 1 {
		return "1 second"
	}
	return oneDecimal(seconds) + " seconds"
}

// ofTotalText is a figure of the last look with the most there can be: "22 of 150".
func ofTotalText(now charts.Value, total int64) string {
	if !now.IsMeasured {
		return noFigure
	}
	return wholeText(now.Number) + " of " + strconv.FormatInt(total, 10)
}
