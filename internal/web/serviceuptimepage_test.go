package web

import (
	"net/http"
	"testing"
	"time"

	"serverpanel/internal/charts"
)

func (panel *testPanel) putServiceOutage(unit string, began, ended time.Time) {
	panel.t.Helper()
	var endedSeconds any
	if !ended.IsZero() {
		endedSeconds = ended.Unix()
	}
	if _, err := panel.database.Exec("INSERT INTO service_outages (unit, began, ended) VALUES (?, ?, ?)", unit, began.Unix(), endedSeconds); err != nil {
		panel.t.Fatal(err)
	}
}

func (panel *testPanel) putServiceStart(unit string, moment time.Time) {
	panel.t.Helper()
	if _, err := panel.database.Exec("INSERT INTO service_starts (unit, moment) VALUES (?, ?)", unit, moment.Unix()); err != nil {
		panel.t.Fatal(err)
	}
}

// Rule: 052 as drawn, with the plan's differences: a row per service of System / services info
// under its name with its status, its 30 days as blocks with a label and a title each, the
// uptime, the starts by the panel in the 30 days, the last outage with how long it lasted or
// "still down", and "On", or "Off, stopped by hand" for a unit an admin stopped. Only admins see
// it.
func TestTheServiceUptimePage(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	today := clock.Now()
	noon := time.Date(today.Year(), today.Month(), today.Day()+1, 12, 0, 0, 0, time.Local)
	clock.advance(noon.Sub(today))
	panel := newPopulatedPanelAt(t, clock)
	threeDaysAgo := noon.AddDate(0, 0, -3).Add(-2 * time.Hour)

	panel.servicesRoot.setStopped("proftpd.service")
	panel.putServiceOutage("proftpd.service", noon.Add(-5*time.Minute), time.Time{})
	panel.putServiceStart("proftpd.service", noon.Add(-4*time.Minute))
	panel.putServiceStart("proftpd.service", noon.Add(-3*time.Minute))
	panel.putServiceStart("proftpd.service", noon.AddDate(0, 0, -31))
	panel.putServiceOutage("exim4.service", threeDaysAgo, threeDaysAgo.Add(2*time.Minute))
	panel.servicesRoot.setStopped("cron.service")
	if _, err := panel.database.Exec("INSERT INTO stopped_services (unit) VALUES ('cron.service')"); err != nil {
		t.Fatal(err)
	}

	page := panel.visitorAs("boss").get("/admin/monitoring/services")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	wantInOrder(t, html,
		`<a href="/admin/monitoring" class="pf-v6-c-breadcrumb__link">Monitoring</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Service uptime</h1>`,
		"The panel looks at every service each minute and starts one that stopped, at most 3 times an hour. "+
			"After that it leaves the service down and opens an alert.</p>",
		`scope="col">Service</th>`, `scope="col">Status</th>`, `scope="col">Last 30 days</th>`, `scope="col">Uptime</th>`,
		`scope="col">Restarts</th>`, `scope="col">Last outage</th>`, `scope="col">Restarted by panel</th>`,
		cellOf("Service", "apache2"), `aria-label="Last 30 days: no outage"`, cellOf("Uptime", "100%"), cellOf("Restarts", "0"),
		cellOf("Last outage", "-"), greenLabel("On"),
		cellOf("Service", "exim4"), `aria-label="Last 30 days: 1 day with an outage"`,
		`class="panel-day-block panel-day-block-yellow" title="`+threeDaysAgo.Format("2 January")+`: 2 minutes down"`,
		cellOf("Last outage", threeDaysAgo.Format("2 January")+" 10:00, 2 minutes"),
		cellOf("Service", "proftpd"), yellowLabel("Stopped"), `title="`+noon.Format("2 January")+`: 5 minutes down"></span></span></td>`,
		cellOf("Restarts", "2"), cellOf("Last outage", "Today 11:55, still down"), greenLabel("On"),
		cellOf("Service", "cron"), `<span class="pf-v6-c-label__text">Off, stopped by hand</span>`,
	)
	wantNone(t, html, cellOf("Service", "named"))
	wantStatus(t, panel.visitorAs("hostco").get("/admin/monitoring/services"), http.StatusForbidden)
	wantStatus(t, panel.visitorAs("alice").get("/admin/monitoring/services"), http.StatusForbidden)
}

// Rule: the uptime is cut, not rounded, to at most two decimals, so that a unit down for a moment
// never reads 100%.
func TestUptimeText(t *testing.T) {
	for _, example := range []struct {
		watched, down int64
		want          string
	}{
		{2592000, 0, "100%"},
		{2592000, 1, "99.99%"},
		{2592000, 12960, "99.5%"},
		{2592000, 259, "99.99%"},
		{2592000, 260, "99.98%"},
		{1000, 1000, "0%"},
	} {
		if got := uptimeText(charts.Uptime{SecondsWatched: example.watched, SecondsDown: example.down}); got != example.want {
			t.Errorf("down %d of %d seconds reads %q, want %q", example.down, example.watched, got, example.want)
		}
	}
}
