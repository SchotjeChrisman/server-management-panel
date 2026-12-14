package monitorrules

import "testing"

// Rule: five periods, each with its length and the length of one point; hour and day read the
// minute rows, the others the hour rows; any other name is no period.
func TestPeriodNamed(t *testing.T) {
	want := map[string]Period{
		"hour":  {"hour", "Last hour", 3600, 60, false},
		"day":   {"day", "Last 24 hours", 86400, 300, false},
		"week":  {"week", "Last 7 days", 604800, 3600, true},
		"month": {"month", "Last 30 days", 2592000, 14400, true},
		"year":  {"year", "Last 13 months", 400 * 86400, 86400, true},
	}
	for name, period := range want {
		if got, isPeriod := PeriodNamed(name); !isPeriod || got != period {
			t.Errorf("PeriodNamed(%q) = %+v, %v; want %+v", name, got, isPeriod, period)
		}
	}
	if len(Periods) != len(want) {
		t.Errorf("%d periods, want %d", len(Periods), len(want))
	}
	if _, isPeriod := PeriodNamed(DefaultPeriodName); !isPeriod || DefaultPeriodName != "day" {
		t.Errorf("the default period is %q", DefaultPeriodName)
	}
	for _, name := range []string{"", "Day", "minute", "days", "24h"} {
		if _, isPeriod := PeriodNamed(name); isPeriod {
			t.Errorf("PeriodNamed(%q) is a period", name)
		}
	}
}
