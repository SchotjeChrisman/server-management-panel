package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"serverpanel/internal/alerts"
)

// hostileTitle is an alert title with markup in it, as a service's name could carry; every page
// shows it as text.
const hostileTitle, hostileTitleEscaped = `<script>alert(1)</script> is not running`, `&lt;script&gt;alert(1)&lt;/script&gt; is not running`

// openAlert puts in an alert of the seeded rule as the look opens one, begun the minutes ago, and
// returns its number.
func (panel *testPanel) openAlert(seed, subject, title string, minutesAgo int) int64 {
	panel.t.Helper()
	began := time.Now().Add(-time.Duration(minutesAgo) * time.Minute).Unix()
	result, err := panel.database.ExecContext(context.Background(), `INSERT INTO alerts (rule, subject, title, severity, began, last_notified)
		SELECT number, ?, ?, severity, ?, ? FROM alert_rules WHERE seed = ?`, subject, title, began, began, seed)
	if err != nil {
		panel.t.Fatal(err)
	}
	number, err := result.LastInsertId()
	if err != nil {
		panel.t.Fatal(err)
	}
	if _, err := panel.database.ExecContext(context.Background(), "INSERT INTO alert_events (alert, moment, text) VALUES (?, ?, ?)",
		number, began, "The alert opened"); err != nil {
		panel.t.Fatal(err)
	}
	return number
}

func TestAlertsAndTheBell(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	memory := panel.openAlert("memory", "", "Memory above 90%", 30)
	service := panel.openAlert("service_stops", "proftpd", hostileTitle, 14)
	servicePath := alerts.AlertPath(service)

	list := boss.get(alertsPage.Path).Body.String()
	wantInOrder(t, list, `id="page-title">Alerts</h1>`, `href="/admin/monitoring/rules"`, `scope="col">Alert</th>`, `scope="col">About</th>`, `scope="col">Severity</th>`, `scope="col">Started</th>`,
		`scope="col">Lasted</th>`, `scope="col">State</th>`,
		`<a href="`+servicePath+`">`+hostileTitleEscaped+`</a>`, "Service", "Critical", "14 min so far", "Open",
		`<a href="`+alerts.AlertPath(memory)+`">Memory above 90%</a>`, "Server", "Warning", "30 min so far", "Open")
	wantNone(t, list, hostileTitle)
	// The bell names every open alert, so the rows are told apart by their cell.
	alertRow := func(number int64) string { return `data-label="Alert"><a href="` + alerts.AlertPath(number) + `"` }
	onlyWarnings := boss.get(alertsPage.Path + "?severity=warning").Body.String()
	wantAll(t, onlyWarnings, alertRow(memory))
	wantNone(t, onlyWarnings, alertRow(service))

	page := boss.get(servicePath).Body.String()
	wantInOrder(t, page, `id="page-title">`+hostileTitleEscaped, "Open",
		`action="/admin/monitoring/alerts/acknowledge"`, `name="alert" value="`+strconv.FormatInt(service, 10)+`"`, `action="/admin/monitoring/alerts/mute"`,
		"Critical  ·  service  ·  open since today", "for 14 minutes", "What happened", "The alert opened", "Still open after 14 looks", "Next reminder",
		"Seen around the same time", `<a href="`+alerts.AlertPath(memory)+`">Memory above 90%</a>`,
		"Rule", `<a href="/admin/monitoring/rules/`, `">Service stops</a>`, "Opens when", "Severity", "Notifies", "Reminds")
	wantNone(t, page, hostileTitle)

	// The bell is an admin's: the newest first, with its severity and age.
	wantInOrder(t, page, `popovertarget="alerts-menu" aria-label="Alerts, 2 open"`, "2 alerts are open",
		hostileTitleEscaped, "Critical  ·  14 minutes ago", "Memory above 90%", "Warning  ·  30 minutes ago", "Show all alerts")
	for account, home := range map[string]string{"hostco": "/reseller", "alice": "/user"} {
		shown := panel.visitorAs(account).get(home)
		wantStatus(t, shown, http.StatusOK)
		wantNone(t, shown.Body.String(), "alerts-menu")
	}

	// 040 and 005 tell of the open alerts too.
	monitoring := boss.get(monitoringPage.Path).Body.String()
	wantInOrder(t, monitoring, `pf-v6-c-alert pf-m-danger`, "2 alerts are open", hostileTitleEscaped+"  ·  Memory above 90%",
		`href="/admin/monitoring/alerts">`, "Everything watched",
		`<a href="/admin/monitoring/checks">Site checks</a>`, "Fine", "No site is checked.",
		`<a href="/admin/monitoring/services">Service uptime</a>`, "Trouble",
		`<a href="/admin/monitoring/resources">Resource history</a>`, "Look at it",
		`<a href="/admin/updates">Operating system updates</a>`)
	wantAll(t, boss.get("/admin").Body.String(), "Open alerts", sidebarLink("/admin/monitoring/rules", "Alert rules"))

	soFar := len(panel.logged())
	wantStatus(t, boss.post(acknowledgeAlertsPath, url.Values{TickedField: {"one"}}), http.StatusForbidden)
	wantRedirect(t, boss.post(acknowledgeAlertsPath, url.Values{paramAlert: {strconv.FormatInt(service, 10)}}), servicePath+"?notice=alert-acknowledged")
	wantRedirect(t, boss.post(muteAlertPath, url.Values{paramAlert: {strconv.FormatInt(service, 10)}}), servicePath+"?notice=alert-muted")
	wantRedirect(t, boss.post(acknowledgeAlertsPath, url.Values{TickedField: {strconv.FormatInt(memory, 10), strconv.FormatInt(service, 10)}}),
		alertsPage.Path+"?notice=alert-acknowledged")
	wantLoggedNext(t, panel, soFar, "acknowledging and muting",
		did("Acknowledge 1 alert", "Server", "boss"), did("Mute alert "+hostileTitle, "Server", "boss"), did("Acknowledge 1 alert", "Server", "boss"))
	acknowledged := boss.get(servicePath).Body.String()
	wantAll(t, acknowledged, "Acknowledged by boss", "Muted for a day by boss", `action="/admin/monitoring/alerts/mute"`)
	wantNone(t, acknowledged, `action="/admin/monitoring/alerts/acknowledge"`)
	wantAll(t, boss.get(alertsPage.Path+"?state=acknowledged").Body.String(), alertRow(memory), alertRow(service))
	wantNone(t, boss.get(alertsPage.Path+"?state=open").Body.String(), alertRow(memory))
}

func TestAlertRulesAndTheHeartbeat(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	rules := boss.get(alertRulesPage.Path).Body.String()
	wantInOrder(t, rules, `href="/admin/monitoring/rules/add"`, `scope="col">Rule</th>`, `scope="col">Opens an alert when</th>`,
		cellOf("Rule", "Load"), "Above 4 for 10 minutes", cellOf("Rule", "Updates"),
		"When the server itself is down", "The panel runs on this server, so it cannot warn that the server is unreachable.",
		`name="heartbeat_address" value=""`, `<option value="60" selected>Minute</option>`, "No address is stored, so nothing is called.")
	// A seeded rule can be switched off but not deleted.
	wantNone(t, rules, `formaction="/admin/monitoring/rules/delete"`, `action="/admin/monitoring/rules/delete"`)

	form := boss.get(addRulePage.Path).Body.String()
	wantInOrder(t, form, "Can watch: load, processor, memory, swap, a file system, a service, the mail queue, failed sign-ins and backups.",
		`name="name"`, `name="watch"`, `<option value="memory" selected>Memory in use</option>`, `name="value"`, "A short peak then opens no alert.",
		`name="severity"`, "Mail to boss@example.com", "Also tell when it is over")

	soFar := len(panel.logged())
	added := url.Values{alerts.FieldName: {"<b>Queue</b> grows"}, alerts.FieldWatch: {"mail_queue"}, alerts.FieldComparison: {"above"},
		alerts.FieldValue: {"200"}, alerts.FieldMinutes: {"5"}, alerts.FieldSeverity: {"warning"}, alerts.FieldMail: {"on"}, alerts.FieldRemind: {"0"}}
	wantRedirect(t, boss.post(addRulePage.Path, added), alertRulesPage.Path+"?notice=alert-rule-added")
	refused := url.Values{}
	for name, values := range added {
		refused[name] = values
	}
	refused.Set(alerts.FieldValue, "lots")
	wantStatus(t, boss.post(addRulePage.Path, refused), statusRefusedForm)
	listed := boss.get(alertRulesPage.Path).Body.String()
	wantAll(t, listed, "&lt;b&gt;Queue&lt;/b&gt; grows", "More than 200 messages for 5 minutes", `value="14"`)
	// Deleting a rule asks first: its menu entry opens the dialog and posts nothing itself.
	wantAll(t, listed, `commandfor="delete-rule-14"`, `id="delete-rule-14"`)
	wantNone(t, listed, "<b>Queue</b>")

	editPath := alertRuleEditPath(14)
	wantAll(t, boss.get(editPath).Body.String(), `name="name" value="&lt;b&gt;Queue&lt;/b&gt; grows"`, `name="value" value="200"`)
	added.Set(alerts.FieldValue, "300")
	wantRedirect(t, boss.post(editPath, added), alertRulesPage.Path+"?notice=alert-rule-saved")
	wantRedirect(t, boss.post(switchRulePath, url.Values{paramRule: {"14"}}), alertRulesPage.Path+"?notice=alert-rule-off")
	wantStatus(t, boss.post(deleteRulePath, url.Values{paramRule: {"1"}}), http.StatusForbidden)
	wantRedirect(t, boss.post(deleteRulePath, url.Values{paramRule: {"14"}}), alertRulesPage.Path+"?notice=alert-rule-deleted")
	soFar = wantLoggedNext(t, panel, soFar, "changing rules",
		did("Add alert rule <b>Queue</b> grows", "Server", "boss"), did("Change alert rule <b>Queue</b> grows", "Server", "boss"),
		did("Switch off alert rule <b>Queue</b> grows", "Server", "boss"), did("Delete alert rule <b>Queue</b> grows", "Server", "boss"))

	// A rule with a fixed sentence keeps it; its form shows it with the switch.
	fixed := boss.get(alertRuleEditPath(8)).Body.String()
	wantAll(t, fixed, "A check fails 2 times in a row", `role="switch" id="field-on" name="on" checked`)
	wantNone(t, fixed, `name="watch"`)

	wantStatus(t, boss.post(heartbeatPath, url.Values{"heartbeat_address": {"http://hc.example.net/ping"}, "heartbeat_every": {"60"}}), statusRefusedForm)
	wantStatus(t, boss.post(heartbeatPath, url.Values{"heartbeat_address": {"https://hc.example.net/ping"}, "heartbeat_every": {"120"}}), statusRefusedForm)
	wantRedirect(t, boss.post(heartbeatPath, url.Values{"heartbeat_address": {"https://hc.example.net/ping"}, "heartbeat_every": {"300"}}),
		alertRulesPage.Path+"?notice=heartbeat-saved")
	wantLoggedNext(t, panel, soFar, "saving the heartbeat", did("Save the heartbeat", "Server", "boss"))
	wantAll(t, boss.get(alertRulesPage.Path).Body.String(), `name="heartbeat_address" value="https://hc.example.net/ping"`,
		`<option value="300" selected>5 minutes</option>`, "Not called yet.")
}

func TestASeededRuleRefusesAFieldItsFormLacks(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	// conditionSent are the fields of a rule's condition, which a rule with a fixed sentence keeps.
	conditionSent := url.Values{alerts.FieldName: {"Renamed"}, alerts.FieldWatch: {"memory"}, alerts.FieldComparison: {"above"},
		alerts.FieldValue: {"7"}, alerts.FieldMinutes: {"10"}}
	stored, err := panel.alerts.Rules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range stored {
		if !rule.IsSeeded() {
			continue
		}
		// offered is the rule's own form with another severity, which alone is saved.
		offered, lacked := typedOf(rule), url.Values{alerts.FieldOn: {"on"}}
		offered.Del(alerts.FieldOn)
		if rule.HasFixedSentence() {
			offered, lacked = typedOf(rule), conditionSent
			for name := range conditionSent {
				offered.Del(name)
			}
		}
		offered.Set(alerts.FieldSeverity, "critical")
		if rule.IsCritical() {
			offered.Set(alerts.FieldSeverity, "warning")
		}
		editPath := alertRuleEditPath(rule.Number)
		for name, values := range lacked {
			wantStatus(t, boss.post(editPath, with(offered, name, values[0])), http.StatusForbidden)
			if kept, err := panel.alerts.Numbered(context.Background(), rule.Number); err != nil || kept != rule {
				t.Fatalf("rule %s with %s: got %+v, %v; want it kept as %+v", rule.Name, name, kept, err, rule)
			}
		}
		wantRedirect(t, boss.post(editPath, offered), alertRulesPage.Path+"?notice=alert-rule-saved")
	}
}

func TestLastedIsWrittenShort(t *testing.T) {
	began := time.Date(2026, 12, 8, 3, 0, 0, 0, time.Local)
	tests := []struct {
		alert alerts.Alert
		want  string
	}{
		{alerts.Alert{Began: began}, "3 h 50 min so far"},
		{alerts.Alert{Began: began, Ended: began.Add(12 * time.Minute)}, "12 min"},
		{alerts.Alert{Began: began, Ended: began.Add(25 * time.Hour)}, "1 day"},
	}
	for _, test := range tests {
		if got := lastedText(test.alert, began.Add(3*time.Hour+50*time.Minute)); got != test.want {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
}

// Rule: the alert of a site check names the check beside the kind, as the drawing of 049 does.
func TestTheAlertOfASiteCheckNamesTheCheck(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post(siteChecksPath+"/add", checkFormFields("API answers", "https://api.shop.example.net/health")), siteChecksPath+"/1?notice=check-added")
	number := panel.openAlert("site_check_fails", "1", "API answers is down", 14)

	wantAll(t, boss.get(alerts.AlertPath(number)).Body.String(), "Critical  ·  site check API answers  ·  open since today")
}
