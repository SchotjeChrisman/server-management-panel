package charts

import "time"

// Outage is a time a check or a service was down. Ended is the zero time while it lasts.
type Outage struct {
	Began time.Time
	Ended time.Time
}

// IsOpen says it is still down.
func (outage Outage) IsOpen() bool {
	return outage.Ended.IsZero()
}

// Uptime is what the outages of the shown days come to: each day with the seconds it was down,
// today last; the seconds the uptime is counted over, and how many of them were down.
type Uptime struct {
	Days           []DownDay
	SecondsWatched int64
	SecondsDown    int64
}

// UptimeOf counts the outages over the DaysShown days that end now. The uptime is counted from
// the first of them, or from since when that is later: before it nothing was watched.
func UptimeOf(outages []Outage, since, now time.Time) Uptime {
	watchedFrom := later(FirstDayShown(now), since)
	return Uptime{
		Days:           downDays(outages, now),
		SecondsWatched: max(0, int64(now.Sub(watchedFrom)/time.Second)),
		SecondsDown:    secondsDown(outages, watchedFrom, now),
	}
}

// FirstDayShown is the start of the oldest of the DaysShown days, in now's time zone.
func FirstDayShown(now time.Time) time.Time {
	return dayStart(now, 1-DaysShown)
}

// dayStart is the start of the day that lies days away from the day of the moment, in the
// moment's time zone.
func dayStart(moment time.Time, days int) time.Time {
	year, month, day := moment.Date()
	return time.Date(year, month, day+days, 0, 0, 0, 0, moment.Location())
}

// downDays counts the seconds of each of the DaysShown days, today last and up to now, in which
// one of the outages lasted.
func downDays(outages []Outage, now time.Time) []DownDay {
	days := make([]DownDay, DaysShown)
	for index := range days {
		from := dayStart(now, index+1-DaysShown)
		to := earlier(dayStart(now, index+2-DaysShown), now)
		days[index] = DownDay{Day: from, SecondsDown: secondsDown(outages, from, to)}
	}
	return days
}

// secondsDown is how much of the time from from to to one of the outages lasted. An open outage
// lasts until to.
func secondsDown(outages []Outage, from, to time.Time) int64 {
	var down time.Duration
	for _, outage := range outages {
		ended := outage.Ended
		if outage.IsOpen() {
			ended = to
		}
		if overlap := earlier(ended, to).Sub(later(outage.Began, from)); overlap > 0 {
			down += overlap
		}
	}
	return int64(down / time.Second)
}

func earlier(one, other time.Time) time.Time {
	if one.Before(other) {
		return one
	}
	return other
}

func later(one, other time.Time) time.Time {
	if one.After(other) {
		return one
	}
	return other
}
