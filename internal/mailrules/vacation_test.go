package mailrules

import (
	"testing"
	"time"
)

func TestVacationMoment(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skipf("no time zone data: %v", err)
	}
	tests := []struct {
		date  string
		part  PartOfDay
		want  time.Time
		taken bool
	}{
		{"2026-07-01", Morning, time.Date(2026, 7, 1, 6, 0, 0, 0, berlin), true},
		{"2026-07-01", Afternoon, time.Date(2026, 7, 1, 12, 0, 0, 0, berlin), true},
		{"2026-07-01", Evening, time.Date(2026, 7, 1, 18, 0, 0, 0, berlin), true},
		{"2028-02-29", Morning, time.Date(2028, 2, 29, 6, 0, 0, 0, berlin), true},

		{"2026-07-01", Night, time.Time{}, false},
		{"2026-07-01", "morning", time.Time{}, false},
		{"2026-07-01", "", time.Time{}, false},
		{"", Morning, time.Time{}, false},
		{"2026-7-1", Morning, time.Time{}, false},
		{"2026-02-30", Morning, time.Time{}, false},
		{"2027-02-29", Morning, time.Time{}, false},
		{"01.07.2026", Morning, time.Time{}, false},
		{"2026-07-01T06:00", Morning, time.Time{}, false},
		{" 2026-07-01", Morning, time.Time{}, false},
	}
	for _, test := range tests {
		moment, err := VacationMoment(test.date, test.part, berlin)
		if taken := err == nil; !moment.Equal(test.want) || taken != test.taken {
			t.Errorf("VacationMoment(%q, %q) = %v, %v; want %v, taken %v", test.date, test.part, moment, err, test.want, test.taken)
		}
	}
}

func TestPartOfDayAt(t *testing.T) {
	tests := []struct {
		hour, minute int
		want         PartOfDay
	}{
		{0, 0, Night},
		{5, 59, Night},
		{6, 0, Morning},
		{11, 59, Morning},
		{12, 0, Afternoon},
		{17, 59, Afternoon},
		{18, 0, Evening},
		{23, 59, Evening},
	}
	for _, test := range tests {
		moment := time.Date(2026, 12, 12, test.hour, test.minute, 0, 0, time.UTC)
		if got := PartOfDayAt(moment); got != test.want {
			t.Errorf("PartOfDayAt(%02d:%02d) = %s, want %s", test.hour, test.minute, got, test.want)
		}
	}
}

func TestCheckVacationPeriod(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		start, end time.Time
		want       error
	}{
		{"a week from now", now.Add(24 * time.Hour), now.Add(8 * 24 * time.Hour), nil},
		{"started already, ends later", now.Add(-24 * time.Hour), now.Add(time.Hour), nil},
		{"the last moment the root service takes", now, time.Unix(4294967295, 0), nil},

		{"the end at the start", now.Add(time.Hour), now.Add(time.Hour), errEndNotAfterStart},
		{"the end before the start", now.Add(2 * time.Hour), now.Add(time.Hour), errEndNotAfterStart},
		{"the end now", now.Add(-time.Hour), now, errEndNotAfterNow},
		{"over already", now.Add(-48 * time.Hour), now.Add(-24 * time.Hour), errEndNotAfterNow},
		{"after 2106", now, time.Unix(4294967296, 0), errVacationTooLate},
		{"the year 9999", now, time.Date(9999, 12, 31, 18, 0, 0, 0, time.UTC), errVacationTooLate},
		{"a start before 1970", time.Date(1969, 12, 31, 6, 0, 0, 0, time.UTC), now.Add(time.Hour), errVacationTooLate},
	}
	for _, test := range tests {
		if err := CheckVacationPeriod(test.start, test.end, now); err != test.want {
			t.Errorf("%s: CheckVacationPeriod = %v, want %v", test.name, err, test.want)
		}
	}
}

func TestCheckVacationSeconds(t *testing.T) {
	tests := []struct {
		start, end int64
		taken      bool
	}{
		{1, 2, true},
		{1, 4294967295, true},
		{4294967294, 4294967295, true},
		{0, 2, false},
		{-5, 2, false},
		{2, 2, false},
		{3, 2, false},
		{1, 4294967296, false},
	}
	for _, test := range tests {
		if taken := CheckVacationSeconds(test.start, test.end) == nil; taken != test.taken {
			t.Errorf("CheckVacationSeconds(%d, %d) taken %v, want %v", test.start, test.end, taken, test.taken)
		}
	}
}
