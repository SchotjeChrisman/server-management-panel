package web

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"serverpanel/internal/alerts"
	"serverpanel/internal/charts"
	"serverpanel/internal/checks"
	"serverpanel/internal/figures"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/notify"
	"serverpanel/internal/serverbackups"
	"serverpanel/internal/services"
)

var watchedNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.Local)

func TestOpenAlertsBannerNamesThreeCriticalFirst(t *testing.T) {
	if banner := openAlertsBanner(nil); banner != nil {
		t.Errorf("no open alert gave the banner %v", banner)
	}
	warning := alerts.Alert{Title: "Memory above 90%", Severity: monitorrules.SeverityWarning}
	critical := alerts.Alert{Title: "API answers is down", Severity: monitorrules.SeverityCritical}
	if banner := openAlertsBanner([]alerts.Alert{warning}); banner[0].Kind != Warning || banner[0].Title != "1 alert is open" {
		t.Errorf("warnings alone gave %+v", banner[0])
	}
	banner := openAlertsBanner([]alerts.Alert{critical, warning, warning, warning, warning})[0]
	want := Alert{Kind: Failure, Title: "5 alerts are open", Text: "API answers is down  ·  Memory above 90%  ·  Memory above 90% and 2 more",
		Link: Link{Name: "Show alerts", Path: alertsPage.Path}}
	if banner != want {
		t.Errorf("got %+v, want %+v", banner, want)
	}
}

// A line is as bad as the worse of its own concern and the open alerts of its kind; a read that
// fails leaves the alerts to decide.
func TestAWatchedLineTakesTheWorseOfItsAlertsAndItsOwnConcern(t *testing.T) {
	reading := func(sentence string, own concern, err error) func(context.Context) (string, concern, error) {
		return func(context.Context) (string, concern, error) { return sentence, own, err }
	}
	lines := []watchedLine{
		{page: Link{Name: "Quiet"}, read: reading("All is well.", concernNone, nil)},
		{page: Link{Name: "Own look"}, about: alerts.AboutMail, read: reading("Waits.", concernLook, nil)},
		{page: Link{Name: "Warned"}, about: alerts.AboutServer, read: reading("Busy.", concernNone, nil)},
		{page: Link{Name: "Critical"}, about: alerts.AboutDisk, read: reading("Full.", concernLook, nil)},
		{page: Link{Name: "Unread"}, about: alerts.AboutService, read: reading("", concernTrouble, errors.New("busy"))},
	}
	open := []alerts.Alert{
		{About: alerts.AboutServer, Severity: monitorrules.SeverityWarning}, {About: alerts.AboutDisk, Severity: monitorrules.SeverityWarning},
		{About: alerts.AboutDisk, Severity: monitorrules.SeverityCritical},
	}
	var got [][2]string
	for _, row := range everythingWatched(context.Background(), lines, open).Table.Rows {
		got = append(got, [2]string{string(row.Cells[1].Status), row.Cells[2].Text})
	}
	want := [][2]string{{"Fine", "All is well."}, {"Look at it", "Waits."}, {"Look at it", "Busy."}, {"Trouble", "Full."}, {"Fine", notReadSentence}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSiteChecksLineNamesTheLongestDown(t *testing.T) {
	down := func(name string, minutes int) checks.Check {
		check := checks.Check{Name: name}
		check.State.DownSince = watchedNow.Add(-time.Duration(minutes) * time.Minute)
		return check
	}
	paused := down("Paused", 600)
	paused.IsPaused = true
	all := []checks.Check{{Name: "Shop"}, down("API answers", 14), down("Old", 40), paused}
	if got, want := siteChecksSentence(all, watchedNow), "1 of 3 answer. Old has been down for 40 minutes."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if siteChecksConcern(all) != concernTrouble || siteChecksConcern([]checks.Check{{Name: "Shop"}, paused}) != concernNone {
		t.Error("a check down is trouble, a paused one is not")
	}
	if got := siteChecksSentence([]checks.Check{paused}, watchedNow); got != "No site is checked." {
		t.Errorf("only a paused check gave %q", got)
	}
}

func TestServicesLineIsTroubleWhileAWatchedUnitDoesNotRun(t *testing.T) {
	unit := func(name string, status services.Status) services.UnitUptime {
		return services.UnitUptime{Unit: services.Unit{Name: name, Status: status}}
	}
	stopped := unit("proftpd", services.Status("Stopped"))
	stopped.LastOutage = charts.Outage{Began: watchedNow.Add(-48 * time.Minute)}
	byHand := unit("dovecot", services.Status("Stopped"))
	byHand.IsStoppedByHand = true
	sentence, own := servicesLine([]services.UnitUptime{unit("nginx", services.Running), stopped, byHand})
	if want := "1 of 2 run. proftpd stopped at " + clockText(stopped.LastOutage.Began) + "."; sentence != want || own != concernTrouble {
		t.Errorf("got %q %v, want %q", sentence, own, want)
	}
	if sentence, own := servicesLine([]services.UnitUptime{unit("nginx", services.Running), byHand}); sentence != "1 of 1 run." || own != concernNone {
		t.Errorf("a unit stopped by hand gave %q %v", sentence, own)
	}
}

func TestBackupsLine(t *testing.T) {
	run := func(state serverbackups.RunState, isScheduled bool) serverbackups.Run {
		return serverbackups.Run{State: state, IsScheduled: isScheduled, Started: watchedNow.Add(-9 * time.Hour)}
	}
	tests := []struct {
		runs      []serverbackups.Run
		isPlanned bool
		want      string
		wantOwn   concern
	}{
		{nil, true, "No backup has run yet.", concernNone},
		{[]serverbackups.Run{run(serverbackups.RunRunning, false), run(serverbackups.RunComplete, true)}, true, "The backup of today 03:00 is complete.", concernNone},
		{[]serverbackups.Run{run(serverbackups.RunFailed, true)}, true, "The backup of today 03:00 failed.", concernTrouble},
		{[]serverbackups.Run{run(serverbackups.RunFailed, false)}, true, "The backup of today 03:00 failed.", concernNone},
		{[]serverbackups.Run{run(serverbackups.RunComplete, true)}, false, "The backup of today 03:00 is complete. No backup is planned.", concernLook},
	}
	for _, test := range tests {
		if got, own := backupsLine(test.runs, test.isPlanned, watchedNow); got != test.want || own != test.wantOwn {
			t.Errorf("got %q %v, want %q %v", got, own, test.want, test.wantOwn)
		}
	}
}

func TestBusiestAccountAndPoolAtItsLimit(t *testing.T) {
	days := map[string]figures.AccountDays{"alice": {ProcessorMilliseconds: 60_000}, "shopco": {ProcessorMilliseconds: 11_520_000}}
	if got, want := busiestAccountSentence(days), "shopco used the most processor time today: 3 h 12 min."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := busiestAccountSentence(map[string]figures.AccountDays{"alice": {}}); got != "No account used processor time today." {
		t.Errorf("no processor time gave %q", got)
	}
	empty := figures.History[figures.Figures]{}
	sitesToday := []figures.SiteDay{{Domain: "alice.example.org"}, {Domain: "shop.example.org", MinutesAtLimit: 38}}
	sentence, own := webServerLine(empty, sitesToday)
	if want := "Nothing was measured in the last minutes. PHP pool shop.example.org was at its limit for 38 minutes today."; sentence != want || own != concernLook {
		t.Errorf("got %q %v, want %q", sentence, own, want)
	}
	if _, own := webServerLine(empty, sitesToday[:1]); own != concernNone {
		t.Error("no pool at its limit asked for a look")
	}
}

// The Alert column of 046 links the alert each outage opened while it is not resolved.
func TestOutagesLeadToTheAlertTheyOpened(t *testing.T) {
	began := watchedNow.Add(-3 * time.Hour)
	outages := []checks.Outage{
		{Outage: charts.Outage{Began: watchedNow.Add(-10 * time.Minute)}},
		{Outage: charts.Outage{Began: began, Ended: began.Add(5 * time.Minute)}},
		{Outage: charts.Outage{Began: watchedNow.Add(-24 * time.Hour), Ended: watchedNow.Add(-23 * time.Hour)}},
	}
	opened := []alerts.Alert{
		{Number: 9, Began: watchedNow.Add(-9 * time.Minute)},
		{Number: 4, Began: began.Add(5*time.Minute + 30*time.Second), Ended: began.Add(20 * time.Minute)},
	}
	table := Table{Rows: []Row{{}, {}, {}}}
	addAlertColumn(&table, outages, opened)
	want := []Cell{{Text: alerts.StateOpen, Path: alerts.AlertPath(9)}, {Text: alerts.StateResolved}, {Text: noFigure}}
	for position, row := range table.Rows {
		if got := row.Cells[0]; !reflect.DeepEqual(got, want[position]) {
			t.Errorf("outage %d: got %+v, want %+v", position, got, want[position])
		}
	}
}

func TestHeartbeatLine(t *testing.T) {
	address := "https://hc.example.net/ping"
	tests := []struct {
		address string
		last    notify.HeartbeatCall
		want    string
	}{
		{"", notify.HeartbeatCall{}, "No address is stored, so nothing is called."},
		{address, notify.HeartbeatCall{}, "Not called yet."},
		{address, notify.HeartbeatCall{HasCalled: true, Moment: watchedNow.Add(-20 * time.Second), Status: 200}, "Last call 20 seconds ago, answered 200."},
		{address, notify.HeartbeatCall{HasCalled: true, Moment: watchedNow.Add(-20 * time.Second), Failure: "the name was not found"},
			"Last call 20 seconds ago: the name was not found."},
	}
	for _, test := range tests {
		if got := heartbeatLine(test.address, test.last, watchedNow); got != test.want {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
}
