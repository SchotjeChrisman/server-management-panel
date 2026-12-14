package logparse

import (
	"strings"
)

// WebWorkers are the web server's workers that answer a request now and those that wait for one.
type WebWorkers struct {
	Busy int64
	Idle int64
}

const (
	busyWorkersName       = "BusyWorkers"
	idleWorkersName       = "IdleWorkers"
	maxRequestWorkersName = "MaxRequestWorkers"
)

// ParseServerStatus reads the answer of Apache's status page asked with "?auto": lines of a name,
// ": " and a value, among them "BusyWorkers: 1" and "IdleWorkers: 49". An answer without both
// counts is no answer.
func ParseServerStatus(answer string) (WebWorkers, bool) {
	var workers WebWorkers
	var hasBusy, hasIdle bool
	for line := range strings.Lines(answer) {
		name, value, hasValue := strings.Cut(strings.TrimRight(line, "\r\n"), ": ")
		if !hasValue || isTooLong(line) {
			continue
		}
		switch name {
		case busyWorkersName:
			workers.Busy, hasBusy = parseCount(value)
		case idleWorkersName:
			workers.Idle, hasIdle = parseCount(value)
		}
	}
	return workers, hasBusy && hasIdle
}

// ParseMaxRequestWorkers reads the number of the line "MaxRequestWorkers <number>" of Apache's
// mpm_event.conf, which may stand indented inside its IfModule. A file without such a line, or
// with a commented one alone, has no number.
func ParseMaxRequestWorkers(file string) (int64, bool) {
	for line := range strings.Lines(file) {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != maxRequestWorkersName || isTooLong(line) {
			continue
		}
		return parseCount(fields[1])
	}
	return 0, false
}
