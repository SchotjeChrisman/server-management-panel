package web

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/alerts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/checks"
	"serverpanel/internal/figures"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/osupdates"
	"serverpanel/internal/serverbackups"
	"serverpanel/internal/services"
	"serverpanel/internal/usage"
)

// This file holds what Monitoring (040) says under its charts: the banner of the open alerts and
// the lines of "Everything watched".

// concern is how much a watched line asks for attention, the least first.
type concern int

const (
	concernNone concern = iota
	concernLook
	concernTrouble
)

// The states of a watched line.
const (
	statusFine     Status = "Fine"
	statusLookAtIt Status = "Look at it"
	statusTrouble  Status = "Trouble"
)

var concernStatuses = map[concern]Status{concernNone: statusFine, concernLook: statusLookAtIt, concernTrouble: statusTrouble}

// The figures from which a watched line asks for a look of its own.
const (
	fullFileSystemPercent = 90
	busyConnectionPercent = 90
	longWaitMinutes       = 60
)

// notReadSentence stands in a line whose figures could not be read; its alerts still decide its
// state.
const notReadSentence = "Not read just now."

// watchedLine is one line of "Everything watched": the page it leads to, the kind of alert that
// is about it (empty: no rule's alerts are), and how it reads its sentence and its own concern.
type watchedLine struct {
	page  Link
	about string
	read  func(ctx context.Context) (string, concern, error)
}

// openAlertsBanner names up to three open alerts, critical ones first; none open: no banner.
func openAlertsBanner(open []alerts.Alert) []Alert {
	if len(open) == 0 {
		return nil
	}
	const named = 3
	var titles []string
	for _, alert := range open[:min(named, len(open))] {
		titles = append(titles, alert.Title)
	}
	text := strings.Join(titles, "  ·  ")
	if len(open) > named {
		text += " and " + strconv.Itoa(len(open)-named) + " more"
	}
	kind := Warning
	if open[0].IsCritical() {
		kind = Failure
	}
	return []Alert{{Kind: kind, Title: openAlertsText(len(open)), Text: text, Link: Link{Name: "Show alerts", Path: alertsPage.Path}}}
}

// everythingWatched is the section of the watched lines, each "Trouble", "Look at it" or "Fine"
// by the open alerts of its kind and its own concern.
func everythingWatched(ctx context.Context, lines []watchedLine, open []alerts.Alert) ChartsSection {
	alertConcern := map[string]concern{}
	for _, alert := range open {
		found := concernLook
		if alert.IsCritical() {
			found = concernTrouble
		}
		alertConcern[alert.About] = max(alertConcern[alert.About], found)
	}
	table := Table{Label: "Everything watched", Columns: []Column{{Title: "Watched"}, {Title: "State"}, {Title: "Now"}}}
	for _, line := range lines {
		sentence, own, err := line.read(ctx)
		if err != nil {
			log.Printf("Monitoring shows the line %s without its figures: %v", line.page.Name, err)
			sentence, own = notReadSentence, concernNone
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: line.page.Name, Path: line.page.Path}, {Status: concernStatuses[max(own, alertConcern[line.about])]}, {Text: sentence},
		}})
	}
	return ChartsSection{Heading: "Everything watched", Table: table}
}

// watchedLines are the lines in the drawn order.
func (site *site) watchedLines(history figures.History[figures.Figures]) []watchedLine {
	now := site.now()
	return []watchedLine{
		{page: siteChecksPage, about: alerts.AboutSiteCheck, read: func(ctx context.Context) (string, concern, error) {
			all, err := site.checks.All(ctx)
			return siteChecksSentence(all, now), siteChecksConcern(all), err
		}},
		{page: serviceUptimePage, about: alerts.AboutService, read: func(ctx context.Context) (string, concern, error) {
			uptimes, err := site.services.Uptimes(ctx, site.settings.Current().MonitoringSince())
			sentence, own := servicesLine(uptimes)
			return sentence, own, err
		}},
		{page: certificatesPage, about: alerts.AboutCertificate, read: func(ctx context.Context) (string, concern, error) {
			listed, err := site.certificates.List(ctx)
			sentence, own := certificatesLine(listed, now)
			return sentence, own, err
		}},
		{page: diskUsagePage, about: alerts.AboutDisk, read: site.diskUsageLine},
		{page: processesPage, read: func(ctx context.Context) (string, concern, error) { return site.processesLine(ctx, now) }},
		{page: resourceHistoryPage, about: alerts.AboutServer, read: func(context.Context) (string, concern, error) {
			return resourcesSentence(history, site.figures.Processors()), concernNone, nil
		}},
		{page: usageByAccountPage, read: func(ctx context.Context) (string, concern, error) {
			days, err := site.figures.AccountDays(ctx, now, now)
			return busiestAccountSentence(days), concernNone, err
		}},
		{page: webServerPage, read: func(ctx context.Context) (string, concern, error) {
			sitesToday, err := site.figures.SitesOfDay(ctx, now)
			sentence, own := webServerLine(history, sitesToday)
			return sentence, own, err
		}},
		{page: databaseServerPage, read: site.databaseServerLine},
		{page: mailQueuePage, about: alerts.AboutMail, read: site.mailQueueLine},
		{page: signInAttemptsPage, about: alerts.AboutSignIns, read: func(ctx context.Context) (string, concern, error) {
			attempts, err := site.firewall.SignInAttempts(ctx)
			return strconv.Itoa(attempts.FailedToday) + " failed today, " + countOf(attempts.BlockedNow, "address", "addresses") + " blocked.", concernNone, err
		}},
		{page: backupsPage, about: alerts.AboutBackup, read: func(ctx context.Context) (string, concern, error) {
			runs, err := site.serverBackups.Runs(ctx)
			sentence, own := backupsLine(runs, site.serverBackups.ScheduleNow().IsOn, now)
			return sentence, own, err
		}},
		{page: updatesPage, about: alerts.AboutUpdates, read: site.updatesLine},
	}
}

// siteChecksSentence is "3 of 4 answer. API answers has been down for 14 minutes.", naming the
// check down the longest; paused checks are not counted.
func siteChecksSentence(all []checks.Check, now time.Time) string {
	var asked, answering int
	var longestDown checks.Check
	for _, check := range all {
		if check.IsPaused {
			continue
		}
		asked++
		if !check.IsDown() {
			answering++
		} else if longestDown.Name == "" || check.State.DownSince.Before(longestDown.State.DownSince) {
			longestDown = check
		}
	}
	if asked == 0 {
		return "No site is checked."
	}
	sentence := strconv.Itoa(answering) + " of " + strconv.Itoa(asked) + " answer."
	if longestDown.Name != "" {
		sentence += " " + longestDown.Name + " has been down for " + carerules.UptimeText(now.Sub(longestDown.State.DownSince)) + "."
	}
	return sentence
}

// siteChecksConcern is trouble while a check is down, a user's included.
func siteChecksConcern(all []checks.Check) concern {
	for _, check := range all {
		if !check.IsPaused && check.IsDown() {
			return concernTrouble
		}
	}
	return concernNone
}

// servicesLine is "8 of 9 run. proftpd stopped at 09:12.", trouble while a watched unit does not
// run. A unit stopped by hand is not watched.
func servicesLine(uptimes []services.UnitUptime) (string, concern) {
	var watched, running int
	var stopped services.UnitUptime
	for _, uptime := range uptimes {
		if uptime.IsStoppedByHand {
			continue
		}
		watched++
		if uptime.Unit.Status == services.Running {
			running++
		} else if stopped.Unit.Name == "" {
			stopped = uptime
		}
	}
	if watched == 0 {
		return "None of the services the panel looks after is installed.", concernNone
	}
	sentence := strconv.Itoa(running) + " of " + strconv.Itoa(watched) + " run."
	if stopped.Unit.Name == "" {
		return sentence, concernNone
	}
	if outage := stopped.LastOutage; !outage.Began.IsZero() && outage.Ended.IsZero() {
		return sentence + " " + stopped.Unit.Name + " stopped at " + clockText(outage.Began) + ".", concernTrouble
	}
	return sentence + " " + stopped.Unit.Name + " does not run.", concernTrouble
}

func (site *site) diskUsageLine(ctx context.Context) (string, concern, error) {
	fileSystems, err := site.usage.FileSystems(ctx)
	if err != nil {
		return "", concernNone, err
	}
	growths, err := site.figures.GrowthPerDay(ctx)
	if err != nil {
		return "", concernNone, err
	}
	disks, err := site.figures.DiskHealth(ctx)
	if err != nil {
		return "", concernNone, err
	}
	own := concernNone
	for _, disk := range disks {
		if !disk.IsGood {
			own = concernTrouble
		}
	}
	var used, usable uint64
	soonestDays, soonest := int64(-1), ""
	for _, fileSystem := range fileSystems {
		used, usable = used+fileSystem.UsedBytes, usable+fileSystem.UsedBytes+fileSystem.AvailableBytes
		if usage.UsePercent(fileSystem) >= fullFileSystemPercent {
			own = concernTrouble
		}
		growth := growths[fileSystem.MountPoint]
		if growth <= 0 {
			continue
		}
		days := int64(fileSystem.AvailableBytes) / growth
		if soonestDays < 0 || days < soonestDays {
			soonestDays, soonest = days, fileSystem.MountPoint
		}
	}
	if usable == 0 {
		return "No file system on a disk was read.", own, nil
	}
	sentence := strconv.FormatUint(used*100/usable, 10) + "% in use."
	if soonest != "" {
		sentence += " " + soonest + " is full in about " + daysText(int(soonestDays)) + " at the pace it grows."
		if soonestDays < monitorrules.FullSoonDays {
			own = max(own, concernLook)
		}
	}
	return sentence, own, nil
}

// processesLine is "187 run. One process of shopco has used a whole core for 3 hours.", asking
// for a look while a process is busy.
func (site *site) processesLine(ctx context.Context, now time.Time) (string, concern, error) {
	shown, err := site.processes.Shown(ctx)
	if err != nil {
		return "", concernNone, err
	}
	events, err := site.figures.EventsBetween(ctx, now, now)
	if err != nil {
		return "", concernNone, err
	}
	sentence := strconv.Itoa(shown.Counted) + " run."
	for _, event := range events {
		if event.Kind == figures.EventBusyProcess && event.Ended.IsZero() {
			return sentence + " One process of " + event.Subject + " has used a whole core for " + carerules.UptimeText(now.Sub(event.Began)) + ".", concernLook, nil
		}
	}
	return sentence, concernNone, nil
}

// resourcesSentence is "Load 1.31 on 4 cores, memory 39%, no swap in use."
func resourcesSentence(history figures.History[figures.Figures], processors int) string {
	load, memory, swap := history.Now(figures.Figures.LoadAverage), history.Now(figures.Figures.MemoryPercent), history.Now(figures.Figures.SwapUsedBytes)
	if !load.IsMeasured || !memory.IsMeasured {
		return "Nothing was measured in the last minutes."
	}
	sentence := "Load " + loadText(load.Number) + " on " + processorsText(processors) + ", memory " + percentText(memory.Number)
	if !swap.IsMeasured || swap.Number == 0 {
		return sentence + ", no swap in use."
	}
	return sentence + ", swap " + bytesText(swap.Number) + "."
}

// busiestAccountSentence is "shopco used the most processor time today: 3 h 12 min."
func busiestAccountSentence(days map[string]figures.AccountDays) string {
	busiest, most := "", int64(0)
	for username, day := range days {
		if day.ProcessorMilliseconds > most || (day.ProcessorMilliseconds == most && most > 0 && username < busiest) {
			busiest, most = username, day.ProcessorMilliseconds
		}
	}
	if busiest == "" {
		return "No account used processor time today."
	}
	return busiest + " used the most processor time today: " + processorTimeText(most) + "."
}

// webServerLine is "18 requests a second. PHP pool shop.example.org was at its limit for 38
// minutes today.", asking for a look when a pool was at its limit today.
func webServerLine(history figures.History[figures.Figures], sitesToday []figures.SiteDay) (string, concern) {
	sentence := "Nothing was measured in the last minutes."
	if requests := history.Now(figures.Figures.RequestsPerSecond); requests.IsMeasured {
		sentence = oneDecimal(requests.Number) + " requests a second."
	}
	var atLimit figures.SiteDay
	for _, siteDay := range sitesToday {
		if siteDay.MinutesAtLimit > atLimit.MinutesAtLimit {
			atLimit = siteDay
		}
	}
	if atLimit.MinutesAtLimit == 0 {
		return sentence, concernNone
	}
	return sentence + " PHP pool " + atLimit.Domain + " was at its limit for " +
		countOf(int(atLimit.MinutesAtLimit), "minute", "minutes") + " today.", concernLook
}

// databaseServerLine is "14 of 151 connections, 2 slow queries this hour.", asking for a look at
// 90% of the connections allowed.
func (site *site) databaseServerLine(ctx context.Context) (string, concern, error) {
	server, err := site.databases.ServerStatus(ctx)
	if err != nil {
		return "", concernNone, err
	}
	if !server.IsInstalled {
		return "The database server is not installed.", concernNone, nil
	}
	slow, err := site.figures.SlowQueriesInLastHour(ctx)
	if err != nil {
		return "", concernNone, err
	}
	own := concernNone
	if server.MaxConnections > 0 && server.ThreadsConnected*100 >= server.MaxConnections*busyConnectionPercent {
		own = concernLook
	}
	sentence := strconv.FormatInt(server.ThreadsConnected, 10) + " of " + strconv.FormatInt(server.MaxConnections, 10) + " connections, " +
		countOf(int(slow.Int64), "slow query", "slow queries") + " this hour."
	return sentence, own, nil
}

// mailQueueLine is "38 messages wait, none longer than an hour.", asking for a look when one has
// waited longer.
func (site *site) mailQueueLine(ctx context.Context) (string, concern, error) {
	queue, err := site.mailQueue.Queue(ctx)
	if err != nil {
		return "", concernNone, err
	}
	if !queue.IsInstalled {
		return "The mail server is not installed.", concernNone, nil
	}
	if queue.Waiting == 0 {
		return "No message waits.", concernNone, nil
	}
	oldestMinutes := int64(0)
	for _, message := range queue.Messages {
		oldestMinutes = max(oldestMinutes, message.AgeMinutes)
	}
	waiting := countOf(queue.Waiting, "message waits", "messages wait")
	if oldestMinutes <= longWaitMinutes {
		return waiting + ", none longer than an hour.", concernNone, nil
	}
	return waiting + ", the oldest for " + carerules.UptimeText(time.Duration(oldestMinutes)*time.Minute) + ".", concernLook, nil
}

// backupsLine says how the newest run that ended went; trouble when the last scheduled one failed,
// a look when no run is planned.
func backupsLine(runs []serverbackups.Run, isPlanned bool, now time.Time) (string, concern) {
	sentence, own := "No backup has run yet.", concernNone
	for _, run := range runs {
		if run.State == serverbackups.RunRunning {
			continue
		}
		sentence = "The backup of " + lowerFirstLetter(takenText(run.Started, now)) + " " + backupOutcomeText(run.State) + "."
		if run.IsScheduled && run.State == serverbackups.RunFailed {
			own = concernTrouble
		}
		break
	}
	if !isPlanned {
		return sentence + " No backup is planned.", max(own, concernLook)
	}
	return sentence, own
}

func backupOutcomeText(state serverbackups.RunState) string {
	switch state {
	case serverbackups.RunComplete:
		return "is complete"
	case serverbackups.RunFailed:
		return "failed"
	}
	return "was stopped"
}

// updatesLine is "5 updates wait, 2 of them for security. A restart is needed.", asking for a
// look while an update waits or a restart is needed.
func (site *site) updatesLine(ctx context.Context) (string, concern, error) {
	updates, err := site.osUpdates.Updates(ctx)
	if osupdates.IsNotInstalled(err) {
		return "Updates are not read on this server.", concernNone, nil
	}
	if err != nil {
		return "", concernNone, err
	}
	restart, err := site.osUpdates.RestartNeed()
	if err != nil {
		return "", concernNone, err
	}
	security := 0
	for _, update := range updates.Waiting {
		if update.IsSecurity {
			security++
		}
	}
	sentence, own := "No update waits.", concernNone
	if len(updates.Waiting) > 0 {
		sentence = countOf(len(updates.Waiting), "update waits", "updates wait") + ", " + strconv.Itoa(security) + " of them for security."
		own = concernLook
	}
	if restart.IsNeeded {
		sentence += " A restart is needed."
		own = concernLook
	}
	return sentence, own, nil
}
