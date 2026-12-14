package web

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// putServerMinute stores the row of a look, as the monitoring's look writes it: each column
// with its figure in the stored unit.
func (panel *testPanel) putServerMinute(moment time.Time, figures map[string]int64) {
	panel.t.Helper()
	columns, values := []string{"moment"}, []any{moment.Unix()}
	for column, figure := range figures {
		columns = append(columns, column)
		values = append(values, figure)
	}
	statement := "INSERT INTO server_minutes (" + strings.Join(columns, ", ") + ") VALUES (?" + strings.Repeat(", ?", len(columns)-1) + ")"
	if _, err := panel.database.Exec(statement, values...); err != nil {
		panel.t.Fatal(err)
	}
}

// monitoredPanel is a populated panel with two looks of the last 24 hours: the peak half an hour
// before the last look, and the last look a minute before the clock's moment.
func monitoredPanel(t *testing.T) (panel *testPanel, peak time.Time) {
	t.Helper()
	clock := newTestClock()
	panel = newPopulatedPanelAt(t, clock)
	last := clock.Now().Truncate(time.Minute).Add(-time.Minute)
	peak = last.Add(-30 * time.Minute)
	panel.putServerMinute(peak, map[string]int64{
		"processor": 4100, "disk_wait": 1800, "load": 164, "memory_used": 3*gigabyte + 530*megabyte, "memory_total": 8 * gigabyte,
		"swap_used": 40 * megabyte, "swap_total": 2 * gigabyte, "disk_read": 38 * 60 * megabyte, "disk_written": 52 * 60 * megabyte,
		"network_received": 3100000 / 8 * 60, "network_sent": 22000000 / 8 * 60, "requests": 31 * 60,
	})
	panel.putServerMinute(last, map[string]int64{
		"processor": 3100, "disk_wait": 100, "load": 131, "memory_used": 3*gigabyte + 128*megabyte, "memory_total": 8 * gigabyte,
		"swap_used": 0, "swap_total": 2 * gigabyte, "disk_read": 72 * megabyte, "disk_written": 48 * megabyte,
		"network_received": 400000 / 8 * 60, "network_sent": 5200000 / 8 * 60, "requests": 18 * 60,
	})
	return panel, peak
}

// chartCardOf is the start of a card of a chart: its title and the figure of now.
func chartCardOf(title, now string) string {
	return `<h2 class="pf-v6-c-card__title-text">` + title + `</h2>
  </div>
  <div class="pf-v6-c-card__body">
    <p class="panel-chart-figure">` + now + `</p>`
}

// Resource history as drawn on 041, with the description the plan gives: nine cards, each with
// the figure of the last look, the chart of the period from zero with its top value, and the
// peak with its moment; the choice of the period and the CSV beside it.
func TestResourceHistory(t *testing.T) {
	t.Parallel()
	panel, peak := monitoredPanel(t)
	at := peak.In(time.Local).Format("15:04")
	page := panel.visitorAs("boss").get("/admin/monitoring/resources")
	wantStatus(t, page, http.StatusOK)
	wantInOrder(t, page.Body.String(),
		`<a href="/admin" class="pf-v6-c-breadcrumb__link">Admin level</a>`,
		`<a href="/admin/monitoring" class="pf-v6-c-breadcrumb__link">Monitoring</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Resource history</h1>`,
		"Measured every minute. Kept per minute for 7 days, per hour for 400 days.</p>",
		`<span class="pf-v6-c-menu-toggle__text">Last 24 hours</span>`,
		`href="/admin/monitoring/resources?period=hour"`, "Last hour",
		`href="/admin/monitoring/resources?period=day" aria-current="true"`, "Last 24 hours",
		`href="/admin/monitoring/resources?period=week"`, "Last 7 days",
		`href="/admin/monitoring/resources?period=month"`, "Last 30 days",
		`href="/admin/monitoring/resources?period=year"`, "Last 13 months",
		`<a class="pf-v6-c-button pf-m-secondary" href="/admin/monitoring/resources.csv?period=day">`, "Download as CSV",
		chartCardOf("Processor", "31%"),
		`<span class="panel-chart-top" aria-hidden="true">41%</span>`,
		`<svg viewBox="0 0 600 120" preserveAspectRatio="none" role="img" aria-label="Processor, last 24 hours: now 31%, highest 41% at `+at+`">`,
		`<line x1="0" y1="120" x2="600" y2="120"/>`, `<polyline points="`, `</svg>`,
		`<p class="panel-chart-peak">Peak 41% at `+at+`</p>`,
		chartCardOf("Load", "1.31"), `>1.64</span>`, "Peak 1.64 at "+at+", on 4 cores",
		chartCardOf("Memory", "3.1 GB of 8 GB"), "Peak 3.5 GB at "+at,
		chartCardOf("Swap", "0 MB of 2 GB"), "Peak 40 MB at "+at,
		chartCardOf("Waiting for the disk", "1%"), "Peak 18% at "+at,
		chartCardOf("Disk reads", "1.2 MB/s"), "Peak 38 MB/s at "+at,
		chartCardOf("Disk writes", "0.8 MB/s"), "Peak 52 MB/s at "+at,
		chartCardOf("Network received", "0.4 Mbit/s"), "Peak 3.1 Mbit/s at "+at,
		chartCardOf("Network sent", "5.2 Mbit/s"), "Peak 22 Mbit/s at "+at,
	)
	wantNone(t, page.Body.String(), "Nothing was measured in this period.", "style=")
}

// Monitoring as drawn on 040, its charts alone so far: Processor, Memory as a share and Traffic
// in requests a second.
func TestMonitoringCharts(t *testing.T) {
	t.Parallel()
	panel, peak := monitoredPanel(t)
	at := peak.In(time.Local).Format("15:04")
	page := panel.visitorAs("boss").get("/admin/monitoring?period=hour")
	wantStatus(t, page, http.StatusOK)
	wantInOrder(t, page.Body.String(),
		`<a href="/admin" class="pf-v6-c-breadcrumb__link">Admin level</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Monitoring</h1>`,
		"The state of everything the panel watches. Each line opens its own page.</p>",
		`<span class="pf-v6-c-menu-toggle__text">Last hour</span>`,
		`href="/admin/monitoring?period=hour" aria-current="true"`,
		chartCardOf("Processor", "31%"), "Peak 41% at "+at,
		chartCardOf("Memory", "39%"), "Peak 44% at "+at,
		chartCardOf("Traffic", "18 requests/s"), "Peak 31 requests/s at "+at,
	)
	wantNone(t, page.Body.String(), "Download as CSV")
}

// Rule: a period without any row shows "Nothing was measured in this period." in place of each
// chart, and a card without a figure of now a dash.
func TestChartsOfAPeriodWithoutRows(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	page := panel.visitorAs("boss").get("/admin/monitoring/resources?period=year")
	wantStatus(t, page, http.StatusOK)
	html := page.Body.String()
	if got := strings.Count(html, "Nothing was measured in this period."); got != 9 {
		t.Errorf("%d cards say nothing was measured, want 9", got)
	}
	wantInOrder(t, html, `<span class="pf-v6-c-menu-toggle__text">Last 13 months</span>`, chartCardOf("Processor", "-"), chartCardOf("Network sent", "-"))
	wantNone(t, html, "<polyline", "Peak ")
}

// Rule: a longer period reads the hour rows, and its peak is the highest of an hour row with the
// hour's date.
func TestChartsOfAWeekReadTheHourRows(t *testing.T) {
	t.Parallel()
	clock := newTestClock()
	panel := newPopulatedPanelAt(t, clock)
	hour := clock.Now().Truncate(time.Hour).Add(-3 * time.Hour)
	const statement = "INSERT INTO server_hours (moment, processor_average, processor_highest) VALUES (?, 2000, 7700)"
	if _, err := panel.database.Exec(statement, hour.Unix()); err != nil {
		t.Fatal(err)
	}
	page := panel.visitorAs("boss").get("/admin/monitoring?period=week")
	wantStatus(t, page, http.StatusOK)
	wantInOrder(t, page.Body.String(), chartCardOf("Processor", "-"), "Peak 77% at "+momentText(hour)+"</p>",
		chartCardOf("Memory", "-"), "Nothing was measured in this period.")
}

// Rule: period is one word of the list; any other value, an empty one or two are 404.
func TestPeriodOutsideItsList(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	for _, path := range []string{"/admin/monitoring", "/admin/monitoring/resources", "/admin/monitoring/resources.csv", "/admin/monitoring/web-server", "/admin/monitoring/database-server"} {
		for _, query := range []string{"?period=decade", "?period=", "?period=Day", "?period=day&period=week"} {
			wantStatus(t, boss.get(path+query), http.StatusNotFound)
		}
		wantStatus(t, boss.get(path+"?period=month"), http.StatusOK)
	}
}

// Rule: the CSV is text/csv with the period in its file name: 12 fixed column names, then one line
// per point of the period with the moment as RFC 3339, an empty field for a gap.
func TestResourceHistoryCSV(t *testing.T) {
	t.Parallel()
	panel, peak := monitoredPanel(t)
	answer := panel.visitorAs("boss").get("/admin/monitoring/resources.csv?period=hour")
	wantStatus(t, answer, http.StatusOK)
	if got := answer.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Errorf("Content-Type %q", got)
	}
	if got := answer.Header().Get("Content-Disposition"); got != `attachment; filename="resource-history-hour.csv"` {
		t.Errorf("Content-Disposition %q", got)
	}
	lines := strings.Split(strings.TrimSuffix(answer.Body.String(), "\n"), "\n")
	if len(lines) != 61 {
		t.Fatalf("%d lines, want the column names and 60 points", len(lines))
	}
	if lines[0] != "moment,processor_percent,load,memory_used_bytes,memory_total_bytes,swap_used_bytes,swap_total_bytes,"+
		"disk_wait_percent,disk_read_bytes_per_second,disk_written_bytes_per_second,network_received_bytes_per_second,network_sent_bytes_per_second" {
		t.Errorf("the column names are %q", lines[0])
	}
	peakLine := peak.In(time.Local).Format(time.RFC3339) + ",41,1.64,3776970752,8589934592,41943040,2147483648,18,39845888,54525952,387500,2750000"
	gapLine := ",,,,,,,,,,,"
	var peakLines, gaps int
	for _, line := range lines[1:] {
		switch {
		case line == peakLine:
			peakLines++
		case strings.HasSuffix(line, gapLine):
			gaps++
		}
	}
	if peakLines != 1 || gaps != 58 {
		t.Errorf("the CSV has %d lines of the peak and %d gaps, want 1 and 58:\n%s", peakLines, gaps, answer.Body.String())
	}
}
