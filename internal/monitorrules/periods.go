package monitorrules

const (
	secondsPerHour = 3600
	secondsPerDay  = 24 * secondsPerHour
)

// Period is a time a chart shows: its name in an address (?period=), its title in the choice,
// its length, the length of one point, and whether it reads the hour rows rather than the minute
// rows. A point is the average of the rows in it.
type Period struct {
	Name          string
	Title         string
	Seconds       int64
	PointSeconds  int64
	ReadsHourRows bool
}

// Periods are the periods in the order the choice offers them. "Last 13 months" is the 400 days
// the hour rows are kept.
var Periods = []Period{
	{Name: "hour", Title: "Last hour", Seconds: secondsPerHour, PointSeconds: 60},
	{Name: "day", Title: "Last 24 hours", Seconds: secondsPerDay, PointSeconds: 300},
	{Name: "week", Title: "Last 7 days", Seconds: 7 * secondsPerDay, PointSeconds: secondsPerHour, ReadsHourRows: true},
	{Name: "month", Title: "Last 30 days", Seconds: 30 * secondsPerDay, PointSeconds: 4 * secondsPerHour, ReadsHourRows: true},
	{Name: "year", Title: "Last 13 months", Seconds: ServerHoursKeptDays * secondsPerDay, PointSeconds: secondsPerDay, ReadsHourRows: true},
}

// DefaultPeriodName is the period a page opens with.
const DefaultPeriodName = "day"

// PeriodNamed returns the period of a name; any other name is no period.
func PeriodNamed(name string) (Period, bool) {
	for _, period := range Periods {
		if period.Name == name {
			return period, true
		}
	}
	return Period{}, false
}
