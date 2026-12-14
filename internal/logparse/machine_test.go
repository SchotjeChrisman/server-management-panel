package logparse

import (
	"maps"
	"testing"
)

// Rule: the first line of /proc/stat is "cpu", then figures; the first eight are added up, the
// fourth is idle and the fifth waiting for the disk.
func TestParseCPUTimes(t *testing.T) {
	taken := map[string]CPUTimes{
		// Seen on Ubuntu 26.04, kernel 7.0.
		"cpu  60856858 8412 11188042 407747417 4540583 0 818659 38973 0 0": {
			All: 60856858 + 8412 + 11188042 + 407747417 + 4540583 + 0 + 818659 + 38973, Idle: 407747417, DiskWait: 4540583},
		"cpu  99913860 1699319 16198024 503897112 6400213 0 1101540 54187 0 0\n": {
			All: 99913860 + 1699319 + 16198024 + 503897112 + 6400213 + 0 + 1101540 + 54187, Idle: 503897112, DiskWait: 6400213},
		"cpu  1 2 3 4 5 6 7 8": {All: 36, Idle: 4, DiskWait: 5},
	}
	for line, want := range taken {
		if got, isLine := ParseCPUTimes(line); !isLine || got != want {
			t.Errorf("ParseCPUTimes(%q) = %+v, %v; want %+v", line, got, isLine, want)
		}
	}
	refused := map[string]string{
		"one processor's line": "cpu0 16231654 270124 2713910 84197844 1098938 0 570198 9373 0 0",
		"seven figures":        "cpu  1 2 3 4 5 6 7",
		"a sign":               "cpu  1 2 3 -4 5 6 7 8",
		"a word":               "cpu  1 2 3 four 5 6 7 8",
		"another line":         "intr 7422821602 124 9 0 0 0 0 3",
		"nothing":              "",
	}
	for what, line := range refused {
		if got, isLine := ParseCPUTimes(line); isLine {
			t.Errorf("%s: taken as %+v, want it skipped", what, got)
		}
	}
}

// Rule: a line of /proc/diskstats names its device in field 3 and counts the sectors read in
// field 6 and written in field 10.
func TestParseDiskStats(t *testing.T) {
	taken := map[string]DiskStats{
		// Seen on Ubuntu 26.04, kernel 7.0.
		"   8       0 sda 302338001 51649199 89689254373 1109133355 68775958 96745496 8118621427 114619115 0 45348338 1246093242 61084 0 29437640 283438 16551473 22057332": {
			Name: "sda", SectorsRead: 89689254373, SectorsWritten: 8118621427},
		" 252       0 dm-0 333211554 0 89688438166 1135427102 164642781 0 8118313795 380536264 0 52654211 1516246623 61047 0 25840016 283257 0 0": {
			Name: "dm-0", SectorsRead: 89688438166, SectorsWritten: 8118313795},
		"8 0 sda 1 2 3 4 5 6 7": {Name: "sda", SectorsRead: 3, SectorsWritten: 7},
	}
	for line, want := range taken {
		if got, isLine := ParseDiskStats(line); !isLine || got != want {
			t.Errorf("ParseDiskStats(%q) = %+v, %v; want %+v", line, got, isLine, want)
		}
	}
	refused := map[string]string{
		"nine fields":           "8 0 sda 1 2 3 4 5 6",
		"a sign":                "8 0 sda 1 2 -3 4 5 6 7",
		"a word for the writes": "8 0 sda 1 2 3 4 5 6 seven",
		"nothing":               "",
	}
	for what, line := range refused {
		if got, isLine := ParseDiskStats(line); isLine {
			t.Errorf("%s: taken as %+v, want it skipped", what, got)
		}
	}
}

// Rule: /proc/meminfo gives figures in kibibytes by name; a line of another form is left out.
func TestParseMeminfo(t *testing.T) {
	text := "MemTotal:       31812772 kB\nMemAvailable:   18799044 kB\nSwapTotal:       8388604 kB\n" +
		"SwapFree:          21796 kB\nHugePages_Total:       0\nBroken:        -5 kB\nNoFigure: kB\n"
	want := map[string]int64{"MemTotal": 31812772, "MemAvailable": 18799044, "SwapTotal": 8388604, "SwapFree": 21796}
	if got := ParseMeminfo(text); !maps.Equal(got, want) {
		t.Errorf("ParseMeminfo = %v, want %v", got, want)
	}
}
