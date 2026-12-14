package mailrules

import (
	"errors"
	"math"
	"time"
)

// PartOfDay is a part of the day a vacation message starts or ends in, and what the "Current
// server time" line calls the hour it is.
type PartOfDay string

const (
	Night     PartOfDay = "Night"
	Morning   PartOfDay = "Morning"
	Afternoon PartOfDay = "Afternoon"
	Evening   PartOfDay = "Evening"
)

// VacationPartsOfDay are the parts a vacation message can start and end in, in the order of the
// choice. Night is only ever named.
var VacationPartsOfDay = []PartOfDay{Morning, Afternoon, Evening}

// The hour each part of the day starts at, in the server's time zone. Night starts at midnight.
const (
	morningHour   = 6
	afternoonHour = 12
	eveningHour   = 18
)

// VacationDateLayout is how the date field of a vacation message is read.
const VacationDateLayout = "2006-01-02"

// maxVacationSeconds is the latest moment the root service takes, in Unix seconds.
const maxVacationSeconds = math.MaxUint32

var (
	errNoPartOfDay      = errors.New("Choose Morning, Afternoon or Evening.")
	errNoVacationDate   = errors.New("Give a date such as 2026-07-01.")
	errEndNotAfterStart = errors.New("The end must lie after the start.")
	errEndNotAfterNow   = errors.New("The end must lie in the future.")
	errVacationTooLate  = errors.New("Choose dates before the year 2106.")
)

// VacationMoment returns the moment a vacation message starts or ends: the typed date at the hour
// its part of the day starts, in the server's time zone.
func VacationMoment(date string, part PartOfDay, zone *time.Location) (time.Time, error) {
	hour, isChoosable := vacationStartHour(part)
	if !isChoosable {
		return time.Time{}, errNoPartOfDay
	}
	day, err := time.ParseInLocation(VacationDateLayout, date, zone)
	if err != nil {
		return time.Time{}, errNoVacationDate
	}
	return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, zone), nil
}

func vacationStartHour(part PartOfDay) (hour int, isChoosable bool) {
	switch part {
	case Morning:
		return morningHour, true
	case Afternoon:
		return afternoonHour, true
	case Evening:
		return eveningHour, true
	}
	return 0, false
}

// PartOfDayAt names the part of the day a moment lies in, Night from 00:00 to 05:59.
func PartOfDayAt(moment time.Time) PartOfDay {
	switch hour := moment.Hour(); {
	case hour >= eveningHour:
		return Evening
	case hour >= afternoonHour:
		return Afternoon
	case hour >= morningHour:
		return Morning
	}
	return Night
}

// CheckVacationPeriod is the rule of a vacation message's start and end as typed: the end lies
// after the start and after now, and both are moments the root service takes.
func CheckVacationPeriod(start, end, now time.Time) error {
	if !end.After(start) {
		return errEndNotAfterStart
	}
	if !end.After(now) {
		return errEndNotAfterNow
	}
	return CheckVacationSeconds(start.Unix(), end.Unix())
}

// CheckVacationSeconds is the rule of a vacation message's start and end in Unix seconds, as the
// root service gets them: each from 1 to 4294967295, the start below the end.
func CheckVacationSeconds(start, end int64) error {
	if start >= end {
		return errEndNotAfterStart
	}
	if start < 1 || end > maxVacationSeconds {
		return errVacationTooLate
	}
	return nil
}
