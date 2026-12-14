package web

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/charts"
	"serverpanel/internal/services"
)

// This file holds Service uptime of Admin level (052): every service of System / services info
// with its state, its last 30 days, how much of them it ran, how often the panel started it, its
// last outage, and whether the panel starts it when it stops.

var serviceUptimePage = Link{Name: "Service uptime", Path: "/admin/monitoring/services"}

// addServiceUptimeRoutes registers Service uptime.
//
//	GET /admin/monitoring/services   052
func (site *site) addServiceUptimeRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+serviceUptimePage.Path, site.at(accounts.LevelAdmin, site.showServiceUptime))
}

func (site *site) showServiceUptime(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	uptimes, err := site.services.Uptimes(r.Context(), site.settings.Current().MonitoringSince())
	if err != nil {
		fail(w, err)
		return
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "monitoring-charts", Page{
		Title: serviceUptimePage.Name,
		Description: "The panel looks at every service each minute and starts one that stopped, at most 3 times an hour. " +
			"After that it leaves the service down and opens an alert.",
		Breadcrumb: []Link{AdminLevel, monitoringPage},
		Content: MonitoringCharts{Sections: []ChartsSection{
			{Table: serviceUptimeTable(uptimes, site.now()), Empty: "None of the services the panel looks after is installed."},
		}},
	})
}

func serviceUptimeTable(uptimes []services.UnitUptime, now time.Time) Table {
	table := Table{Label: "Services", Columns: []Column{
		{Title: "Service"}, {Title: "Status"}, {Title: "Last " + strconv.Itoa(charts.DaysShown) + " days"}, {Title: "Uptime"},
		{Title: "Restarts"}, {Title: "Last outage"}, {Title: "Restarted by panel"},
	}}
	for _, uptime := range uptimes {
		restartedByPanel := On
		if uptime.IsStoppedByHand {
			restartedByPanel = OffStoppedByHand
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: uptime.Unit.Name}, {Status: Status(uptime.Unit.Status)}, {Days: charts.BlocksOfDays(uptime.Days)},
			{Text: uptimeText(uptime.Uptime)}, {Text: strconv.Itoa(uptime.Starts)}, {Text: lastOutageText(uptime.LastOutage, now)},
			{Status: restartedByPanel},
		}})
	}
	return table
}

// uptimeText is the share of the watched time a unit or a check was up, cut rather than rounded
// to two decimals, so that one that was down at all never reads 100%.
func uptimeText(uptime charts.Uptime) string {
	if uptime.SecondsDown == 0 {
		return "100%"
	}
	hundredths := (uptime.SecondsWatched - uptime.SecondsDown) * 10000 / uptime.SecondsWatched
	whole, rest := hundredths/100, hundredths%100
	switch {
	case rest == 0:
		return fmt.Sprintf("%d%%", whole)
	case rest%10 == 0:
		return fmt.Sprintf("%d.%d%%", whole, rest/10)
	}
	return fmt.Sprintf("%d.%02d%%", whole, rest)
}

// lastOutageText is when the last outage began, with how long it lasted or that it lasts.
func lastOutageText(outage services.Outage, now time.Time) string {
	if outage.Began.IsZero() {
		return noFigure
	}
	began := takenText(outage.Began, now)
	if outage.IsOpen() {
		return began + ", still down"
	}
	return began + ", " + carerules.DurationText(outage.Ended.Sub(outage.Began))
}
