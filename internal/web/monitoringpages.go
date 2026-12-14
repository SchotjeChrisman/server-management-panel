package web

import (
	"bytes"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/charts"
	"serverpanel/internal/figures"
	"serverpanel/internal/monitorrules"
)

// This file holds the charts of Monitoring (040) and Resource history (041) of Admin level, and
// the history's CSV.

var (
	monitoringPage      = Link{Name: "Monitoring", Path: "/admin/monitoring"}
	resourceHistoryPage = Link{Name: "Resource history", Path: "/admin/monitoring/resources"}
)

const resourceHistoryCSVPath = "/admin/monitoring/resources.csv"

// MonitoringCharts is the data of the page "monitoring-charts": the choice of the period with a
// download beside it, the cards of the charts, the sections under them, and the confirm dialog of
// each row of theirs that can be stopped.
type MonitoringCharts struct {
	// Period and Download are shown only with Cards.
	Period Filter
	// Download leads to the period's figures as a file; no Path: none.
	Download Link
	Cards    []ChartCard
	Sections []ChartsSection
	Dialogs  []ConfirmDialog
}

// ChartsSection is a list under the charts: its heading, a line above its table, a line under a
// table that has rows, and the sentence that stands in the table's place when it has none. No
// Heading: none.
type ChartsSection struct {
	Heading string
	Line    string
	Table   Table
	Under   string
	Empty   string
}

// addMonitoringRoutes registers the pages of Monitoring.
//
//	GET /admin/monitoring                  040, ?period=
//	GET /admin/monitoring/resources        041, ?period=
//	GET /admin/monitoring/resources.csv    041's Download as CSV, ?period=
func (site *site) addMonitoringRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+monitoringPage.Path, site.at(accounts.LevelAdmin, site.showMonitoring))
	mux.Handle("GET "+resourceHistoryPage.Path, site.at(accounts.LevelAdmin, site.showResourceHistory))
	mux.Handle("GET "+resourceHistoryCSVPath, site.at(accounts.LevelAdmin, site.downloadResourceHistory))
}

func (site *site) showMonitoring(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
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
	open, err := site.alerts.Open(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "monitoring-charts", Page{
		Title:       monitoringPage.Name,
		Description: "The state of everything the panel watches. Each line opens its own page.",
		Breadcrumb:  []Link{AdminLevel},
		Notes:       openAlertsBanner(open),
		Content: MonitoringCharts{
			Period:   periodChoice(monitoringPage.Path, period),
			Cards:    []ChartCard{cardOf(processorChart, history), cardOf(memoryShareChart, history), cardOf(trafficChart, history)},
			Sections: []ChartsSection{everythingWatched(r.Context(), site.watchedLines(history), open)},
		},
	})
}

func (site *site) showResourceHistory(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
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
	var cards []ChartCard
	for _, chart := range resourceHistoryCharts(site.figures.Processors()) {
		cards = append(cards, cardOf(chart, history))
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "monitoring-charts", Page{
		Title:       resourceHistoryPage.Name,
		Description: "Measured every minute. Kept per minute for 7 days, per hour for 400 days.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Content: MonitoringCharts{
			Period:   periodChoice(resourceHistoryPage.Path, period),
			Download: Link{Name: "Download as CSV", Path: periodAddress(resourceHistoryCSVPath, period)},
			Cards:    cards,
		},
	})
}

// resourceHistoryCharts are the nine charts of 041; the load's peak names the processors it is
// measured against.
func resourceHistoryCharts(processors int) []chartOf[figures.Figures] {
	return []chartOf[figures.Figures]{
		processorChart,
		{title: "Load", valueOf: figures.Figures.LoadAverage, floor: loadFloor, write: loadText, afterPeak: ", on " + processorsText(processors)},
		{title: "Memory", valueOf: figures.Figures.MemoryUsedBytes, floor: megabyteFloor, write: bytesText,
			nowOf: sizeOfTotal(figures.Figures.MemoryUsedBytes, figures.Figures.MemoryTotalBytes)},
		{title: "Swap", valueOf: figures.Figures.SwapUsedBytes, floor: megabyteFloor, write: bytesText,
			nowOf: sizeOfTotal(figures.Figures.SwapUsedBytes, figures.Figures.SwapTotalBytes)},
		{title: "Waiting for the disk", valueOf: figures.Figures.DiskWaitPercent, floor: shareFloor, write: percentText},
		{title: "Disk reads", valueOf: figures.Figures.DiskReadBytesPerSecond, floor: megabyteFloor, write: megabytesPerSecondText},
		{title: "Disk writes", valueOf: figures.Figures.DiskWrittenBytesPerSecond, floor: megabyteFloor, write: megabytesPerSecondText},
		{title: "Network received", valueOf: figures.Figures.NetworkReceivedBytesPerSecond, floor: megabitFloor, write: megabitsPerSecondText},
		{title: "Network sent", valueOf: figures.Figures.NetworkSentBytesPerSecond, floor: megabitFloor, write: megabitsPerSecondText},
	}
}

// downloadResourceHistory answers the period's points as CSV, one line per point.
func (site *site) downloadResourceHistory(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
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
	var file bytes.Buffer
	if err := charts.WriteResourceHistory(&file, resourceHistoryRows(history)); err != nil {
		fail(w, err)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "text/csv; charset=utf-8")
	header.Set("Content-Disposition", `attachment; filename="`+resourceHistoryFileName(period)+`"`)
	w.Write(file.Bytes())
}

// resourceHistoryFileName is the name the CSV of a period is saved under; the period's name is
// one word of a fixed list.
func resourceHistoryFileName(period monitorrules.Period) string {
	return "resource-history-" + period.Name + ".csv"
}

// resourceHistoryRows are the points of the period with the values of the CSV's columns.
func resourceHistoryRows(history figures.History[figures.Figures]) []charts.ResourceHistoryRow {
	processor, load := history.Points(figures.Figures.ProcessorPercent), history.Points(figures.Figures.LoadAverage)
	memoryUsed, memoryTotal := history.Points(figures.Figures.MemoryUsedBytes), history.Points(figures.Figures.MemoryTotalBytes)
	swapUsed, swapTotal := history.Points(figures.Figures.SwapUsedBytes), history.Points(figures.Figures.SwapTotalBytes)
	diskWait := history.Points(figures.Figures.DiskWaitPercent)
	diskRead, diskWritten := history.Points(figures.Figures.DiskReadBytesPerSecond), history.Points(figures.Figures.DiskWrittenBytesPerSecond)
	received, sent := history.Points(figures.Figures.NetworkReceivedBytesPerSecond), history.Points(figures.Figures.NetworkSentBytesPerSecond)
	rows := make([]charts.ResourceHistoryRow, len(processor))
	for place := range rows {
		rows[place] = charts.ResourceHistoryRow{
			Moment:                        processor[place].Moment,
			ProcessorPercent:              processor[place].Value,
			Load:                          load[place].Value,
			MemoryUsedBytes:               memoryUsed[place].Value,
			MemoryTotalBytes:              memoryTotal[place].Value,
			SwapUsedBytes:                 swapUsed[place].Value,
			SwapTotalBytes:                swapTotal[place].Value,
			DiskWaitPercent:               diskWait[place].Value,
			DiskReadBytesPerSecond:        diskRead[place].Value,
			DiskWrittenBytesPerSecond:     diskWritten[place].Value,
			NetworkReceivedBytesPerSecond: received[place].Value,
			NetworkSentBytesPerSecond:     sent[place].Value,
		}
	}
	return rows
}
