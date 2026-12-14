package serverbackups

import (
	"errors"
	"testing"
	"time"

	"serverpanel/internal/settings"
)

// Rule: whether a scheduled run is due: at or past today's hour of the server's time, and only
// when no scheduled run started today.
func TestWhetherARunIsDue(t *testing.T) {
	zone := time.FixedZone("CET", 3600)
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, time.December, day, hour, minute, 0, 0, zone)
	}
	on := Schedule{IsOn: true, Hour: 3}
	tests := []struct {
		about        string
		schedule     Schedule
		now, lastRun time.Time
		isDue        bool
	}{
		{"02:59", on, at(12, 2, 59), at(11, 3, 0), false},
		{"03:00", on, at(12, 3, 0), at(11, 3, 0), true},
		{"after a day without the panel", on, at(12, 17, 30), at(10, 3, 0), true},
		{"the first run", on, at(12, 3, 1), time.Time{}, true},
		{"a run that started today and failed", on, at(12, 9, 0), at(12, 3, 0), false},
		{"a run of yesterday after midnight UTC", on, at(12, 3, 0), at(11, 23, 30).UTC(), true},
		{"the schedule off", Schedule{Hour: 3}, at(12, 4, 0), at(10, 3, 0), false},
	}
	for _, test := range tests {
		if got := IsDue(test.schedule, test.now, test.lastRun); got != test.isDue {
			t.Errorf("%s: due %t, want %t", test.about, got, test.isDue)
		}
	}
}

// Rule: the schedule takes only a storage of the list.
func TestTheScheduleTakesAListedStorage(t *testing.T) {
	fixture := newFixture(t)
	typed := map[settings.Key]string{
		settings.BackupScheduleOn: "on", settings.BackupHour: "4", settings.BackupDailyKept: "7",
		settings.BackupWeeklyKept: "2", settings.BackupStorage: "2",
	}
	var fieldError *settings.FieldError
	if err := fixture.service.SaveSchedule(ctx, typed); !errors.As(err, &fieldError) || fieldError.Field != settings.BackupStorage {
		t.Fatalf("a storage that is not there: %v, want a FieldError on the storage", err)
	}
	addStorageBox(t, fixture.service)
	if err := fixture.service.SaveSchedule(ctx, typed); err != nil {
		t.Fatal(err)
	}
	if got, want := fixture.service.ScheduleNow(), (Schedule{IsOn: true, Hour: 4, DailyKept: 7, WeeklyKept: 2, Storage: 2}); got != want {
		t.Errorf("the schedule is %+v, want %+v", got, want)
	}
}
