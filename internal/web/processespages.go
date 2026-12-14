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
	"serverpanel/internal/carerules"
	"serverpanel/internal/charts"
	"serverpanel/internal/figures"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/processes"
	"serverpanel/internal/sites"
)

// This file holds Processes of Admin level (042) and Resource usage of User level (092): what
// runs on the server, or of the session's account, from the read the processes package keeps,
// and the stop of one process of an account behind a confirm dialog.

var (
	processesPage     = Link{Name: "Processes", Path: "/admin/monitoring/processes"}
	resourceUsagePage = Link{Name: "Resource usage", Path: "/user/resources"}
)

const (
	stopProcessPath    = "/admin/monitoring/processes/stop"
	stopOwnProcessPath = "/user/resources/stop"
	fieldProcessID     = "pid"
	fieldProcessStart  = "start"
	// paramUser narrows 042 to one system user; paramFollow (the site log's) set to followOn has
	// the page read again every 5 seconds.
	paramUser = "user"
	followOn  = "1"
)

// ProcessesPage is the data of the page "processes": 092's cards and the heading over its list,
// 042's toolbar and the line that says the list was cut, the table, and the confirm dialog of
// each row that can be stopped. IsFollowing marks the page for the script that loads it again.
type ProcessesPage struct {
	Cards       []ChartCard
	Heading     string
	Toolbar     Toolbar
	Warning     Alert
	Table       Table
	Dialogs     []ConfirmDialog
	IsFollowing bool
}

// addProcessesRoutes registers Processes of Admin level.
//
//	GET  /admin/monitoring/processes        042, ?q=, user=, sort=, page=, follow=1
//	POST /admin/monitoring/processes/stop   stop one process of an account
func (site *site) addProcessesRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+processesPage.Path, site.at(accounts.LevelAdmin, site.showProcesses))
	mux.Handle("POST "+stopProcessPath, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.stopProcess(w, r, actor, accounts.LevelAdmin)
	}))
}

// addResourceUsageRoutes registers Resource usage of User level.
//
//	GET  /user/resources        092
//	POST /user/resources/stop   stop one process of the session's account
func (site *site) addResourceUsageRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+resourceUsagePage.Path, site.at(accounts.LevelUser, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showResourceUsage(w, r, actor, http.StatusOK, Alert{})
	}))
	mux.Handle("POST "+stopOwnProcessPath, site.at(accounts.LevelUser, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.stopProcess(w, r, actor, accounts.LevelUser)
	}))
}

// processOrders are the orders of 042, each a comparison of two processes; the first is the one
// the page opens with.
var processOrders = []offered[func(one, other processes.Process) int]{
	{param: "processor", label: "Most processor first", meaning: func(one, other processes.Process) int {
		return cmp.Compare(other.ProcessorPercent, one.ProcessorPercent)
	}},
	{param: "memory", label: "Most memory first", meaning: func(one, other processes.Process) int {
		return cmp.Compare(other.ResidentBytes, one.ResidentBytes)
	}},
	{param: "running", label: "Longest running first", meaning: func(one, other processes.Process) int {
		return cmp.Compare(other.RunningFor, one.RunningFor)
	}},
}

// processesAsked is what the address of 042 narrows and orders the list by.
type processesAsked struct {
	user        string // empty: every user
	order       offered[func(one, other processes.Process) int]
	isFollowing bool
}

// processesAskedOf reads ?user=, ?sort= and ?follow=. A user who runs nothing in the read, an
// order that is not offered, or a second value of either is no page.
func processesAskedOf(r *http.Request, users []string) (asked processesAsked, isPage bool) {
	asked.isFollowing = r.URL.Query().Get(paramFollow) == followOn
	var isUser, isOrder bool
	asked.user, isUser = narrowingAsked(r, paramUser, users)
	asked.order, isOrder = choiceAsked(r, paramSort, processOrders)
	return asked, isUser && isOrder
}

// fields is what every address of the list carries of the choice.
func (asked processesAsked) fields() []HiddenField {
	var fields []HiddenField
	if asked.user != "" {
		fields = append(fields, HiddenField{Name: paramUser, Value: asked.user})
	}
	fields = append(fields, HiddenField{Name: paramSort, Value: asked.order.param})
	if asked.isFollowing {
		fields = append(fields, HiddenField{Name: paramFollow, Value: followOn})
	}
	return fields
}

// processesList describes a list of processes to the list view, searched on the command. The
// columns have no order of their own: the order is a choice of the page.
func processesList(path string, kept []HiddenField, columns []listColumn[processes.Process]) list[processes.Process] {
	return list[processes.Process]{
		Path: path, Always: kept, SearchLabel: "Find a command",
		SearchIn: func(process processes.Process) string { return process.Command },
		Columns:  columns,
	}
}

var (
	processIDColumn = listColumn[processes.Process]{Key: "pid", Title: "PID", Cell: func(process processes.Process) Cell {
		return Cell{Text: strconv.FormatInt(process.ID, 10)}
	}}
	processUserColumn = listColumn[processes.Process]{Key: "user", Title: "User", Cell: func(process processes.Process) Cell {
		return Cell{Text: processes.UserOf(process.ProcessEntry)}
	}}
	processCommandColumn = listColumn[processes.Process]{Key: "command", Title: "Command", IsWide: true, Cell: func(process processes.Process) Cell {
		return Cell{Text: process.Command, IsCode: true}
	}}
	processProcessorColumn = listColumn[processes.Process]{Key: "processor", Title: "Processor", Cell: func(process processes.Process) Cell {
		return Cell{Text: percentText(process.ProcessorPercent)}
	}}
	processMemoryColumn = listColumn[processes.Process]{Key: "memory", Title: "Memory", Cell: func(process processes.Process) Cell {
		return Cell{Text: carerules.SizeText(process.ResidentBytes)}
	}}
	processRunningColumn = listColumn[processes.Process]{Key: "running", Title: "Running for", Cell: func(process processes.Process) Cell {
		return Cell{Text: carerules.DurationText(process.RunningFor)}
	}}
)

func (site *site) showProcesses(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showProcessesWith(w, r, actor, http.StatusOK, Alert{})
}

func (site *site) showProcessesWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, message Alert) {
	shown, err := site.processes.Shown(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	users := occurringNames(shown.Processes, func(process processes.Process) string { return processes.UserOf(process.ProcessEntry) })
	asked, isPage := processesAskedOf(r, users)
	if !isPage {
		http.NotFound(w, r)
		return
	}
	narrowed := slices.DeleteFunc(slices.Clone(shown.Processes), func(process processes.Process) bool {
		return asked.user != "" && processes.UserOf(process.ProcessEntry) != asked.user
	})
	slices.SortStableFunc(narrowed, asked.order.meaning)
	list := processesList(processesPage.Path, asked.fields(), []listColumn[processes.Process]{
		processIDColumn, processUserColumn, processCommandColumn, processProcessorColumn, processMemoryColumn, processRunningColumn,
	})
	query := listQueryOf(r, nil)
	listed := list.show(query, narrowed)
	table, dialogs := processesTable(list, listed.Items, stopProcessPath)
	warning, err := site.cutListWarning(r, actor, shown)
	if err != nil {
		fail(w, err)
		return
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "processes", Page{
		Title:       processesPage.Name,
		Description: "What runs on the server right now, read again every 5 seconds. A row's menu stops a process of an account.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Message:     message,
		Content: ProcessesPage{
			Toolbar: Toolbar{
				Search:  listed.Search,
				Filters: processFilters(query, asked, users),
				Links:   []Link{followLink(query, asked)},
				Paging:  listed.Paging,
			},
			Warning:     warning,
			Table:       table,
			Dialogs:     dialogs,
			IsFollowing: asked.isFollowing,
		},
	})
}

// processFilters are "Every user" and the order above 042. A choice keeps the search, the other
// choice and the following, and begins on the first page.
func processFilters(query listQuery, asked processesAsked, users []string) []Filter {
	query.Page = 1
	return []Filter{
		nameFilter("filter-user", "User", "Every user", users, asked.user, func(user string) string {
			chosen := asked
			chosen.user = user
			return query.address(processesPage.Path, chosen.fields()...)
		}),
		choiceFilter("filter-sort", "Order", processOrders, asked.order.param, func(param string) string {
			chosen := asked
			chosen.order, _ = offeredNamed(processOrders, param)
			return query.address(processesPage.Path, chosen.fields()...)
		}),
	}
}

// followLink stops the reading again, or starts it.
func followLink(query listQuery, asked processesAsked) Link {
	changed := asked
	changed.isFollowing = !asked.isFollowing
	if asked.isFollowing {
		return Link{Name: "Stop reading again", Path: query.address(processesPage.Path, changed.fields()...)}
	}
	return Link{Name: "Read again every 5 seconds", Path: query.address(processesPage.Path, changed.fields()...)}
}

// processesTable makes the rows of the listed processes, without order links in the titles. A
// process of a panel account has a row menu with Stop, which opens a dialog that names the pid
// and the command; the dialog posts the pid and the start to stopPath.
func processesTable(list list[processes.Process], listed []processes.Process, stopPath string) (Table, []ConfirmDialog) {
	table := Table{Label: "Processes"}
	for _, column := range list.Columns {
		table.Columns = append(table.Columns, Column{Title: column.Title, IsWide: column.IsWide})
	}
	var dialogs []ConfirmDialog
	for _, process := range listed {
		row := Row{Cells: list.cells(process)}
		if process.IsPanelAccount {
			dialog := stopDialog(process, stopPath)
			dialogs = append(dialogs, dialog)
			row.Menu = RowMenu{ID: "row-menu-" + dialog.ID, Label: "Actions for process " + strconv.FormatInt(process.ID, 10), Items: []MenuItem{
				{Label: "Stop", Opens: dialog.ID, IsDanger: true},
			}}
		}
		table.Rows = append(table.Rows, row)
	}
	return table, dialogs
}

func stopDialog(process processes.Process, stopPath string) ConfirmDialog {
	id := strconv.FormatInt(process.ID, 10)
	return ConfirmDialog{
		ID:      "stop-process-" + id,
		Title:   "Stop process " + id + "?",
		Text:    process.Command + " is asked to end, and ended 5 seconds later when it still runs.",
		Confirm: "Stop",
		PostsTo: stopPath,
		Fields: []HiddenField{
			{Name: fieldProcessID, Value: id},
			{Name: fieldProcessStart, Value: strconv.FormatInt(process.Start, 10)},
		},
	}
}

// cutListWarning is the yellow line of a read that counted more processes than it lists: how
// many run, and who runs the most, its name leading to its account page when it is a panel
// account. No Title: the list is whole.
func (site *site) cutListWarning(r *http.Request, actor accounts.Account, shown processes.Shown) (Alert, error) {
	if shown.Counted <= len(shown.Processes) || len(shown.PerUid) == 0 {
		return Alert{}, nil
	}
	most := shown.PerUid[0]
	user, username := strconv.FormatUint(uint64(most.Uid), 10), ""
	if position := slices.IndexFunc(shown.Processes, func(process processes.Process) bool { return process.Uid == most.Uid }); position >= 0 {
		user = processes.UserOf(shown.Processes[position].ProcessEntry)
		if shown.Processes[position].IsPanelAccount {
			username = user
		}
	}
	warning := Alert{
		Kind: Warning,
		Title: "The server runs " + strconv.Itoa(shown.Counted) + " processes. The " + strconv.Itoa(len(shown.Processes)) +
			" that used the most processor time are listed. " + user + " runs " + strconv.Itoa(most.Processes) + " of them.",
	}
	if username == "" {
		return warning, nil
	}
	account, err := site.accounts.Account(r.Context(), actor, accounts.LevelAdmin, username)
	if errors.Is(err, accounts.ErrNotAllowed) {
		return warning, nil
	}
	if err != nil {
		return Alert{}, err
	}
	warning.Link = Link{Name: username, Path: accountPageAtAdmin(account)}
	return warning, nil
}

// The figures of 092's cards beside its charts.
const processorTimeToday = " today"

func (site *site) showResourceUsage(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, message Alert) {
	shown, err := site.processes.Shown(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	cards, err := site.resourceUsageCards(r, actor)
	if err != nil {
		fail(w, err)
		return
	}
	own := slices.DeleteFunc(slices.Clone(shown.Processes), func(process processes.Process) bool {
		return !process.IsPanelAccount || process.User != actor.Username
	})
	slices.SortStableFunc(own, processOrders[0].meaning)
	list := processesList(resourceUsagePage.Path, nil, []listColumn[processes.Process]{
		processIDColumn, processCommandColumn, processProcessorColumn, processMemoryColumn, processRunningColumn,
	})
	listed := list.show(listQueryOf(r, nil), own)
	table, dialogs := processesTable(list, listed.Items, stopOwnProcessPath)
	page := ProcessesPage{Cards: cards, Heading: "Running now", Table: table, Dialogs: dialogs}
	if listed.Paging.Previous != "" || listed.Paging.Next != "" {
		page.Toolbar = Toolbar{Paging: listed.Paging}
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "processes", Page{
		Title:       resourceUsagePage.Name,
		Description: "What your account uses of the server, over the last 24 hours. A site that often has all its PHP workers busy feels slow to visitors.",
		Breadcrumb:  []Link{UserLevel},
		Message:     message,
		Content:     page,
	})
}

// resourceUsageCards are 092's three charts of the account's last 24 hours: its processor time
// at the pace of an hour with today's sum as the figure, its memory, and its PHP workers of the
// five each finished domain's pool has.
func (site *site) resourceUsageCards(r *http.Request, actor accounts.Account) ([]ChartCard, error) {
	history, err := site.figures.AccountHistory(r.Context(), actor.Username)
	if err != nil {
		return nil, err
	}
	today := site.now()
	days, err := site.figures.AccountDays(r.Context(), today, today)
	if err != nil {
		return nil, err
	}
	domains, err := site.sites.Of(r.Context(), actor.Username)
	if err != nil {
		return nil, err
	}
	workers := monitorrules.PHPWorkersPerPool * len(slices.DeleteFunc(domains, func(domain sites.Domain) bool { return domain.NotFinished }))
	processorToday := processorTimeText(days[actor.Username].ProcessorMilliseconds) + processorTimeToday
	accountCharts := []chartOf[figures.AccountFigures]{
		{title: "Processor time", valueOf: figures.AccountFigures.ProcessorMinutesPerHour, floor: unitFloor, write: perHourText,
			nowOf: func(figures.AccountFigures) string { return processorToday }},
		{title: "Memory", valueOf: figures.AccountFigures.MemoryBytes, floor: megabyteFloor, write: bytesText},
		{title: "PHP workers", valueOf: figures.AccountFigures.PHPWorkers, floor: unitFloor, write: wholeText,
			nowOf: func(latest figures.AccountFigures) string { return busyWorkersText(latest.PHPWorkers(), workers) }},
	}
	cards := make([]ChartCard, len(accountCharts))
	for position, chart := range accountCharts {
		cards[position] = cardOf(chart, history)
	}
	sitesToday, err := site.figures.SitesOfDay(r.Context(), today)
	if err != nil {
		return nil, err
	}
	cards[len(cards)-1].Peak = reachedTheLimitText(sitesToday, actor.Username)
	return cards, nil
}

// reachedTheLimitText is the line under 092's PHP workers: the most minutes of today at which one
// of the account's pools had all its workers, "Reached the limit: 38 minutes today", or "never".
func reachedTheLimitText(sitesToday []figures.SiteDay, username string) string {
	var minutes int64
	for _, site := range sitesToday {
		if site.Username == username {
			minutes = max(minutes, site.MinutesAtLimit)
		}
	}
	if minutes == 0 {
		return "Reached the limit: never"
	}
	return "Reached the limit: " + carerules.DurationText(time.Duration(minutes)*time.Minute) + " today"
}

const (
	millisecondsPerMinute = 60 * 1000
	minutesPerHour        = 60
)

// processorTimeText writes processor time as "14 min" below an hour and "3 h 12 min" from there.
func processorTimeText(milliseconds int64) string {
	minutes := milliseconds / millisecondsPerMinute
	if minutes < minutesPerHour {
		return strconv.FormatInt(minutes, 10) + " min"
	}
	return strconv.FormatInt(minutes/minutesPerHour, 10) + " h " + strconv.FormatInt(minutes%minutesPerHour, 10) + " min"
}

// perHourText writes minutes of processor time in an hour: "4 min an hour".
func perHourText(minutes float64) string {
	return processorTimeText(int64(minutes*millisecondsPerMinute)) + " an hour"
}

func wholeText(number float64) string {
	return strconv.FormatFloat(math.Round(number), 'f', 0, 64)
}

// busyWorkersText is the PHP workers of the last look of those the pools have: "1 of 5 busy".
func busyWorkersText(now charts.Value, workers int) string {
	if !now.IsMeasured {
		return noFigure
	}
	return wholeText(now.Number) + " of " + strconv.Itoa(workers) + " busy"
}

// stopProcess stops a process of an account. The account comes from the row of the newest read
// at Admin level, and must be the session's own at User level, before the root service is asked.
func (site *site) stopProcess(w http.ResponseWriter, r *http.Request, actor accounts.Account, level accounts.Level) {
	process, err := monitorrules.ParseProcess(r.PostFormValue(fieldProcessID), r.PostFormValue(fieldProcessStart))
	if err != nil {
		refuse(w)
		return
	}
	showAgain := site.showProcessesWith
	path := processesPage.Path + "?" + paramFollow + "=" + followOn
	if level == accounts.LevelUser {
		showAgain, path = site.showResourceUsage, resourceUsagePage.Path
	}
	username, isListed := site.processes.AccountOf(process)
	if !isListed {
		showAgain(w, r, actor, statusRefusedForm, Alert{Kind: Failure, Title: processes.ErrNotRunning.Error()})
		return
	}
	if username == "" || (level == accounts.LevelUser && username != actor.Username) {
		refuse(w)
		return
	}
	phrase := processes.StopPhrase(process.ID, username)
	watcher := site.watchJobs(r, username, func(string) string { return phrase })
	err = site.processes.Stop(r.Context(), username, process, watcher)
	switch {
	case errors.Is(err, processes.ErrNotRunning):
		showAgain(w, r, actor, statusRefusedForm, Alert{Kind: Failure, Title: processes.ErrNotRunning.Error()})
	case err != nil:
		log.Printf("%s failed: %v", phrase, err)
		message := Alert{Kind: Failure, Title: "This process could not be stopped."}
		if watcher.Entry() != 0 {
			message.Link = Link{Name: "Show details", Path: activityEntryPath(addressNumber(watcher.Entry()))}
		}
		showAgain(w, r, actor, http.StatusInternalServerError, message)
	default:
		sendOnWithNotice(w, r, path, noticeProcessStopped)
	}
}
