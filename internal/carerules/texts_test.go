package carerules

import (
	"testing"
	"time"
)

// Rule: a size is whole megabytes below one gigabyte, otherwise gigabytes with one decimal
// without a ".0", both rounded down; with a limit "<size> of <limit>".
func TestSizeText(t *testing.T) {
	tests := map[int64]string{
		0:                          "0 MB",
		BytesPerMegabyte - 1:       "0 MB",
		640 * BytesPerMegabyte:     "640 MB",
		BytesPerGigabyte - 1:       "1023 MB",
		BytesPerGigabyte:           "1 GB",
		BytesPerGigabyte * 13 / 10: "1.2 GB",
		BytesPerGigabyte*13/10 + 1: "1.3 GB",
		BytesPerGigabyte*2 - 1:     "1.9 GB",
		38 * BytesPerGigabyte:      "38 GB",
		38*BytesPerGigabyte + 1:    "38 GB",
		1 << 62:                    "4294967296 GB",
	}
	for bytes, want := range tests {
		if got := SizeText(bytes); got != want {
			t.Errorf("SizeText(%d) = %q, want %q", bytes, got, want)
		}
	}
	if got := SizeOfLimitText(BytesPerGigabyte*184/10+1, 51200); got != "18.4 GB of 50 GB" {
		t.Errorf("SizeOfLimitText = %q, want 18.4 GB of 50 GB", got)
	}
	if got := SizeOfLimitText(0, 500); got != "0 MB of 500 MB" {
		t.Errorf("SizeOfLimitText = %q, want 0 MB of 500 MB", got)
	}
}

// Rule: a length of time is written in its largest unit, and the uptime in two.
func TestDurationTexts(t *testing.T) {
	day := 24 * time.Hour
	tests := []struct {
		length           time.Duration
		duration, uptime string
	}{
		{0, "0 minutes", "0 minutes"},
		{59 * time.Second, "0 minutes", "0 minutes"},
		{time.Minute, "1 minute", "1 minute"},
		{12*time.Minute + 59*time.Second, "12 minutes", "12 minutes"},
		{time.Hour, "1 hour", "1 hour"},
		{6*time.Hour + 12*time.Minute, "6 hours", "6 hours, 12 minutes"},
		{6*time.Hour + 30*time.Second, "6 hours", "6 hours"},
		{day + time.Hour, "1 day", "1 day, 1 hour"},
		{41*day + 6*time.Hour + 59*time.Minute, "41 days", "41 days, 6 hours"},
		{41*day + 59*time.Minute, "41 days", "41 days"},
	}
	for _, test := range tests {
		if got := DurationText(test.length); got != test.duration {
			t.Errorf("DurationText(%v) = %q, want %q", test.length, got, test.duration)
		}
		if got := UptimeText(test.length); got != test.uptime {
			t.Errorf("UptimeText(%v) = %q, want %q", test.length, got, test.uptime)
		}
	}
}
