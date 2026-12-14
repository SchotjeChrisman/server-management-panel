package monitorrules

import "errors"

const (
	// MinProcessID leaves out 1, the system's first process, which no account runs.
	MinProcessID = 2
	// MaxProcessID is the kernel's highest pid_max.
	MaxProcessID = 4194304
)

var errNoProcess = errors.New("This is not a process of this server.")

// Process names one process: its pid and its start, the clock ticks since the server started
// (field 22 of /proc/<pid>/stat). A pid is given out again, a pid with its start is not.
type Process struct {
	ID    int64
	Start int64
}

// ParseProcess reads a process's two numbers as a form sends them: a pid from 2 to 4194304 and a
// start from 0 to 9223372036854775807, each in decimal digits without sign, space or leading
// zero.
func ParseProcess(idText, startText string) (Process, error) {
	id, isID := parseWhole(idText)
	start, isStart := parseWhole(startText)
	if !isID || !isStart {
		return Process{}, errNoProcess
	}
	process := Process{ID: id, Start: start}
	return process, process.Check()
}

// Check is the rule of a process's two numbers that came as numbers, in a request to the root
// service.
func (process Process) Check() error {
	if process.ID < MinProcessID || process.ID > MaxProcessID || process.Start < 0 {
		return errNoProcess
	}
	return nil
}
