package logparse

import (
	"strconv"
	"strings"
)

// ProcessStat is what the root service takes from /proc/<pid>/stat: whether the process has
// ended and waits for its parent to take its exit status (a zombie), its parent, the clock ticks
// it used in user and kernel mode together, its start in clock ticks since the server started,
// and its resident pages.
type ProcessStat struct {
	HasEnded      bool
	Parent        int64
	Ticks         int64
	Start         int64
	ResidentPages int64
}

// The fields of stat counted from 1 as proc(5) counts them; the name (field 2) is between the
// first "(" and the last ")", and field 3 is the first after it.
const (
	firstFieldAfterName = 3
	stateField          = 3
	parentField         = 4
	userTicksField      = 14
	kernelTicksField    = 15
	startField          = 22
	residentPagesField  = 24
)

// ParseProcessStat reads a process's stat. The process named itself, and its name can hold spaces
// and parentheses ("a) R 1 (b"), so the fields are counted from the last ")" of the line.
func ParseProcessStat(text string) (ProcessStat, bool) {
	text = strings.TrimSuffix(text, "\n")
	nameEnd := strings.LastIndexByte(text, ')')
	if isTooLong(text) || !strings.Contains(text, "(") || nameEnd < 0 {
		return ProcessStat{}, false
	}
	afterName, isSpaced := strings.CutPrefix(text[nameEnd+1:], " ")
	fields := strings.Split(afterName, " ")
	if !isSpaced || len(fields) <= residentPagesField-firstFieldAfterName {
		return ProcessStat{}, false
	}
	field := func(number int) (int64, bool) { return parseCount(fields[number-firstFieldAfterName]) }
	parent, isParent := field(parentField)
	userTicks, isUserTicks := field(userTicksField)
	kernelTicks, isKernelTicks := field(kernelTicksField)
	start, isStart := field(startField)
	residentPages, isResident := field(residentPagesField)
	if !isParent || !isUserTicks || !isKernelTicks || !isStart || !isResident {
		return ProcessStat{}, false
	}
	state := fields[stateField-firstFieldAfterName]
	return ProcessStat{
		HasEnded: state == zombieState || state == deadState,
		Parent:   parent, Ticks: userTicks + kernelTicks, Start: start, ResidentPages: residentPages,
	}, true
}

// The states of a process that has ended.
const (
	zombieState = "Z"
	deadState   = "X"
)

const realUidPrefix = "Uid:"

// ParseRealUid reads the real uid from a process's status: the first number of the line "Uid:",
// tabs between its four numbers.
func ParseRealUid(status string) (uint32, bool) {
	for line := range strings.Lines(status) {
		numbers, isUidLine := strings.CutPrefix(strings.TrimSuffix(line, "\n"), realUidPrefix)
		if !isUidLine {
			continue
		}
		fields := strings.Fields(numbers)
		if len(fields) == 0 || !hasOnly(fields[0], digits) {
			return 0, false
		}
		uid, err := strconv.ParseUint(fields[0], 10, 32)
		return uint32(uid), err == nil
	}
	return 0, false
}

const writtenBytesPrefix = "write_bytes: "

// ParseWrittenBytes reads write_bytes from a process's io.
func ParseWrittenBytes(io string) (int64, bool) {
	for line := range strings.Lines(io) {
		if count, isCount := strings.CutPrefix(strings.TrimSuffix(line, "\n"), writtenBytesPrefix); isCount {
			return parseCount(count)
		}
	}
	return 0, false
}
