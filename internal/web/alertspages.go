package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/alerts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/checks"
	"serverpanel/internal/figures"
	"serverpanel/internal/monitorrules"
)

// This file holds Alerts (048) and one alert (049) of Admin level, with acknowledging and muting.

var alertsPage = Link{Name: "Alerts", Path: "/admin/monitoring/alerts"}

const (
	acknowledgeAlertsPath = "/admin/monitoring/alerts/acknowledge"
	muteAlertPath         = "/admin/monitoring/alerts/mute"
	// paramAlert names the alert a POST of 049 is about.
	paramAlert = "alert"
	// paramAlertState and paramSeverity are the filters of 048.
	paramAlertState = "state"
	paramSeverity   = "severity"
)

// addAlertRoutes registers Alerts and one alert.
//
//	GET  /admin/monitoring/alerts               048, ?state=, severity=, page=
//	GET  /admin/monitoring/alerts/{number}      049
//	POST /admin/monitoring/alerts/acknowledge   acknowledge the ticked alerts, or alert=
//	POST /admin/monitoring/alerts/mute          mute an alert for a day, alert=
func (site *site) addAlertRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+alertsPage.Path, site.at(accounts.LevelAdmin, site.showAlerts))
	mux.Handle("GET "+numberPath(alertsPage.Path, pathNumber), site.at(accounts.LevelAdmin, site.showAlert))
	mux.Handle("POST "+acknowledgeAlertsPath, site.at(accounts.LevelAdmin, site.acknowledgeAlerts))
	mux.Handle("POST "+muteAlertPath, site.at(accounts.LevelAdmin, site.muteAlert))
}

// alertStates and alertSeverities are the filters of 048; the first of each is every alert.
var (
	alertStates = []offered[string]{
		{param: "", label: "Every state"}, {param: "open", label: alerts.StateOpen, meaning: alerts.StateOpen},
		{param: "acknowledged", label: alerts.StateAcknowledged, meaning: alerts.StateAcknowledged},
		{param: "resolved", label: alerts.StateResolved, meaning: alerts.StateResolved},
	}
	alertSeverities = []offered[monitorrules.Severity]{
		{param: "", label: "Every severity"},
		{param: string(monitorrules.SeverityCritical), label: alerts.SeverityText(monitorrules.SeverityCritical), meaning: monitorrules.SeverityCritical},
		{param: string(monitorrules.SeverityWarning), label: alerts.SeverityText(monitorrules.SeverityWarning), meaning: monitorrules.SeverityWarning},
	}
)

// alertsAsked is what 048's address asks for.
type alertsAsked struct {
	state    offered[string]
	severity offered[monitorrules.Severity]
}

// fields are what every address of the list carries for the filters chosen.
func (asked alertsAsked) fields() []HiddenField {
	var fields []HiddenField
	if asked.state.param != "" {
		fields = append(fields, HiddenField{Name: paramAlertState, Value: asked.state.param})
	}
	if asked.severity.param != "" {
		fields = append(fields, HiddenField{Name: paramSeverity, Value: asked.severity.param})
	}
	return fields
}

func (asked alertsAsked) holds(alert alerts.Alert) bool {
	return (asked.state.meaning == "" || alert.State() == asked.state.meaning) &&
		(asked.severity.meaning == "" || alert.Severity == asked.severity.meaning)
}

func (site *site) showAlerts(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	var asked alertsAsked
	var isState, isSeverity bool
	asked.state, isState = choiceAsked(r, paramAlertState, alertStates)
	asked.severity, isSeverity = choiceAsked(r, paramSeverity, alertSeverities)
	if !isState || !isSeverity {
		http.NotFound(w, r)
		return
	}
	all, err := site.alerts.All(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	all = slices.DeleteFunc(all, func(alert alerts.Alert) bool { return !asked.holds(alert) })
	now := site.now()
	list := alertsList(asked, now)
	query := listQueryOf(r, nil)
	shown := list.show(query, all)
	table := Table{Label: alertsPage.Name, Form: tickedRowsForm}
	for _, column := range list.Columns {
		table.Columns = append(table.Columns, Column{Title: column.Title})
	}
	for _, alert := range shown.Items {
		table.Rows = append(table.Rows, Row{
			Key: addressNumber(alert.Number), Label: alert.Title, CannotBeTicked: alert.IsResolved(), Cells: list.cells(alert),
		})
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "ticked-list", Page{
		Title:       alertsPage.Name,
		Description: "What an alert rule caught. An alert closes by itself when its cause is gone; acknowledging one stops the reminders.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Actions:     []Link{alertRulesPage},
		Content: TickedList{
			Toolbar: Toolbar{
				Form:    tickedRowsForm,
				Filters: alertFilters(query, asked),
				Buttons: []ToolbarButton{{Label: "Acknowledge", PostsTo: acknowledgeAlertsPath}},
				Paging:  shown.Paging,
			},
			Table: table,
		},
	})
}

// alertsList describes 048 to the list view: the alerts come open first, then the newest first.
func alertsList(asked alertsAsked, now time.Time) list[alerts.Alert] {
	return list[alerts.Alert]{
		Path: alertsPage.Path, Always: asked.fields(),
		SearchIn: func(alert alerts.Alert) string { return alert.Title },
		Columns: []listColumn[alerts.Alert]{
			{Key: "alert", Title: "Alert", Cell: func(alert alerts.Alert) Cell {
				return Cell{Text: alert.Title, Path: alerts.AlertPath(alert.Number)}
			}},
			{Key: "about", Title: "About", Cell: func(alert alerts.Alert) Cell { return Cell{Text: alert.About} }},
			{Key: "severity", Title: "Severity", Cell: func(alert alerts.Alert) Cell { return Cell{Status: severityStatus(alert.Severity)} }},
			{Key: "started", Title: "Started", Cell: func(alert alerts.Alert) Cell { return Cell{Text: takenText(alert.Began, now)} }},
			{Key: "lasted", Title: "Lasted", Cell: func(alert alerts.Alert) Cell { return Cell{Text: lastedText(alert, now)} }},
			{Key: "state", Title: "State", Cell: func(alert alerts.Alert) Cell { return Cell{Status: alertStatus(alert)} }},
		},
	}
}

// alertFilters are the two buttons of 048; a new choice begins on the first page.
func alertFilters(query listQuery, asked alertsAsked) []Filter {
	query.Page = 1
	addressOf := func(chosen alertsAsked) string { return query.address(alertsPage.Path, chosen.fields()...) }
	return []Filter{
		choiceFilter("filter-state", "State", alertStates, asked.state.param, func(param string) string {
			chosen := asked
			chosen.state, _ = offeredNamed(alertStates, param)
			return addressOf(chosen)
		}),
		choiceFilter("filter-severity", "Severity", alertSeverities, asked.severity.param, func(param string) string {
			chosen := asked
			chosen.severity, _ = offeredNamed(alertSeverities, param)
			return addressOf(chosen)
		}),
	}
}

func severityStatus(severity monitorrules.Severity) Status {
	return Status(alerts.SeverityText(severity))
}

func alertStatus(alert alerts.Alert) Status {
	return Status(alert.State())
}

// lastedText is how long an alert lasted as 048 writes it, "3 h 50 min" or "3 days", with
// "so far" while it is open.
func lastedText(alert alerts.Alert, now time.Time) string {
	if alert.IsResolved() {
		return shortLengthText(alert.Ended.Sub(alert.Began))
	}
	return shortLengthText(now.Sub(alert.Began)) + " so far"
}

func shortLengthText(length time.Duration) string {
	const day = 24 * time.Hour
	if length >= day {
		return daysText(int(length / day))
	}
	return processorTimeText(length.Milliseconds())
}

// alertAsked reads the alert of a POST of 049; anything but an alert's number is refused.
func (site *site) alertAsked(w http.ResponseWriter, r *http.Request) (alerts.Alert, bool) {
	number, isNumber := parseNumber(r.FormValue(paramAlert))
	if !isNumber {
		refuse(w)
		return alerts.Alert{}, false
	}
	alert, err := site.alerts.AlertNumbered(r.Context(), number)
	if err != nil {
		answerServiceError(w, err)
		return alerts.Alert{}, false
	}
	return alert, true
}

// acknowledgeAlerts marks the ticked open alerts of 048, or the one of 049, with the admin.
func (site *site) acknowledgeAlerts(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	isFromAlertPage := r.PostForm.Has(paramAlert)
	ticked := r.PostForm[TickedField]
	if isFromAlertPage {
		ticked = r.PostForm[paramAlert]
	}
	if len(ticked) == 0 {
		http.Redirect(w, r, alertsPage.Path, http.StatusSeeOther)
		return
	}
	numbers, isAllowed := tickedAlerts(ticked)
	if !isAllowed {
		refuse(w)
		return
	}
	marked, err := site.alerts.Acknowledge(r.Context(), numbers, actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	if marked > 0 {
		noteActivity(r, "Acknowledge "+countOf(marked, "alert", "alerts"), activity.ForServer)
	}
	backTo := alertsPage.Path
	if isFromAlertPage {
		backTo = alerts.AlertPath(numbers[0])
	}
	sendOnWithNotice(w, r, backTo, noticeAlertAcknowledged)
}

// tickedAlerts reads the numbers of ticked alerts: at most MaxTickedRows, each a number.
func tickedAlerts(ticked []string) ([]int64, bool) {
	if len(ticked) > monitorrules.MaxTickedRows {
		return nil, false
	}
	numbers := make([]int64, 0, len(ticked))
	for _, text := range ticked {
		number, isNumber := parseNumber(text)
		if !isNumber {
			return nil, false
		}
		numbers = append(numbers, number)
	}
	return numbers, true
}

// muteAlert stops the notifications of an open alert for a day.
func (site *site) muteAlert(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	alert, isAlert := site.alertAsked(w, r)
	if !isAlert {
		return
	}
	if err := site.alerts.Mute(r.Context(), alert, actor.Username); err != nil {
		answerServiceError(w, err)
		return
	}
	noteActivity(r, "Mute alert "+alert.Title, activity.ForServer)
	sendOnWithNotice(w, r, alerts.AlertPath(alert.Number), noticeAlertMuted)
}

// answerMissingPage answers a page of an alert or a rule that is not there as a missing page.
func answerMissingPage(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, accounts.ErrNotAllowed) {
		http.NotFound(w, r)
		return
	}
	fail(w, err)
}

// AlertPage is the data of the page "alert-page": what happened, what was seen around the same
// time, and the rule.
type AlertPage struct {
	Happened []TimedLine
	Seen     []TimedLine
	Rule     []Detail
}

// TimedLine is a line with a moment at its end; no Path: no link.
type TimedLine struct {
	Text   string
	Path   string
	Moment string
}

// seenAroundSeconds is how far before and after an alert opened 049 looks for what else happened.
const seenAroundSeconds = 600

func (site *site) showAlert(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	alert, err := site.alerts.AlertNumbered(r.Context(), number)
	if err != nil {
		answerMissingPage(w, r, err)
		return
	}
	rule, err := site.alerts.Numbered(r.Context(), alert.Rule)
	if err != nil {
		fail(w, err)
		return
	}
	events, err := site.alerts.Events(r.Context(), alert.Number)
	if err != nil {
		fail(w, err)
		return
	}
	seen, err := site.seenAroundAlert(r, alert)
	if err != nil {
		fail(w, err)
		return
	}
	checkName, err := site.checkNameOfAlert(r.Context(), alert)
	if err != nil {
		fail(w, err)
		return
	}
	now := site.now()
	page := Page{
		Title:       alert.Title,
		TitleLabel:  alertStatus(alert),
		Description: alertDescription(alert, checkName, now),
		Breadcrumb:  []Link{AdminLevel, monitoringPage, alertsPage},
		Content:     AlertPage{Happened: happenedLines(alert, rule, events, now), Seen: seen, Rule: ruleDetails(rule)},
	}
	if !alert.IsResolved() {
		page.Posts = []Link{{Name: "Mute for a day", Path: muteAlertPath}}
		if !alert.IsAcknowledged() {
			page.Posts = append([]Link{{Name: "Acknowledge", Path: acknowledgeAlertsPath}}, page.Posts...)
		}
		page.PostFields = []HiddenField{{Name: paramAlert, Value: addressNumber(alert.Number)}}
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "alert-page", page)
}

// checkNameOfAlert is the name of the site check an alert of the check rule is about; empty for any
// other alert, and for a check that is gone.
func (site *site) checkNameOfAlert(ctx context.Context, alert alerts.Alert) (string, error) {
	number, isNumber := parseNumber(alert.Subject)
	if alert.About != alerts.AboutSiteCheck || !isNumber {
		return "", nil
	}
	check, err := site.checks.Numbered(ctx, number)
	if errors.Is(err, checks.ErrNoCheck) {
		return "", nil
	}
	return check.Name, err
}

// alertDescription is "Critical  ·  site check API answers  ·  open since today 12:48, for 14
// minutes", or from when to when it was open. The name stands after the kind when the alert has one.
func alertDescription(alert alerts.Alert, name string, now time.Time) string {
	about := strings.ToLower(alert.About)
	if name != "" {
		about += " " + name
	}
	parts := []string{alerts.SeverityText(alert.Severity), about}
	if alert.IsResolved() {
		parts = append(parts, "open from "+lowerFirstLetter(takenText(alert.Began, now))+" to "+lowerFirstLetter(takenText(alert.Ended, now)))
	} else {
		parts = append(parts, "open since "+lowerFirstLetter(takenText(alert.Began, now))+", for "+carerules.UptimeText(now.Sub(alert.Began)))
	}
	return strings.Join(parts, "  ·  ")
}

// lowerFirstLetter writes "Today 12:48" as "today 12:48" inside a sentence.
func lowerFirstLetter(text string) string {
	if text == "" || text[0] < 'A' || text[0] > 'Z' {
		return text
	}
	return string(text[0]+('a'-'A')) + text[1:]
}

// happenedLines are the alert's events, then the two lines worked out now: how many looks it has
// been open and when the next reminder goes out.
func happenedLines(alert alerts.Alert, rule alerts.Rule, events []alerts.Event, now time.Time) []TimedLine {
	var lines []TimedLine
	for _, event := range events {
		lines = append(lines, TimedLine{Text: event.Text, Moment: clockText(event.Moment)})
	}
	if alert.IsResolved() {
		return lines
	}
	lines = append(lines, TimedLine{Text: alerts.StillOpenText(alerts.LooksSince(alert, now)), Moment: clockText(now)})
	if next, isComing := alerts.NextReminder(alert, rule, now); isComing {
		lines = append(lines, TimedLine{Text: "Next reminder", Moment: clockText(next)})
	}
	return lines
}

// clockText is a moment as 049's lines end: its time of day in the server's zone.
func clockText(moment time.Time) string {
	return moment.In(time.Local).Format("15:04")
}

// ruleDetails is the card "Rule": the rule as it is now.
func ruleDetails(rule alerts.Rule) []Detail {
	return []Detail{
		{Term: "Rule", Value: Cell{Text: rule.Name, Path: alertRuleEditPath(rule.Number)}},
		{Term: "Opens when", Value: Cell{Text: rule.Sentence()}},
		{Term: "Severity", Value: Cell{Status: severityStatus(rule.Severity)}},
		{Term: "Notifies", Value: Cell{Text: rule.NotifiesText()}},
		{Term: "Reminds", Value: Cell{Text: rule.RemindsText()}},
	}
}

// seenAroundAlert lists what happened within seenAroundSeconds of the alert's opening: the other
// alerts open then, and the events the look noted.
func (site *site) seenAroundAlert(r *http.Request, alert alerts.Alert) ([]TimedLine, error) {
	around := time.Duration(seenAroundSeconds) * time.Second
	from, to := alert.Began.Add(-around), alert.Began.Add(around)
	all, err := site.alerts.All(r.Context())
	if err != nil {
		return nil, err
	}
	var lines []TimedLine
	for _, other := range all {
		isOpenThen := other.Began.Before(to) && (!other.IsResolved() || other.Ended.After(from))
		if other.Number != alert.Number && isOpenThen {
			lines = append(lines, TimedLine{Text: other.Title, Path: alerts.AlertPath(other.Number), Moment: clockText(other.Began)})
		}
	}
	events, err := site.figures.EventsBetween(r.Context(), from, to)
	if err != nil {
		return nil, err
	}
	for _, event := range events {
		lines = append(lines, eventLine(event))
	}
	return lines, nil
}

// eventLine is one event the look noted, leading to the page that shows more of it.
func eventLine(event figures.Event) TimedLine {
	line := TimedLine{Moment: eventMomentText(event), Path: webServerPage.Path}
	switch event.Kind {
	case figures.EventBusyProcess:
		line.Text = "Process " + strconv.FormatInt(event.Value, 10) + " of " + event.Subject + " uses a whole core"
		line.Path = processesPage.Path + "?" + url.Values{paramUser: {event.Subject}}.Encode()
	case figures.EventPoolAtLimit:
		line.Text = "PHP pool " + event.Subject + " had all its " + strconv.FormatInt(event.Value, 10) + " workers busy"
	case figures.EventSiteErrors:
		line.Text = strconv.FormatInt(event.Value, 10) + " requests of " + event.Subject + " were answered with an error"
	}
	return line
}

// eventMomentText is "since 09:58" for what still goes on, "12:46" for one look, else from and to.
func eventMomentText(event figures.Event) string {
	switch {
	case event.Ended.IsZero():
		return "since " + clockText(event.Began)
	case event.Ended.Equal(event.Began):
		return clockText(event.Began)
	}
	return clockText(event.Began) + " to " + clockText(event.Ended)
}
