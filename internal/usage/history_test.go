package usage

import (
	"context"
	"testing"
	"time"
)

// The days before today, the oldest first: an account's own bytes of every source and domain, or
// the whole server's; a day without rows is 0, and today and the days before the first are left out.
func TestBandwidthPerDay(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.clock.set(time.Date(2026, 12, 20, 12, 0, 0, 0, zone))
	for _, row := range []struct {
		username, domain, source, day string
		bytes                         int64
	}{
		{"alice", "", "web", "2026-12-16", 999}, {"alice", "", "web", "2026-12-17", 1},
		{"alice", "alice.example", "web", "2026-12-17", 2}, {"alice", "", "mail", "2026-12-17", 4},
		{"bob", "", "web", "2026-12-19", 10}, {"alice", "", "web", "2026-12-20", 999},
	} {
		fixture.exec("INSERT INTO bandwidth_days VALUES (?, ?, ?, ?, ?)", row.username, row.domain, row.source, row.day, row.bytes)
	}
	ctx := context.Background()
	alices, err := fixture.service.AccountBandwidthDays(ctx, "alice", 3)
	if err != nil {
		t.Fatal(err)
	}
	server, err := fixture.service.ServerBandwidthDays(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	day := func(date int) time.Time { return time.Date(2026, 12, date, 0, 0, 0, 0, zone) }
	want(t, "alice", alices, []DayBytes{{day(17), 7}, {day(18), 0}, {day(19), 0}})
	want(t, "server", server, []DayBytes{{day(17), 7}, {day(18), 0}, {day(19), 10}})
}
