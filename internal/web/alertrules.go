package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/alerts"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/notify"
	"serverpanel/internal/settings"
)

// This file holds Alert rules (050) with the heartbeat's card, and Add rule (051), which is Edit
// rule too.

var (
	alertRulesPage = Link{Name: "Alert rules", Path: "/admin/monitoring/rules"}
	addRulePage    = Link{Name: "Add rule", Path: "/admin/monitoring/rules/add"}
)

const (
	switchRulePath = "/admin/monitoring/rules/switch"
	deleteRulePath = "/admin/monitoring/rules/delete"
	heartbeatPath  = "/admin/monitoring/heartbeat"
	// paramRule names the rule a POST of 050 is about.
	paramRule = "rule"
)

func alertRuleEditPath(number int64) string {
	return numberPath(alertRulesPage.Path, addressNumber(number)) + "/edit"
}

// addAlertRuleRoutes registers Alert rules and its form.
//
//	GET  /admin/monitoring/rules                 050
//	GET  /admin/monitoring/rules/add             051
//	POST /admin/monitoring/rules/add             store a new rule
//	GET  /admin/monitoring/rules/{number}/edit   051 as Edit rule
//	POST /admin/monitoring/rules/{number}/edit   save the rule
//	POST /admin/monitoring/rules/switch          switch a rule on or off, rule=
//	POST /admin/monitoring/rules/delete          delete a rule an admin added, rule=
//	POST /admin/monitoring/heartbeat             save the heartbeat's address and pace
func (site *site) addAlertRuleRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+alertRulesPage.Path, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		current := site.settings.Current()
		site.showAlertRules(w, r, actor, http.StatusOK, heartbeatTyped{
			address: current.Text(settings.HeartbeatAddress), every: strconv.Itoa(current.Number(settings.HeartbeatEvery)),
		}, nil)
	}))
	mux.Handle("GET "+addRulePage.Path, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		showRuleForm(w, r, actor, http.StatusOK, alerts.Rule{}, newRuleTyped(), nil)
	}))
	mux.Handle("POST "+addRulePage.Path, site.at(accounts.LevelAdmin, site.addRule))
	mux.Handle("GET "+alertRulesPage.Path+"/{number}/edit", site.at(accounts.LevelAdmin, site.editRuleForm))
	mux.Handle("POST "+alertRulesPage.Path+"/{number}/edit", site.at(accounts.LevelAdmin, site.saveRule))
	mux.Handle("POST "+switchRulePath, site.at(accounts.LevelAdmin, site.switchRule))
	mux.Handle("POST "+deleteRulePath, site.at(accounts.LevelAdmin, site.deleteRule))
	mux.Handle("POST "+heartbeatPath, site.at(accounts.LevelAdmin, site.saveHeartbeat))
}

// AlertRulesPage is the data of the page "alert-rules": the list of rules and the heartbeat's card.
type AlertRulesPage struct {
	Toolbar   Toolbar
	Table     Table
	Heartbeat HeartbeatCard
}

// HeartbeatCard is the card "When the server itself is down": its two fields and how the last
// call went.
type HeartbeatCard struct {
	Action string
	Error  string
	Fields []Field
	Line   string
}

// ErrorAlert turns the card's own error into the alert shown above its fields.
func (card HeartbeatCard) ErrorAlert() Alert {
	return Alert{Kind: Failure, Title: card.Error}
}

// heartbeatTyped is what the heartbeat's form holds.
type heartbeatTyped struct {
	address, every string
}

func (site *site) showAlertRules(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, typed heartbeatTyped, refused *accounts.FieldError) {
	rules, err := site.alerts.Rules(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	list := alertRulesList()
	shown := list.show(listQueryOf(r, nil), rules)
	table := Table{Label: alertRulesPage.Name}
	for _, column := range list.Columns {
		table.Columns = append(table.Columns, Column{Title: column.Title})
	}
	var dialogs []ConfirmDialog
	for _, rule := range shown.Items {
		table.Rows = append(table.Rows, Row{Cells: list.cells(rule), Menu: ruleMenu(rule)})
		if !rule.IsSeeded() {
			dialogs = append(dialogs, deleteRuleDialog(rule))
		}
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "alert-rules", Page{
		Title:       alertRulesPage.Name,
		Description: "When something becomes an alert and who hears about it. Notifications sets the mail address and the webhook.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Dialogs:     dialogs,
		Content: AlertRulesPage{
			Toolbar:   Toolbar{Buttons: []ToolbarButton{{Label: addRulePage.Name, Path: addRulePage.Path}}, Paging: shown.Paging},
			Table:     table,
			Heartbeat: heartbeatCard(typed, refused, site.notifications.Heartbeat(), site.now()),
		},
	})
}

// alertRulesList describes 050 to the list view, in the order the rules were made.
func alertRulesList() list[alerts.Rule] {
	return list[alerts.Rule]{
		Path:     alertRulesPage.Path,
		SearchIn: func(rule alerts.Rule) string { return rule.Name },
		Columns: []listColumn[alerts.Rule]{
			{Key: "rule", Title: "Rule", Cell: func(rule alerts.Rule) Cell { return Cell{Text: rule.Name} }},
			{Key: "when", Title: "Opens an alert when", Cell: func(rule alerts.Rule) Cell { return Cell{Text: rule.Sentence()} }},
			{Key: "severity", Title: "Severity", Cell: func(rule alerts.Rule) Cell { return Cell{Status: severityStatus(rule.Severity)} }},
			{Key: "notifies", Title: "Notifies", Cell: func(rule alerts.Rule) Cell { return Cell{Text: rule.NotifiesText()} }},
			{Key: "state", Title: "State", Cell: func(rule alerts.Rule) Cell { return Cell{Status: onOrOff(rule.IsOn)} }},
		},
	}
}

func onOrOff(isOn bool) Status {
	if isOn {
		return On
	}
	return Off
}

// ruleMenu is a rule's row menu: Edit, the switch, and Delete for a rule an admin added.
func ruleMenu(rule alerts.Rule) RowMenu {
	switchLabel := "Switch on"
	if rule.IsOn {
		switchLabel = "Switch off"
	}
	number := addressNumber(rule.Number)
	menu := RowMenu{ID: "rule-" + number, Label: "Actions for " + rule.Name, Items: []MenuItem{
		{Label: "Edit", Path: alertRuleEditPath(rule.Number)},
		{Label: switchLabel, PostsTo: switchRulePath, Field: paramRule, Value: number},
	}}
	if !rule.IsSeeded() {
		menu.Items = append(menu.Items, MenuItem{Label: "Delete", Opens: deleteRuleDialog(rule).ID, IsDanger: true})
	}
	return menu
}

// deleteRuleDialog is the question asked before a rule an admin added is deleted.
func deleteRuleDialog(rule alerts.Rule) ConfirmDialog {
	number := addressNumber(rule.Number)
	return ConfirmDialog{
		ID:      "delete-rule-" + number,
		Title:   "Delete rule " + rule.Name + "?",
		Text:    "The rule is deleted with the alerts it opened.",
		Confirm: "Delete",
		PostsTo: deleteRulePath,
		Fields:  []HiddenField{{Name: paramRule, Value: number}},
	}
}

// heartbeatEveryOptions are the choices of "Every".
var heartbeatEveryOptions = []Option{{Value: "60", Label: "Minute"}, {Value: "300", Label: "5 minutes"}, {Value: "900", Label: "15 minutes"}}

func heartbeatCard(typed heartbeatTyped, refused *accounts.FieldError, last notify.HeartbeatCall, now time.Time) HeartbeatCard {
	card := HeartbeatCard{
		Action: heartbeatPath,
		Fields: []Field{
			{Kind: Text, Name: notify.FieldHeartbeatAddress, Label: "Address to call", Value: typed.address, IsCode: true, Placeholder: "https://"},
			{Kind: Select, Name: notify.FieldHeartbeatEvery, Label: "Every", Value: typed.every, Options: heartbeatEveryOptions},
		},
		Line: heartbeatLine(typed.address, last, now),
	}
	if refused != nil && !showErrorUnder(card.Fields, refused) {
		card.Error = refused.Message
	}
	return card
}

// heartbeatLine says how the last call went: "Last call 20 seconds ago, answered 200.", or why
// none got through, or that nothing is called.
func heartbeatLine(address string, last notify.HeartbeatCall, now time.Time) string {
	switch {
	case address == "":
		return "No address is stored, so nothing is called."
	case !last.HasCalled:
		return "Not called yet."
	case last.Failure != "":
		return "Last call " + agoText(last.Moment, now) + ": " + last.Failure + "."
	}
	return "Last call " + agoText(last.Moment, now) + ", answered " + strconv.Itoa(last.Status) + "."
}

// agoText is "20 seconds ago", "3 minutes ago", and then as a run is taken.
func agoText(moment, now time.Time) string {
	if since := now.Sub(moment); since < time.Minute {
		return countOf(int(since/time.Second), "second", "seconds") + " ago"
	}
	return lowerFirstLetter(lastTriedText(moment, now))
}

// saveHeartbeat stores the heartbeat's address and pace; a refused field shows 050 again.
func (site *site) saveHeartbeat(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := heartbeatTyped{address: r.PostForm.Get(notify.FieldHeartbeatAddress), every: r.PostForm.Get(notify.FieldHeartbeatEvery)}
	if err := site.notifications.SaveHeartbeat(r.Context(), typed.address, typed.every); err != nil {
		if refused := errorForForm(w, err); refused != nil {
			site.showAlertRules(w, r, actor, statusRefusedForm, typed, refused)
		}
		return
	}
	sendOnWithNotice(w, r, alertRulesPage.Path, noticeHeartbeatSaved)
}

// ruleAsked reads the rule of a POST of 050; anything but a rule's number is refused.
func (site *site) ruleAsked(w http.ResponseWriter, r *http.Request, number string) (alerts.Rule, bool) {
	parsed, isNumber := parseNumber(number)
	if !isNumber {
		refuse(w)
		return alerts.Rule{}, false
	}
	rule, err := site.alerts.Numbered(r.Context(), parsed)
	if err != nil {
		answerServiceError(w, err)
		return alerts.Rule{}, false
	}
	return rule, true
}

func (site *site) switchRule(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	rule, isRule := site.ruleAsked(w, r, r.PostForm.Get(paramRule))
	if !isRule {
		return
	}
	switched, err := site.alerts.Switch(r.Context(), rule)
	if err != nil {
		fail(w, err)
		return
	}
	what, notice := "Switch off alert rule ", noticeAlertRuleOff
	if switched.IsOn {
		what, notice = "Switch on alert rule ", noticeAlertRuleOn
	}
	noteActivity(r, what+rule.Name, activity.ForServer)
	sendOnWithNotice(w, r, alertRulesPage.Path, notice)
}

func (site *site) deleteRule(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	rule, isRule := site.ruleAsked(w, r, r.PostForm.Get(paramRule))
	if !isRule {
		return
	}
	if err := site.alerts.Delete(r.Context(), rule); err != nil {
		answerServiceError(w, err)
		return
	}
	noteActivity(r, "Delete alert rule "+rule.Name, activity.ForServer)
	sendOnWithNotice(w, r, alertRulesPage.Path, noticeAlertRuleDeleted)
}

func (site *site) addRule(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := ruleFieldsPosted(r)
	added, err := site.alerts.Add(r.Context(), typed)
	if err != nil {
		if refused := errorForForm(w, err); refused != nil {
			showRuleForm(w, r, actor, statusRefusedForm, alerts.Rule{}, typed, refused)
		}
		return
	}
	noteActivity(r, "Add alert rule "+added.Name, activity.ForServer)
	sendOnWithNotice(w, r, alertRulesPage.Path, noticeAlertRuleAdded)
}

func (site *site) editRuleForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	number, isNumber := numberInPath(w, r)
	if !isNumber {
		return
	}
	rule, err := site.alerts.Numbered(r.Context(), number)
	if err != nil {
		answerMissingPage(w, r, err)
		return
	}
	showRuleForm(w, r, actor, http.StatusOK, rule, typedOf(rule), nil)
}

func (site *site) saveRule(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	rule, isRule := site.ruleAsked(w, r, r.PathValue("number"))
	if !isRule {
		return
	}
	typed := ruleFieldsPosted(r)
	saved, err := site.alerts.Save(r.Context(), rule, typed)
	if err != nil {
		if refused := errorForForm(w, err); refused != nil {
			showRuleForm(w, r, actor, statusRefusedForm, rule, typed, refused)
		}
		return
	}
	noteActivity(r, "Change alert rule "+saved.Name, activity.ForServer)
	sendOnWithNotice(w, r, alertRulesPage.Path, noticeAlertRuleSaved)
}

// ruleFields are the names a rule's form posts.
var ruleFields = []string{
	alerts.FieldName, alerts.FieldWatch, alerts.FieldComparison, alerts.FieldValue, alerts.FieldMinutes, alerts.FieldSeverity,
	alerts.FieldMail, alerts.FieldWebhook, alerts.FieldRemind, alerts.FieldOver, alerts.FieldOn,
}

// ruleFieldsPosted keeps of a POST the fields of a rule's form alone.
func ruleFieldsPosted(r *http.Request) url.Values {
	typed := url.Values{}
	for _, name := range ruleFields {
		if r.PostForm.Has(name) {
			typed.Set(name, r.PostForm.Get(name))
		}
	}
	return typed
}

// newRuleTyped is what Add rule opens with, as drawn.
func newRuleTyped() url.Values {
	return url.Values{
		alerts.FieldWatch: {string(monitorrules.WatchMemory)}, alerts.FieldComparison: {string(monitorrules.ComparisonAbove)},
		alerts.FieldMinutes: {"10"}, alerts.FieldSeverity: {string(monitorrules.SeverityWarning)},
		alerts.FieldMail: {"on"}, alerts.FieldRemind: {"3600"}, alerts.FieldOver: {"on"},
	}
}

// typedOf is what Edit rule opens with: the rule as stored, its value as it is typed.
func typedOf(rule alerts.Rule) url.Values {
	typed := url.Values{
		alerts.FieldName: {rule.Name}, alerts.FieldWatch: {string(rule.Watch)}, alerts.FieldComparison: {string(rule.Comparison)},
		alerts.FieldValue: {typedValue(rule)}, alerts.FieldMinutes: {strconv.Itoa(rule.Minutes)},
		alerts.FieldSeverity: {string(rule.Severity)}, alerts.FieldRemind: {strconv.Itoa(rule.RemindSeconds)},
	}
	for name, isSet := range map[string]bool{alerts.FieldMail: rule.ByMail, alerts.FieldWebhook: rule.ByWebhook, alerts.FieldOver: rule.TellsWhenOver, alerts.FieldOn: rule.IsOn} {
		if isSet {
			typed.Set(name, "on")
		}
	}
	return typed
}

// typedValue is a rule's value as its field takes it: without the unit, which stands beside it.
func typedValue(rule alerts.Rule) string {
	if rule.Watch == monitorrules.WatchService {
		return ""
	}
	return strings.TrimSuffix(alerts.ValueText(rule.Watch, rule.Value), "%")
}

// watchLabels name the choices of "Watch".
var watchLabels = map[monitorrules.Watch]string{
	monitorrules.WatchLoad: "Load", monitorrules.WatchProcessor: "Processor", monitorrules.WatchMemory: "Memory in use",
	monitorrules.WatchSwap: "Swap in use", monitorrules.WatchFileSystem: "A file system", monitorrules.WatchMailQueue: "The mail queue",
	monitorrules.WatchFailedSignIns: "Failed sign-ins", monitorrules.WatchService: "A service", monitorrules.WatchBackups: "Backups",
}

// valueUnits are the words beside the value for each watch.
var valueUnits = map[monitorrules.Watch]string{
	monitorrules.WatchProcessor: "%", monitorrules.WatchMemory: "%", monitorrules.WatchSwap: "%", monitorrules.WatchFileSystem: "%",
	monitorrules.WatchMailQueue: "messages", monitorrules.WatchFailedSignIns: "in an hour", monitorrules.WatchBackups: "hours",
}

const valueHelp = "Load as a number with up to two decimals; a whole per cent for processor, memory, swap and a file system; " +
	"messages for the mail queue; failed sign-ins in an hour; hours since the last complete backup; nothing for a service."

var minutesOptions = []Option{
	{Value: "0", Label: "At once"}, {Value: "1", Label: "1 minute"}, {Value: "5", Label: "5 minutes"}, {Value: "10", Label: "10 minutes"},
	{Value: "15", Label: "15 minutes"}, {Value: "30", Label: "30 minutes"}, {Value: "60", Label: "60 minutes"},
}

var remindOptions = []Option{
	{Value: "0", Label: alerts.RemindTexts[0]}, {Value: "3600", Label: alerts.RemindTexts[3600]},
	{Value: "21600", Label: alerts.RemindTexts[21600]}, {Value: "86400", Label: alerts.RemindTexts[86400]},
}

// showRuleForm shows Add rule, or Edit rule for a stored rule. A rule with a fixed sentence shows
// its sentence as text and the switch in place of the fields of its condition.
func showRuleForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, rule alerts.Rule, typed url.Values, refused *accounts.FieldError) {
	title, action := addRulePage.Name, addRulePage.Path
	if rule.Number != 0 {
		title, action = "Edit rule", alertRuleEditPath(rule.Number)
	}
	var fields []Field
	if rule.Number != 0 && rule.HasFixedSentence() {
		fields = []Field{
			{Kind: Text, Name: "sentence", Label: "Opens an alert when", Value: rule.Sentence(), Disabled: true, Wide: true},
			{Kind: Switch, Name: alerts.FieldOn, Label: "On", Checked: typed.Has(alerts.FieldOn), Wide: true},
		}
	} else {
		fields = conditionFields(typed)
	}
	fields = append(fields, noticeFields(typed, actor)...)
	form := Form{Action: action, Columns: 3, Fields: fields, Submit: "Save", CancelPath: alertRulesPage.Path}
	if refused != nil {
		form = form.withError(refused)
	}
	description := "Can watch: load, processor, memory, swap, a file system, a service, the mail queue, failed sign-ins and backups."
	if rule.Number != 0 {
		description = rule.Name
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "one-form", Page{
		Title: title, Description: description, Breadcrumb: []Link{AdminLevel, monitoringPage, alertRulesPage}, Content: form,
	})
}

// conditionFields are the name and what the rule watches, compares, and for how long.
func conditionFields(typed url.Values) []Field {
	watch := monitorrules.Watch(typed.Get(alerts.FieldWatch))
	var watches []Option
	for _, each := range monitorrules.FormWatches {
		watches = append(watches, Option{Value: string(each), Label: watchLabels[each]})
	}
	return []Field{
		{Kind: Text, Name: alerts.FieldName, Label: "Name", Value: typed.Get(alerts.FieldName), Required: true, Wide: true},
		{Kind: Select, Name: alerts.FieldWatch, Label: "Watch", Value: string(watch), Options: watches},
		{Kind: Select, Name: alerts.FieldComparison, Label: "Is", Value: typed.Get(alerts.FieldComparison), Options: []Option{
			{Value: string(monitorrules.ComparisonAbove), Label: "Above"}, {Value: string(monitorrules.ComparisonBelow), Label: "Below"},
			{Value: string(monitorrules.ComparisonNotRunning), Label: "Is not running"},
		}},
		{Kind: Text, Name: alerts.FieldValue, Label: "Value", Value: typed.Get(alerts.FieldValue), After: valueUnits[watch], Help: valueHelp},
		{Kind: Select, Name: alerts.FieldMinutes, Label: "For at least", Value: typed.Get(alerts.FieldMinutes), Options: minutesOptions,
			Help: "A short peak then opens no alert.", Wide: true},
	}
}

// noticeFields are severity, channels, reminder and "Also tell when it is over".
func noticeFields(typed url.Values, actor accounts.Account) []Field {
	return []Field{
		{Kind: Radios, Name: alerts.FieldSeverity, Label: "Severity", Value: typed.Get(alerts.FieldSeverity), Wide: true, Options: []Option{
			{Value: string(monitorrules.SeverityWarning), Label: alerts.SeverityText(monitorrules.SeverityWarning)},
			{Value: string(monitorrules.SeverityCritical), Label: alerts.SeverityText(monitorrules.SeverityCritical)},
		}},
		{Kind: Checkboxes, Name: "notify", Label: "Notify", Wide: true, Ticks: []Tick{
			{Name: alerts.FieldMail, Label: "Mail to " + actor.Email, Checked: typed.Has(alerts.FieldMail)},
			{Name: alerts.FieldWebhook, Label: "Webhook", Checked: typed.Has(alerts.FieldWebhook)},
		}},
		{Kind: Select, Name: alerts.FieldRemind, Label: "Remind while open", Value: typed.Get(alerts.FieldRemind), Options: remindOptions, Wide: true},
		{Kind: Checkbox, Name: alerts.FieldOver, Label: "Also tell when it is over", Checked: typed.Has(alerts.FieldOver), Wide: true},
	}
}
