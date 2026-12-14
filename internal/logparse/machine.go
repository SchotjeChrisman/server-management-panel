package logparse

import (
	"strconv"
	"strings"
)

// CPUTimes is what the first line of /proc/stat counts since the server started, in clock ticks:
// All is the sum of its first eight figures (user, nice, system, idle, iowait, irq, softirq and
// steal), Idle and DiskWait the fourth and the fifth of them. Guest time is in user time already.
type CPUTimes struct {
	All      uint64
	Idle     uint64
	DiskWait uint64
}

// The figures of the cpu line, counted from 0 after the word "cpu".
const (
	idleFigure     = 3
	diskWaitFigure = 4
	countedFigures = 8
	cpuLinePrefix  = "cpu "
)

// ParseCPUTimes reads the first line of /proc/stat ("cpu  60856858 8412 11188042 407747417
// 4540583 0 818659 38973 0 0"). A line that is not the sum line of every processor, or has fewer
// than eight whole figures, is no line.
func ParseCPUTimes(line string) (CPUTimes, bool) {
	figures, isSumLine := strings.CutPrefix(strings.TrimSuffix(line, "\n"), cpuLinePrefix)
	fields := strings.Fields(figures)
	if isTooLong(line) || !isSumLine || len(fields) < countedFigures {
		return CPUTimes{}, false
	}
	var times CPUTimes
	for position, field := range fields[:countedFigures] {
		ticks, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return CPUTimes{}, false
		}
		times.All += ticks
		switch position {
		case idleFigure:
			times.Idle = ticks
		case diskWaitFigure:
			times.DiskWait = ticks
		}
	}
	return times, true
}

// DiskStats is what a line of /proc/diskstats counts for one block device since the server
// started: its name and the sectors of 512 bytes it read and wrote.
type DiskStats struct {
	Name           string
	SectorsRead    uint64
	SectorsWritten uint64
}

// The fields of a line of /proc/diskstats counted from 1, as the kernel's iostats document
// counts them.
const (
	diskNameField         = 3
	sectorsReadField      = 6
	sectorsWrittenField   = 10
	firstFieldCountedFrom = 1
)

// ParseDiskStats reads a line of /proc/diskstats ("   8       0 sda 302338001 51649199
// 89689254373 ..."): the device's name and the sectors it read and wrote.
func ParseDiskStats(line string) (DiskStats, bool) {
	fields := strings.Fields(line)
	if isTooLong(line) || len(fields) < sectorsWrittenField {
		return DiskStats{}, false
	}
	read, readErr := strconv.ParseUint(fields[sectorsReadField-firstFieldCountedFrom], 10, 64)
	written, writtenErr := strconv.ParseUint(fields[sectorsWrittenField-firstFieldCountedFrom], 10, 64)
	if readErr != nil || writtenErr != nil {
		return DiskStats{}, false
	}
	return DiskStats{Name: fields[diskNameField-firstFieldCountedFrom], SectorsRead: read, SectorsWritten: written}, true
}

// ParseMeminfo reads /proc/meminfo, lines such as "MemTotal:        8048180 kB", and returns
// the figures counted in kibibytes by their names. A line of another form is left out.
func ParseMeminfo(text string) map[string]int64 {
	kibibytes := map[string]int64{}
	for line := range strings.Lines(text) {
		name, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), ":")
		figure, isKibibytes := strings.CutSuffix(strings.TrimSpace(rest), " kB")
		if number, isCount := parseCount(figure); isKibibytes && isCount {
			kibibytes[name] = number
		}
	}
	return kibibytes
}
