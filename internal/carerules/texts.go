package carerules

import (
	"fmt"
	"strconv"
	"time"
)

// Sizes are counted in bytes; a package limit is in megabytes, as milestone 1 stores it.
const (
	BytesPerMegabyte = 1048576
	BytesPerGigabyte = 1024 * BytesPerMegabyte
)

// SizeText writes a size as every page shows it: whole megabytes below one gigabyte ("640 MB"),
// otherwise gigabytes with one decimal ("1.3 GB") and without a ".0" ("38 GB"), rounded down.
func SizeText(bytes int64) string {
	if bytes < BytesPerGigabyte {
		return fmt.Sprintf("%d MB", bytes/BytesPerMegabyte)
	}
	gigabytes := bytes / BytesPerGigabyte
	// The remainder is below a gigabyte, so ten times it stays far inside an int64.
	tenths := bytes % BytesPerGigabyte * 10 / BytesPerGigabyte
	if tenths == 0 {
		return fmt.Sprintf("%d GB", gigabytes)
	}
	return fmt.Sprintf("%d.%d GB", gigabytes, tenths)
}

// SizeOfLimitText writes a size with the limit in megabytes it counts against: "18.4 GB of 50 GB".
func SizeOfLimitText(bytes, limitMegabytes int64) string {
	return SizeText(bytes) + " of " + SizeText(limitMegabytes*BytesPerMegabyte)
}

type timeUnit struct {
	length           time.Duration
	singular, plural string
}

// timeUnits are the units a length of time is written in, largest first.
var timeUnits = []timeUnit{
	{24 * time.Hour, "day", "days"},
	{time.Hour, "hour", "hours"},
	{time.Minute, "minute", "minutes"},
}

// DurationText writes a length of time in its largest unit, rounded down: "41 days", "6 hours",
// "12 minutes", and "0 minutes" for less than one.
func DurationText(length time.Duration) string {
	for _, unit := range timeUnits {
		if length >= unit.length {
			return unit.count(length)
		}
	}
	return timeUnits[len(timeUnits)-1].count(length)
}

// UptimeText writes a length of time in its largest unit and the next one, as 021's Uptime does:
// "41 days, 6 hours". A next unit that counts 0 is left out, and minutes have no next unit.
func UptimeText(length time.Duration) string {
	for index, unit := range timeUnits[:len(timeUnits)-1] {
		if length < unit.length {
			continue
		}
		next := timeUnits[index+1]
		rest := length % unit.length
		if rest < next.length {
			return unit.count(length)
		}
		return unit.count(length) + ", " + next.count(rest)
	}
	return DurationText(length)
}

func (unit timeUnit) count(length time.Duration) string {
	count := int64(length / unit.length)
	if count == 1 {
		return "1 " + unit.singular
	}
	return strconv.FormatInt(count, 10) + " " + unit.plural
}
