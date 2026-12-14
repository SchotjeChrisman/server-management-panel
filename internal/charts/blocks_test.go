package charts

import (
	"testing"
	"time"
)

// Rule: a day is green without time down, yellow with less than 300 seconds down and red with
// 300 or more; each block's title and the label say the same in words.
func TestBlocksOfDays(t *testing.T) {
	december := func(day int) time.Time { return time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC) }
	days := []DownDay{
		{december(1), 0},
		{december(2), 1},
		{december(3), 240},
		{december(4), 299},
		{december(5), 300},
		{december(6), 7200},
	}
	want := []Block{
		{"1 December: no outage", ColourGreen},
		{"2 December: 0 minutes down", ColourYellow},
		{"3 December: 4 minutes down", ColourYellow},
		{"4 December: 4 minutes down", ColourYellow},
		{"5 December: 5 minutes down", ColourRed},
		{"6 December: 2 hours down", ColourRed},
	}
	got := BlocksOfDays(days)
	if len(got.Blocks) != len(want) {
		t.Fatalf("%d blocks, want %d", len(got.Blocks), len(want))
	}
	for index := range want {
		if got.Blocks[index] != want[index] {
			t.Errorf("block %d = %+v, want %+v", index, got.Blocks[index], want[index])
		}
	}
	if got.Label != "Last 30 days: 5 days with an outage" {
		t.Errorf("label %q", got.Label)
	}
	labels := map[string][]DownDay{
		"Last 30 days: no outage":            {{december(1), 0}, {december(2), 0}},
		"Last 30 days: 1 day with an outage": {{december(1), 0}, {december(2), 60}},
	}
	for want, days := range labels {
		if got := BlocksOfDays(days).Label; got != want {
			t.Errorf("label %q, want %q", got, want)
		}
	}
}
