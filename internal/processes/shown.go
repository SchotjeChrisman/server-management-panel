package processes

import (
	"context"
	"time"

	"serverpanel/internal/rootapi"
)

// Shown is the newest read as the pages show it.
type Shown struct {
	Processes []Process
	// Counted is how many processes the read counted, more than it lists when it found more
	// than monitorrules.MaxListedProcesses; PerUid counts them per real uid, the most first.
	Counted int
	PerUid  []rootapi.UidCount
	// Pools counts the workers of each PHP pool that has any.
	Pools map[Pool]int
}

// Process is one listed process with what it used: ProcessorPercent is its share of one core
// since the read before, and RunningFor how long it had run at the read.
type Process struct {
	rootapi.ProcessEntry
	ProcessorPercent float64
	RunningFor       time.Duration
}

// Shown reads the processes, kept as Read keeps them, each compared with the read kept before.
func (service *Service) Shown(ctx context.Context) (Shown, error) {
	reading, err := service.Read(ctx)
	if err != nil {
		return Shown{}, err
	}
	used := reading.usedSince(reading.before)
	seconds := reading.secondsSince(reading.before)
	shown := Shown{Processes: make([]Process, len(reading.Entries)), Counted: reading.Counted, PerUid: reading.PerUid, Pools: PoolWorkers(reading.Entries)}
	for position, entry := range reading.Entries {
		shown.Processes[position] = Process{
			ProcessEntry:     entry,
			ProcessorPercent: coreShare(used[processOf(entry)].ticks, seconds),
			RunningFor:       max(0, reading.Uptime-durationOfTicks(entry.Start)),
		}
	}
	return shown, nil
}
