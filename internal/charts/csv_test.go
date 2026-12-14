package charts

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
)

// Rule: the CSV is a line of 12 fixed column names, then one line per point with the moment as
// RFC 3339 and eleven numbers with at most two decimals, an empty field for a gap.
func TestWriteResourceHistory(t *testing.T) {
	measured := func(number float64) Value { return Value{Number: number, IsMeasured: true} }
	for _, period := range monitorrules.Periods {
		start := time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC)
		step := time.Duration(period.PointSeconds) * time.Second
		rows := []ResourceHistoryRow{
			{
				Moment: start, ProcessorPercent: measured(31.256), Load: measured(1.31), MemoryUsedBytes: measured(3328599654.4),
				MemoryTotalBytes: measured(8589934592), SwapUsedBytes: measured(0), SwapTotalBytes: measured(2147483648),
				DiskWaitPercent: measured(1), DiskReadBytesPerSecond: measured(1258291.2), DiskWrittenBytesPerSecond: measured(838860.8),
				NetworkReceivedBytesPerSecond: measured(50000), NetworkSentBytesPerSecond: measured(650000),
			},
			{Moment: start.Add(step)},
		}
		var written bytes.Buffer
		if err := WriteResourceHistory(&written, rows); err != nil {
			t.Fatal(err)
		}
		want := strings.Join([]string{
			"moment,processor_percent,load,memory_used_bytes,memory_total_bytes,swap_used_bytes,swap_total_bytes," +
				"disk_wait_percent,disk_read_bytes_per_second,disk_written_bytes_per_second," +
				"network_received_bytes_per_second,network_sent_bytes_per_second",
			"2026-12-10T09:00:00Z,31.26,1.31,3328599654.4,8589934592,0,2147483648,1,1258291.2,838860.8,50000,650000",
			start.Add(step).Format(time.RFC3339) + ",,,,,,,,,,,",
			"",
		}, "\n")
		if written.String() != want {
			t.Errorf("%s:\n%s\nwant\n%s", period.Name, written.String(), want)
		}
	}
}
