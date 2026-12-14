package figures

import (
	"database/sql"

	"serverpanel/internal/charts"
	"serverpanel/internal/monitorrules"
)

// The values a chart draws and the CSV writes, each from the figures of a row in the unit its
// name says. A value whose figure is empty is a gap.

const percentInHundredths = hundredths

func (figures Figures) ProcessorPercent() charts.Value {
	return scaled(figures[Processor], percentInHundredths)
}

func (figures Figures) DiskWaitPercent() charts.Value {
	return scaled(figures[DiskWait], percentInHundredths)
}

// LoadAverage is the load of the last minute, as /proc/loadavg writes it.
func (figures Figures) LoadAverage() charts.Value {
	return scaled(figures[Load], hundredths)
}

func (figures Figures) MemoryUsedBytes() charts.Value  { return scaled(figures[MemoryUsed], 1) }
func (figures Figures) MemoryTotalBytes() charts.Value { return scaled(figures[MemoryTotal], 1) }
func (figures Figures) SwapUsedBytes() charts.Value    { return scaled(figures[SwapUsed], 1) }
func (figures Figures) SwapTotalBytes() charts.Value   { return scaled(figures[SwapTotal], 1) }

// MemoryPercent is the memory in use as a share of all memory.
func (figures Figures) MemoryPercent() charts.Value {
	used, total := figures[MemoryUsed], figures[MemoryTotal]
	if !used.Valid || !total.Valid || total.Int64 <= 0 {
		return charts.Value{}
	}
	return charts.Value{Number: float64(used.Int64) / float64(total.Int64) * 100, IsMeasured: true}
}

func (figures Figures) DiskReadBytesPerSecond() charts.Value {
	return scaled(figures[DiskRead], monitorrules.LookSeconds)
}

func (figures Figures) DiskWrittenBytesPerSecond() charts.Value {
	return scaled(figures[DiskWritten], monitorrules.LookSeconds)
}

func (figures Figures) NetworkReceivedBytesPerSecond() charts.Value {
	return scaled(figures[NetworkReceived], monitorrules.LookSeconds)
}

func (figures Figures) NetworkSentBytesPerSecond() charts.Value {
	return scaled(figures[NetworkSent], monitorrules.LookSeconds)
}

// RequestsPerSecond is the requests to the sites a second: a look's requests by the seconds of
// its minute.
func (figures Figures) RequestsPerSecond() charts.Value {
	return scaled(figures[Requests], monitorrules.LookSeconds)
}

// ErrorPercent is the share of a look's requests answered with an error; 0 without requests.
func (figures Figures) ErrorPercent() charts.Value {
	requests, errors := figures[Requests], figures[Errors]
	if !requests.Valid || !errors.Valid {
		return charts.Value{}
	}
	if requests.Int64 == 0 {
		return charts.Value{IsMeasured: true}
	}
	return charts.Value{Number: float64(errors.Int64) / float64(requests.Int64) * 100, IsMeasured: true}
}

func (figures Figures) BusyWorkers() charts.Value { return scaled(figures[BusyWorkers], 1) }

func (figures Figures) DatabaseConnections() charts.Value {
	return scaled(figures[DatabaseConnections], 1)
}

// QueriesPerSecond is the database server's queries a second: a look's queries by the seconds of
// its minute.
func (figures Figures) QueriesPerSecond() charts.Value {
	return scaled(figures[Queries], monitorrules.LookSeconds)
}

// SlowQueriesPerHour is a look's slow queries at the pace of an hour.
func (figures Figures) SlowQueriesPerHour() charts.Value {
	return scaled(figures[SlowQueries], 1.0/minutesPerHour)
}

// scaled is a figure divided by the number of its stored units in one unit of the value.
func scaled(figure sql.NullInt64, unitsInOne float64) charts.Value {
	if !figure.Valid {
		return charts.Value{}
	}
	return charts.Value{Number: float64(figure.Int64) / unitsInOne, IsMeasured: true}
}
