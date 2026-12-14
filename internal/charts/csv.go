package charts

import (
	"encoding/csv"
	"io"
	"time"
)

// resourceHistoryColumns are the fixed first line of Resource history's CSV.
var resourceHistoryColumns = []string{
	"moment", "processor_percent", "load", "memory_used_bytes", "memory_total_bytes",
	"swap_used_bytes", "swap_total_bytes", "disk_wait_percent", "disk_read_bytes_per_second",
	"disk_written_bytes_per_second", "network_received_bytes_per_second", "network_sent_bytes_per_second",
}

// ResourceHistoryRow is one point of Resource history: the nine charts' values, memory and swap
// with their totals, in the units the column names say.
type ResourceHistoryRow struct {
	Moment                        time.Time
	ProcessorPercent              Value
	Load                          Value
	MemoryUsedBytes               Value
	MemoryTotalBytes              Value
	SwapUsedBytes                 Value
	SwapTotalBytes                Value
	DiskWaitPercent               Value
	DiskReadBytesPerSecond        Value
	DiskWrittenBytesPerSecond     Value
	NetworkReceivedBytesPerSecond Value
	NetworkSentBytesPerSecond     Value
}

// WriteResourceHistory writes the CSV of Resource history: the column names, then one line per
// row with the moment as RFC 3339 and eleven numbers with at most two decimals, an empty field
// for a gap. No field holds text, so nothing in it can be taken for a formula.
func WriteResourceHistory(to io.Writer, rows []ResourceHistoryRow) error {
	writer := csv.NewWriter(to)
	if err := writer.Write(resourceHistoryColumns); err != nil {
		return err
	}
	for _, row := range rows {
		values := []Value{
			row.ProcessorPercent, row.Load, row.MemoryUsedBytes, row.MemoryTotalBytes, row.SwapUsedBytes,
			row.SwapTotalBytes, row.DiskWaitPercent, row.DiskReadBytesPerSecond, row.DiskWrittenBytesPerSecond,
			row.NetworkReceivedBytesPerSecond, row.NetworkSentBytesPerSecond,
		}
		fields := []string{row.Moment.Format(time.RFC3339)}
		for _, value := range values {
			fields = append(fields, csvNumber(value))
		}
		if err := writer.Write(fields); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func csvNumber(value Value) string {
	if !value.IsMeasured {
		return ""
	}
	return twoDecimals(value.Number)
}
