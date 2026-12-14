package services

import (
	"testing"
	"time"

	"serverpanel/internal/charts"
)

func (fixture fixture) putOutage(t *testing.T, unit string, began, ended time.Time) {
	t.Helper()
	var endedSeconds any
	if !ended.IsZero() {
		endedSeconds = ended.Unix()
	}
	if _, err := fixture.service.database.Exec("INSERT INTO service_outages (unit, began, ended) VALUES (?, ?, ?)", unit, began.Unix(), endedSeconds); err != nil {
		t.Fatal(err)
	}
}

func (fixture fixture) putStart(t *testing.T, unit string, moment time.Time) {
	t.Helper()
	if _, err := fixture.service.database.Exec("INSERT INTO service_starts (unit, moment) VALUES (?, ?)", unit, moment.Unix()); err != nil {
		t.Fatal(err)
	}
}

func uptimeOf(t *testing.T, uptimes []UnitUptime, unit string) UnitUptime {
	t.Helper()
	for _, uptime := range uptimes {
		if uptime.Unit.Unit == unit {
			return uptime
		}
	}
	t.Fatalf("no uptime of %s in %+v", unit, uptimes)
	return UnitUptime{}
}

// Rule: 052 counts the uptime over the 30 days, or from when monitoring began within them; the
// starts of the 30 days; and the newest outage, also an older one.
func TestUptimesOfTheWatchedUnits(t *testing.T) {
	fixture := newFixture(t, Machine{})
	now := fixture.clock.now()
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.root.set("exim4.service", "active", "enabled")
	fixture.root.set("cron.service", "inactive", "enabled")
	if err := fixture.service.noteStopped(ctx, "cron.service"); err != nil {
		t.Fatal(err)
	}
	fixture.putOutage(t, "proftpd.service", now.Add(-48*time.Hour), now.Add(-48*time.Hour+10*time.Minute))
	fixture.putOutage(t, "proftpd.service", now.Add(-5*time.Minute), time.Time{})
	fixture.putStart(t, "proftpd.service", now.Add(-4*time.Minute))
	fixture.putStart(t, "proftpd.service", now.Add(-40*24*time.Hour))
	exim := Outage{Began: time.Unix(now.Add(-40*24*time.Hour).Unix(), 0), Ended: time.Unix(now.Add(-40*24*time.Hour+time.Minute).Unix(), 0)}
	fixture.putOutage(t, "exim4.service", exim.Began, exim.Ended)

	firstDay := charts.FirstDayShown(now)
	uptimes, err := fixture.service.Uptimes(ctx, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	proftpd := uptimeOf(t, uptimes, "proftpd.service")
	if proftpd.SecondsDown != 15*60 || proftpd.SecondsWatched != int64(now.Sub(firstDay)/time.Second) {
		t.Errorf("proftpd down %d of %d seconds, want 900 of %v", proftpd.SecondsDown, proftpd.SecondsWatched, now.Sub(firstDay))
	}
	if proftpd.Starts != 1 || !proftpd.LastOutage.IsOpen() || proftpd.IsStoppedByHand {
		t.Errorf("proftpd: %+v, want 1 start, its outage open and not stopped by hand", proftpd)
	}
	eximUptime := uptimeOf(t, uptimes, "exim4.service")
	if eximUptime.SecondsDown != 0 || eximUptime.LastOutage != exim || eximUptime.Starts != 0 {
		t.Errorf("exim: %+v, want no time down and the outage of 40 days ago %+v", eximUptime, exim)
	}
	if cron := uptimeOf(t, uptimes, "cron.service"); !cron.IsStoppedByHand {
		t.Errorf("cron is not stopped by hand: %+v", cron)
	}

	since := now.Add(-3 * time.Minute)
	uptimes, err = fixture.service.Uptimes(ctx, since)
	if err != nil {
		t.Fatal(err)
	}
	if proftpd := uptimeOf(t, uptimes, "proftpd.service"); proftpd.SecondsWatched != 180 || proftpd.SecondsDown != 180 {
		t.Errorf("proftpd down %d of %d seconds since monitoring began 3 minutes ago, want 180 of 180", proftpd.SecondsDown, proftpd.SecondsWatched)
	}
}

// Rule: ended outages are kept 400 days, open ones always, and starts as long as 052 counts them.
func TestRemoveOldKeepsWhat052AndTheLimitsNeed(t *testing.T) {
	fixture := newFixture(t, Machine{})
	now := fixture.clock.now()
	day := 24 * time.Hour
	fixture.putOutage(t, "proftpd.service", now.Add(-500*day), now.Add(-401*day))
	fixture.putOutage(t, "proftpd.service", now.Add(-400*day), now.Add(-399*day))
	fixture.putOutage(t, "exim4.service", now.Add(-500*day), time.Time{})
	fixture.putStart(t, "proftpd.service", now.Add(-31*day))
	fixture.putStart(t, "proftpd.service", now.Add(-29*day))

	if err := fixture.service.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	if outages := outagesOf(t, fixture.service, "proftpd.service"); len(outages) != 1 || !outages[0].Ended.Equal(time.Unix(now.Add(-399*day).Unix(), 0)) {
		t.Errorf("proftpd keeps %+v, want the outage that ended 399 days ago", outages)
	}
	if outages := outagesOf(t, fixture.service, "exim4.service"); len(outages) != 1 {
		t.Errorf("exim keeps %+v, want its open outage", outages)
	}
	starts, err := fixture.service.startsSince(ctx, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if starts["proftpd.service"] != 1 {
		t.Errorf("%d starts kept, want the one of 29 days ago", starts["proftpd.service"])
	}
}
