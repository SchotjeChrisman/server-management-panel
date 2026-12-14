package charts

import (
	"testing"
	"time"
)

// Rule: a day counts the seconds of the outages within it, an outage over midnight counts in
// both days, an open one lasts until now, and today ends now.
func TestUptimeCountsTheOutagesPerDay(t *testing.T) {
	now := time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)
	outages := []Outage{
		{Began: time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC), Ended: time.Date(2026, 12, 1, 14, 2, 0, 0, time.UTC)},
		{Began: time.Date(2026, 12, 5, 23, 59, 0, 0, time.UTC), Ended: time.Date(2026, 12, 6, 0, 1, 30, 0, time.UTC)},
		{Began: time.Date(2026, 12, 13, 9, 12, 0, 0, time.UTC)},
	}
	days := UptimeOf(outages, time.Time{}, now).Days
	if len(days) != DaysShown {
		t.Fatalf("%d days, want %d", len(days), DaysShown)
	}
	if first := days[0].Day; !first.Equal(time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the first day is %v, want 14 November", first)
	}
	want := map[time.Time]int64{
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC):  120,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC):  60,
		time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC):  90,
		time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC): 18 * 60,
	}
	for _, day := range days {
		if day.SecondsDown != want[day.Day] {
			t.Errorf("%s: %d seconds down, want %d", day.Day.Format(time.DateOnly), day.SecondsDown, want[day.Day])
		}
	}
}

// Rule: the uptime is counted from the first day shown, or from since when that is later, and
// only the time down within it counts.
func TestUptimeCountsFromTheLaterBeginning(t *testing.T) {
	now := time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)
	outages := []Outage{
		{Began: now.Add(-48 * time.Hour), Ended: now.Add(-48*time.Hour + 10*time.Minute)},
		{Began: now.Add(-5 * time.Minute)},
	}
	whole := UptimeOf(outages, time.Time{}, now)
	if whole.SecondsDown != 15*60 || whole.SecondsWatched != int64(now.Sub(FirstDayShown(now))/time.Second) {
		t.Errorf("down %d of %d seconds over the 30 days, want 900 of %v", whole.SecondsDown, whole.SecondsWatched, now.Sub(FirstDayShown(now)))
	}
	recent := UptimeOf(outages, now.Add(-3*time.Minute), now)
	if recent.SecondsWatched != 180 || recent.SecondsDown != 180 {
		t.Errorf("down %d of %d seconds since 3 minutes ago, want 180 of 180", recent.SecondsDown, recent.SecondsWatched)
	}
}
