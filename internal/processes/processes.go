// Package processes keeps what runs on the server, as the root service's read_processes reads it:
// a read is kept 5 seconds and asked one at a time, so every viewer of the Processes pages and the
// look every minute cost one read between them. From two reads it works out how much processor
// time each process used; it sums what the panel accounts use for the look, counts the busy
// processes, and stops a process of an account.
//
// Where what is:
//
//	processes.go  the service and what it reaches through the program
//	read.go       the kept read, one at a time
//	shown.go      the processes as the pages show them, with their share of one core
//	look.go       the look's sums per account and the busy processes
//	stop.go       stopping a process of an account
package processes

import (
	"context"
	"sync"
	"time"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// RootService is what the package asks of the root service.
type RootService interface {
	ReadProcesses(ctx context.Context) (rootapi.Processes, error)
	StopProcess(ctx context.Context, fields rootapi.StopProcessFields) ([]string, error)
}

// Service keeps the last reads and the look's counts.
type Service struct {
	rootService RootService
	// uptime reads how long the server has run, which a process's start is counted from.
	uptime func() (time.Duration, error)
	now    func() time.Time

	lock sync.Mutex
	// kept is the newest read; nil before the first. mustReadAgain says it no longer stands,
	// because a process of it was stopped since.
	kept          *Reading
	mustReadAgain bool
	// running is the read under way; nil while none runs.
	running *flight

	// lookBefore and busyRuns belong to the goroutine of the look alone.
	lookBefore *Reading
	busyRuns   map[monitorrules.Process]busyRun
}

// New returns the service.
func New(rootService RootService, uptime func() (time.Duration, error), now func() time.Time) *Service {
	return &Service{rootService: rootService, uptime: uptime, now: now, busyRuns: map[monitorrules.Process]busyRun{}}
}

// processOf names an entry's process by its two numbers.
func processOf(entry rootapi.ProcessEntry) monitorrules.Process {
	return monitorrules.Process{ID: entry.ID, Start: entry.Start}
}
