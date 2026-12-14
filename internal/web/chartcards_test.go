package web

import (
	"strings"
	"testing"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/charts"
	"serverpanel/internal/figures"
	"serverpanel/internal/monitorrules"
)

func measured(number float64) charts.Value { return charts.Value{Number: number, IsMeasured: true} }

// historyOfOneRow is a day with one row whose average is below its highest, as a row of a minute
// is when a point averages it with the quiet minutes around it.
func historyOfOneRow(average, highest float64) figures.History[charts.Value] {
	period := monitorrules.Periods[1]
	from := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	return figures.History[charts.Value]{
		Period: period, From: from, To: from.Add(time.Duration(period.Seconds) * time.Second),
		Rows: []figures.HistoryRow[charts.Value]{{Moment: from.Add(time.Hour), Average: measured(average), Highest: measured(highest)}},
	}
}

func identity(value charts.Value) charts.Value { return value }

// Rule: a chart's top value reaches its peak, and a small rate is written with the decimals it
// needs, so that neither reads as 0 while the line is drawn.
func TestAChartsTopValueAgreesWithItsPeak(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name              string
		chart             chartOf[charts.Value]
		average, highest  float64
		wantTop, wantPeak string
	}{
		{"a size whose peak is above the average a point draws",
			chartOf[charts.Value]{title: "Memory", valueOf: identity, floor: megabyteFloor, write: bytesText},
			1 * carerules.BytesPerMegabyte, 9 * carerules.BytesPerMegabyte, "9 MB", "Peak 9 MB at "},
		{"a network rate below one megabit",
			chartOf[charts.Value]{title: "Network", valueOf: identity, floor: megabitFloor, write: megabitsPerSecondText},
			0.03 * megabitFloor, 0.04 * megabitFloor, "1 Mbit/s", "Peak 0.04 Mbit/s at "},
		{"a network rate far below one megabit",
			chartOf[charts.Value]{title: "Network", valueOf: identity, floor: megabitFloor, write: megabitsPerSecondText},
			0.001 * megabitFloor, 0.0034 * megabitFloor, "1 Mbit/s", "Peak 0.0034 Mbit/s at "},
		{"requests below one a second",
			chartOf[charts.Value]{title: "Traffic", valueOf: identity, floor: unitFloor, write: requestsPerSecondText},
			0.1, 0.2, "1 requests/s", "Peak 0.2 requests/s at "},
	}
	for _, test := range tests {
		card := cardOf(test.chart, historyOfOneRow(test.average, test.highest))
		if card.Top != test.wantTop || !strings.HasPrefix(card.Peak, test.wantPeak) {
			t.Errorf("%s: top %q and peak %q, want top %q and a peak starting %q", test.name, card.Top, card.Peak, test.wantTop, test.wantPeak)
		}
	}
}
