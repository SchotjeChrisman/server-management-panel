package monitorrules

import (
	"strconv"
	"testing"
)

// Rule: an admin's rule watches one of nine things, each with its own comparisons; a seeded watch
// or an unknown one is no choice of the form.
func TestCheckComparison(t *testing.T) {
	has := map[Watch][]Comparison{
		WatchLoad:          {ComparisonAbove, ComparisonBelow},
		WatchProcessor:     {ComparisonAbove, ComparisonBelow},
		WatchMemory:        {ComparisonAbove, ComparisonBelow},
		WatchSwap:          {ComparisonAbove, ComparisonBelow},
		WatchFileSystem:    {ComparisonAbove},
		WatchMailQueue:     {ComparisonAbove},
		WatchFailedSignIns: {ComparisonAbove},
		WatchService:       {ComparisonNotRunning},
		WatchBackups:       {ComparisonAbove},
	}
	all := []Comparison{ComparisonAbove, ComparisonBelow, ComparisonNotRunning, "", "equal"}
	for _, watch := range FormWatches {
		if err := CheckWatch(watch); err != nil {
			t.Errorf("CheckWatch(%q) = %v", watch, err)
		}
		for _, comparison := range all {
			wantTaken := false
			for _, taken := range has[watch] {
				wantTaken = wantTaken || taken == comparison
			}
			if err := CheckComparison(watch, comparison); (err == nil) != wantTaken {
				t.Errorf("CheckComparison(%q, %q) = %v, want taken %v", watch, comparison, err, wantTaken)
			}
		}
	}
	if len(FormWatches) != len(has) {
		t.Errorf("the form offers %d watches, want %d", len(FormWatches), len(has))
	}
	for _, watch := range []Watch{WatchDiskFullSoon, WatchDiskHealth, WatchSiteCheck, WatchCertificate, WatchUpdates, "", "Load"} {
		if err := CheckWatch(watch); err == nil {
			t.Errorf("CheckWatch(%q) taken, want it refused", watch)
		}
		if err := CheckComparison(watch, ComparisonAbove); err == nil {
			t.Errorf("CheckComparison(%q, above) taken, want it refused", watch)
		}
		if _, err := ParseRuleValue(watch, "1"); err == nil {
			t.Errorf("ParseRuleValue(%q) taken, want it refused", watch)
		}
	}
}

// Rule: a load is 0 to 1000 with up to two decimals, a share a whole per cent from 1 to 100,
// both stored in hundredths; the queue is 0 to 1000000 messages, failed sign-ins 1 to 1000000,
// backups 1 to 720 hours; a service has no value.
func TestParseRuleValue(t *testing.T) {
	taken := map[Watch]map[string]int64{
		WatchLoad:          {"0": 0, "4": 400, "1.5": 150, "1.05": 105, "0.01": 1, "1000": 100000, "1000.00": 100000},
		WatchProcessor:     {"1": 100, "90": 9000, "100": 10000},
		WatchMemory:        {"90": 9000},
		WatchSwap:          {"50": 5000},
		WatchFileSystem:    {"1": 100, "90": 9000, "100": 10000},
		WatchMailQueue:     {"0": 0, "500": 500, "1000000": 1000000},
		WatchFailedSignIns: {"1": 1, "1000": 1000, "1000000": 1000000},
		WatchBackups:       {"1": 1, "26": 26, "720": 720},
		WatchService:       {"": 0},
	}
	for watch, values := range taken {
		for typed, want := range values {
			if got, err := ParseRuleValue(watch, typed); err != nil || got != want {
				t.Errorf("ParseRuleValue(%q, %q) = %d, %v; want %d", watch, typed, got, err, want)
			}
		}
	}
	refused := map[Watch][]string{
		WatchLoad:          {"", "-1", "1000.01", "1001", "1.234", "1.", ".5", "01", "1,5", "1e3", " 1", "99999999999999999999"},
		WatchProcessor:     {"0", "101", "90.5", "", "-5"},
		WatchMemory:        {"0", "101"},
		WatchSwap:          {"0", "101"},
		WatchFileSystem:    {"0", "101", "50.5"},
		WatchMailQueue:     {"-1", "1000001", "1.5", ""},
		WatchFailedSignIns: {"0", "1000001"},
		WatchBackups:       {"0", "721", "1.5"},
		WatchService:       {"0", "1", " "},
	}
	for watch, values := range refused {
		for _, typed := range values {
			if got, err := ParseRuleValue(watch, typed); err == nil {
				t.Errorf("ParseRuleValue(%q, %q) = %d, want it refused", watch, typed, got)
			}
		}
	}
}

// Rule: "For at least", "Remind while open" and the heartbeat's "Every" are each one of their
// list, and a severity is warning or critical.
func TestRuleChoices(t *testing.T) {
	tests := map[string]struct {
		parse   func(string) (int, error)
		taken   []int
		refused []string
	}{
		"for at least":      {ParseForAtLeastMinutes, []int{0, 1, 5, 10, 15, 30, 60}, []string{"2", "20", "45", "90", "", "-1", "00"}},
		"remind while open": {ParseRemindSeconds, []int{0, 3600, 21600, 86400}, []string{"60", "7200", "604800", ""}},
		"heartbeat every":   {ParseHeartbeatEverySeconds, []int{60, 300, 900}, []string{"0", "30", "3600", ""}},
	}
	for field, test := range tests {
		for _, want := range test.taken {
			typed := strconv.Itoa(want)
			if got, err := test.parse(typed); err != nil || got != want {
				t.Errorf("%s %q = %d, %v", field, typed, got, err)
			}
		}
		for _, typed := range test.refused {
			if got, err := test.parse(typed); err == nil {
				t.Errorf("%s %q = %d, want it refused", field, typed, got)
			}
		}
	}
	for _, severity := range []Severity{SeverityWarning, SeverityCritical} {
		if !severity.IsKnown() {
			t.Errorf("%q is not known", severity)
		}
	}
	for _, severity := range []Severity{"", "Warning", "info"} {
		if severity.IsKnown() {
			t.Errorf("%q is known", severity)
		}
	}
}
