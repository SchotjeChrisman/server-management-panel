package web

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/alerts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/certificates"
	"serverpanel/internal/charts"
	"serverpanel/internal/checks"
	"serverpanel/internal/monitorrules"
)

// This file holds Site checks of Admin level (045), one check (046), and the figures of one check
// that 046 and the user's Site monitoring (093) share.

var siteChecksPage = Link{Name: "Site checks", Path: "/admin/monitoring/checks"}

// CheckFigures is the data of the page "check-figures". No Cards: no figures, as on 093 of a
// domain without checks. No Heading: no list. No MailForm.Action: no mail tick.
type CheckFigures struct {
	Cards         []FigureCard
	Chart         ChartCard
	Days          charts.DayBlocks
	Heading       string
	HeadingAction Link
	Table         Table
	Empty         string
	MailForm      Form
	Under         string
}

// The words of a check's state.
const (
	statusUp          Status = "Up"
	statusDown        Status = "Down"
	statusPaused      Status = "Paused"
	statusNotAskedYet Status = "Not checked yet"
)

// adminCheckScope is where the Admin level works on checks: its own, which it changes, and the
// users', which it may only pause and delete.
func adminCheckScope() checkScope {
	return checkScope{
		level:      accounts.LevelAdmin,
		checksPath: siteChecksPage.Path,
		listPath:   siteChecksPage.Path,
		breadcrumb: []Link{AdminLevel, monitoringPage, siteChecksPage},
		doneFor:    activity.ForServer,
		checkPath:  adminCheckPath,
		mayChange:  func(check checks.Check) bool { return !check.Owner.IsUser() },
		mayStop:    func(checks.Check) bool { return true },
	}
}

func adminCheckPath(number int64) string {
	return siteChecksPage.Path + "/" + strconv.FormatInt(number, 10)
}

// checkDoneFor is whom the Activity entry of a change to a check is for.
func checkDoneFor(check checks.Check) string {
	if check.Owner.IsUser() {
		return check.Owner.Username
	}
	return activity.ForServer
}

// addSiteCheckRoutes registers the site checks of Admin level.
//
//	GET  /admin/monitoring/checks                 045, ?page=
//	GET  /admin/monitoring/checks/add             047, ?kind=
//	POST /admin/monitoring/checks/add             store a new check of the kind posted
//	GET  /admin/monitoring/checks/{number}        046
//	GET  /admin/monitoring/checks/{number}/edit   047 as Edit check
//	POST /admin/monitoring/checks/{number}/edit   save the check
//	POST /admin/monitoring/checks/test            run the form's check once
//	POST /admin/monitoring/checks/pause           pause or resume a check, check=
//	POST /admin/monitoring/checks/delete          delete a check, check=
func (site *site) addSiteCheckRoutes(mux *http.ServeMux) {
	scope := adminCheckScope()
	mux.Handle("GET "+siteChecksPage.Path, site.at(accounts.LevelAdmin, site.showSiteChecks))
	mux.Handle("GET "+scope.addPath(), site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		kind, isKind := scope.kindAsked(r)
		if !isKind {
			http.NotFound(w, r)
			return
		}
		site.showCheckForm(w, r, actor, http.StatusOK, checkForm{scope: scope, kind: kind}, nil)
	}))
	mux.Handle("POST "+scope.addPath(), site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.addCheck(w, r, actor, scope)
	}))
	mux.Handle("GET "+siteChecksPage.Path+"/{number}", site.at(accounts.LevelAdmin, site.showAdminCheck))
	mux.Handle("GET "+siteChecksPage.Path+"/{number}/edit", site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showEditCheck(w, r, actor, scope)
	}))
	mux.Handle("POST "+siteChecksPage.Path+"/{number}/edit", site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.saveCheck(w, r, actor, scope)
	}))
	mux.Handle("POST "+siteChecksPage.Path+"/test", site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.testCheck(w, r, actor, scope)
	}))
	mux.Handle("POST "+scope.deletePath(), site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.deleteCheck(w, r, scope)
	}))
	mux.Handle("POST "+siteChecksPage.Path+"/pause", site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.pauseCheck(w, r, scope)
	}))
}

// showEditCheck shows the form of a check the scope may change; any other number is no page.
func (site *site) showEditCheck(w http.ResponseWriter, r *http.Request, actor accounts.Account, scope checkScope) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	check, isAllowed := site.checkNumbered(w, r, scope, number, true, notFound(r))
	if !isAllowed {
		return
	}
	site.showCheckForm(w, r, actor, http.StatusOK, checkForm{scope: scope, kind: check.Kind, edited: check}, nil)
}

// notFound answers a request as http.NotFound does, for a page that names what does not exist
// or is not the session's.
func notFound(r *http.Request) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { http.NotFound(w, r) }
}

func (site *site) showSiteChecks(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	all, err := site.checks.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	// The list is paged as every list is; it has no search box, so what it searches in is the name.
	checkList := list[checks.Check]{Path: siteChecksPage.Path, SearchIn: func(check checks.Check) string { return check.Name }}
	shown := checkList.show(listQueryOf(r, nil), all)
	figures, err := site.checks.FiguresOf(r.Context(), shown.Items)
	if err != nil {
		fail(w, err)
		return
	}
	table := Table{Label: siteChecksPage.Name, Columns: []Column{
		{Title: "Check"}, {Title: "Watches"}, {Title: "Status"}, {Title: "Answer time"}, {Title: "Last " + strconv.Itoa(charts.DaysShown) + " days"}, {Title: "Uptime"},
	}}
	for _, each := range figures {
		check := each.Check
		name := check.Name
		if check.Owner.IsUser() {
			name += " (" + check.Owner.Username + ")"
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: name, Path: adminCheckPath(check.Number)}, {Text: check.Watches()}, {Status: checkStatus(check)},
			{Text: answerTimeText(check)}, {Days: charts.BlocksOfDays(each.Uptime.Days)}, {Text: uptimeText(each.Uptime)},
		}})
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "plain-list", Page{
		Title: siteChecksPage.Name,
		Description: "Whether the sites answer, asked every minute. A check that fails twice in a row opens an alert. " +
			"The checks users made for their own sites are listed here too, each with its account behind its name.",
		Breadcrumb: []Link{AdminLevel, monitoringPage},
		Actions:    []Link{{Name: "Add check", Path: adminCheckScope().addPath()}},
		Content: PlainList{
			Toolbar: Toolbar{Paging: shown.Paging},
			Table:   table,
			Below:   "A check runs on this server, so it cannot tell that the server itself is unreachable. Alert rules has a heartbeat for that.",
		},
	})
}

func (site *site) showAdminCheck(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	scope := adminCheckScope()
	check, isAllowed := site.checkNumbered(w, r, scope, number, false, notFound(r))
	if !isAllowed {
		return
	}
	content, err := site.checkFigures(r.Context(), check, false)
	if err != nil {
		fail(w, err)
		return
	}
	pause := Link{Name: "Pause", Path: scope.pausePath()}
	if check.IsPaused {
		pause.Name = "Resume"
	}
	page := Page{
		Title: check.Name, TitleLabel: checkStatus(check), Description: checkDescription(check),
		Breadcrumb: []Link{AdminLevel, monitoringPage, siteChecksPage},
		Posts:      []Link{pause},
		PostFields: []HiddenField{{Name: paramCheck, Value: strconv.FormatInt(check.Number, 10)}},
		Content:    content,
	}
	if scope.mayChange(check) {
		page.Actions = []Link{{Name: "Edit", Path: scope.editPath(check.Number)}}
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "check-figures", page)
}

// checkFigures are the figures of one check: its answer time or, for a user, its state now, its
// uptime, its certificate, the chart of its answer time and its 30 days. For an admin its outages
// follow, as 046 lists them; 093 lists the domain's checks in their place.
func (site *site) checkFigures(ctx context.Context, check checks.Check, isForUser bool) (CheckFigures, error) {
	figures, err := site.checks.FiguresOf(ctx, []checks.Check{check})
	if err != nil {
		return CheckFigures{}, err
	}
	runs, err := site.checks.Runs(ctx, check)
	if err != nil {
		return CheckFigures{}, err
	}
	certificate, err := site.certificateCard(ctx, check)
	if err != nil {
		return CheckFigures{}, err
	}
	now := site.now()
	first := answerTimeCard(check, runs)
	if isForUser {
		first = nowCard(check, now)
	}
	content := CheckFigures{
		Cards: []FigureCard{first, uptimeCard(figures[0], now), certificate},
		Chart: answerTimeChart(runs, now),
		Days:  charts.BlocksOfDays(figures[0].Uptime.Days),
	}
	if !isForUser {
		content.Heading, content.Empty = "Outages", "No outage in the last "+strconv.Itoa(charts.DaysShown)+" days."
		content.Table = outagesTable(figures[0].Outages, check, now)
		if !check.Owner.IsUser() {
			opened, err := site.alerts.OfSubject(ctx, monitorrules.WatchSiteCheck, strconv.FormatInt(check.Number, 10))
			if err != nil {
				return CheckFigures{}, err
			}
			addAlertColumn(&content.Table, figures[0].Outages, opened)
		}
	}
	return content, nil
}

// addAlertColumn adds to the outages of an Admin-level check the alert each opened: a link while
// it is not resolved. A user's check opens no alert.
func addAlertColumn(table *Table, outages []checks.Outage, opened []alerts.Alert) {
	table.Columns = append(table.Columns, Column{Title: "Alert"})
	for position, outage := range outages {
		cell := Cell{Text: noFigure}
		if alert, isOpened := alertOfOutage(outage, opened); isOpened {
			cell = Cell{Text: alert.State()}
			if !alert.IsResolved() {
				cell.Path = alerts.AlertPath(alert.Number)
			}
		}
		table.Rows[position].Cells = append(table.Rows[position].Cells, cell)
	}
}

// alertOfOutage is the alert that opened during an outage, or at the look just after it ended.
func alertOfOutage(outage checks.Outage, opened []alerts.Alert) (alerts.Alert, bool) {
	lookAfterEnd := outage.Ended.Add(time.Duration(monitorrules.LookSeconds) * time.Second)
	for _, alert := range opened {
		if !alert.Began.Before(outage.Began) && (outage.IsOpen() || !alert.Began.After(lookAfterEnd)) {
			return alert, true
		}
	}
	return alerts.Alert{}, false
}

// checkStatus is a check's state: paused, down, up, or not asked yet.
func checkStatus(check checks.Check) Status {
	switch {
	case check.IsPaused:
		return statusPaused
	case check.IsDown():
		return statusDown
	case !check.State.HasRun:
		return statusNotAskedYet
	}
	return statusUp
}

// answerTimeText is what the last run found: its milliseconds, "Timed out", or what went wrong.
func answerTimeText(check checks.Check) string {
	result := check.State.LastResult
	switch {
	case !check.State.HasRun:
		return noFigure
	case result.HasPassed():
		return millisecondsText(float64(result.Milliseconds))
	case result.Failure.Reason == checks.ReasonTimeout:
		return "Timed out"
	}
	return result.Failure.Text(check.Address.Host)
}

// checkDescription is 046's line: what the check asks, how often and what it expects.
func checkDescription(check checks.Check) string {
	line := check.Watches() + " · every " + lowerFirst(checks.EveryText(check.Every))
	switch {
	case check.Kind == monitorrules.KindWeb && check.PageText != "":
		line += " · expects status " + strconv.Itoa(check.ExpectedStatus) + " and the text " + check.PageText
	case check.Kind == monitorrules.KindWeb:
		line += " · expects status " + strconv.Itoa(check.ExpectedStatus)
	case check.Kind == monitorrules.KindDNS && check.ExpectedAnswer != "":
		line += " · expects " + check.ExpectedAnswer
	}
	return line
}

func lowerFirst(text string) string {
	if text == "" || text[0] < 'A' || text[0] > 'Z' {
		return text
	}
	return string(text[0]+'a'-'A') + text[1:]
}

// answerTimeCard is 046's second card: the last run's answer time and the usual one.
func answerTimeCard(check checks.Check, runs []checks.Run) FigureCard {
	card := FigureCard{Title: "Answer time", Figure: answerTimeText(check)}
	if usually, isThere := checks.Usually(runs); isThere {
		card.Line = "Usually " + millisecondsText(float64(usually))
	}
	return card
}

// nowCard is 093's first card: whether the site answers now.
func nowCard(check checks.Check, now time.Time) FigureCard {
	card := FigureCard{Title: "Now"}
	result := check.State.LastResult
	asked := "asked " + lowerFirst(lastTriedText(check.State.LastStart, now))
	switch {
	case check.IsPaused:
		card.Figure = string(statusPaused)
	case !check.State.HasRun:
		card.Figure = "Not asked yet"
	case result.HasPassed():
		card.Figure, card.Line = "Answers", "In "+millisecondsText(float64(result.Milliseconds))+", "+asked
	default:
		card.Figure, card.Line = "Does not answer", result.Failure.Text(check.Address.Host)+", "+asked
	}
	return card
}

// uptimeCard is the share of the last 30 days, or of the time since the check was made, that it
// was up, with its outages.
func uptimeCard(figures checks.Figures, now time.Time) FigureCard {
	card := FigureCard{Title: "Uptime, " + strconv.Itoa(charts.DaysShown) + " days", Figure: uptimeText(figures.Uptime), Line: "No outage"}
	if figures.Check.Made.After(charts.FirstDayShown(now)) {
		card.Title = "Uptime since " + figures.Check.Made.In(time.Local).Format("2 January")
	}
	if count := len(figures.Outages); count > 0 {
		down := time.Duration(figures.Uptime.SecondsDown) * time.Second
		card.Line = carerules.UptimeText(down) + " down in " + countOf(count, "outage", "outages")
	}
	return card
}

// certificateCard is how long the certificate of the last https run has left and, for a site of
// this server, how milestone 8 renews it.
func (site *site) certificateCard(ctx context.Context, check checks.Check) (FigureCard, error) {
	card := FigureCard{Title: "Certificate", Figure: "No certificate"}
	if check.Kind != monitorrules.KindWeb || check.Address.Scheme != "https" {
		return card, nil
	}
	card.Figure = noFigure
	if ends := check.State.CertificateEnds; !ends.IsZero() {
		card.Figure = checks.DaysLeftText(ends, site.now())
	}
	owner, isSite, err := site.checks.SiteOf(ctx, check.Address.Host)
	if err != nil || !isSite {
		return card, err
	}
	row, err := site.certificates.RowOf(ctx, owner.Domain)
	if err != nil || row.Source != certificates.SourceLetsEncrypt {
		return card, err
	}
	card.Line = "Renews by itself"
	if row.Try.HasFailed {
		card.Line = "Its renewal failed on " + row.Try.Moment.In(time.Local).Format("2 January")
	}
	return card, nil
}

// answerTimeChart draws the answer time of the last 24 hours, one point a run, with a gap where a
// run failed.
func answerTimeChart(runs []checks.Run, now time.Time) ChartCard {
	const title, period = "Answer time", "Last 24 hours"
	points := make([]charts.Point, len(runs))
	var highest checks.Run
	for index, run := range runs {
		points[index] = charts.Point{Moment: run.Moment, Value: charts.Value{Number: float64(run.Milliseconds), IsMeasured: run.HasPassed}}
		if run.HasPassed && run.Milliseconds > highest.Milliseconds {
			highest = run
		}
	}
	from := now.Add(-monitorrules.AccountMinutesKeptHours * time.Hour)
	drawn := charts.Draw(points, from, now, unitFloor)
	card := ChartCard{Title: title + ", " + lowerFirst(period), IsEmpty: drawn.IsEmpty, Lines: drawn.Lines, Top: millisecondsText(drawn.Top)}
	var peak, peakAt string
	if !highest.Moment.IsZero() {
		peak, peakAt = millisecondsText(float64(highest.Milliseconds)), highest.Moment.In(time.Local).Format("15:04")
		card.Peak = "Peak " + peak + " at " + peakAt
	}
	latest := noFigure
	if count := len(runs); count > 0 && runs[count-1].HasPassed {
		latest = millisecondsText(float64(runs[count-1].Milliseconds))
	}
	card.Label = charts.Label(title, period, latest, peak, peakAt)
	return card
}

// outagesTable lists a check's outages of the last 30 days, newest first.
func outagesTable(outages []checks.Outage, check checks.Check, now time.Time) Table {
	table := Table{Label: "Outages", Columns: []Column{{Title: "Started"}, {Title: "Lasted"}, {Title: "What went wrong"}}}
	for _, outage := range outages {
		lasted := carerules.UptimeText(outage.Ended.Sub(outage.Began))
		if outage.IsOpen() {
			lasted = carerules.UptimeText(now.Sub(outage.Began)) + " so far"
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: takenText(outage.Began, now)}, {Text: lasted}, {Text: outage.Failure.Text(check.Address.Host)},
		}})
	}
	return table
}
