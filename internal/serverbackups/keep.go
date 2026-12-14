package serverbackups

import (
	"context"
	"log"
	"slices"
	"time"
)

// What is kept, worked out after every scheduled run over the scheduled runs only: the newest N
// Complete runs (the daily ones); of the older Complete runs the newest of each calendar week,
// Monday first, for the newest M such weeks (the weekly ones); and a run that is not Complete
// while it is one of the newest N scheduled runs. Every other scheduled run is deleted, so at
// most 2N + M scheduled runs lie anywhere, also when run after run fails. Runs of "Back up now"
// are never deleted by it.

// RunsToDelete returns the numbers of the scheduled runs that are not kept, daily and weekly
// being N and M. runs are the scheduled runs in any order; one that still runs is never named.
func RunsToDelete(runs []Run, daily, weekly int) []int64 {
	newestFirst := slices.Clone(runs)
	slices.SortStableFunc(newestFirst, func(a, b Run) int { return b.Started.Compare(a.Started) })
	isKept := map[int64]bool{}
	for position, run := range newestFirst {
		if position < daily && run.State != RunComplete {
			isKept[run.Number] = true
		}
	}
	complete := slices.DeleteFunc(slices.Clone(newestFirst), func(run Run) bool { return run.State != RunComplete })
	for position, run := range complete {
		if position < daily {
			isKept[run.Number] = true
		}
	}
	keptWeeks := 0
	var lastWeek time.Time
	for _, run := range complete[min(daily, len(complete)):] {
		week := mondayOf(run.Started)
		if week.Equal(lastWeek) {
			continue
		}
		if keptWeeks == weekly {
			break
		}
		lastWeek = week
		keptWeeks++
		isKept[run.Number] = true
	}
	var toDelete []int64
	for _, run := range newestFirst {
		if !isKept[run.Number] && run.State != RunRunning {
			toDelete = append(toDelete, run.Number)
		}
	}
	return toDelete
}

// mondayOf is the start of the calendar week a moment lies in, in its own time zone.
func mondayOf(moment time.Time) time.Time {
	year, month, day := moment.Date()
	daysSinceMonday := (int(moment.Weekday()) + 6) % 7
	return time.Date(year, month, day-daysSinceMonday, 0, 0, 0, 0, moment.Location())
}

// keepAfterScheduledRun deletes the scheduled runs that are not kept. One that cannot be deleted
// now is logged and tried again after the next scheduled run.
func (service *Service) keepAfterScheduledRun(ctx context.Context) {
	runs, err := service.runsWhere(ctx, "backup_runs.scheduled = 1")
	if err != nil {
		log.Print(err)
		return
	}
	schedule := service.ScheduleNow()
	for _, number := range RunsToDelete(runs, schedule.DailyKept, schedule.WeeklyKept) {
		if err := service.DeleteRun(ctx, number); err != nil {
			log.Printf("run %d of the server's backups was not deleted after the scheduled run: %v", number, err)
		}
	}
}
