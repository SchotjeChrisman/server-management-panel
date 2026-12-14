package processes

import (
	"context"
	"errors"
	"time"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// keptFor is how long a read is answered again rather than asked anew.
const keptFor = 5 * time.Second

// Reading is one answer of read_processes with the moment it came and how long the server had
// run then.
type Reading struct {
	Moment time.Time
	Uptime time.Duration
	rootapi.Processes
	// before is the read kept before this one, without its own before; nil when there was none.
	// A page compares with it.
	before *Reading
}

// flight is a read under way; done is closed when reading or err is set.
type flight struct {
	done    chan struct{}
	reading *Reading
	err     error
}

// Read answers the kept read while it is younger than 5 seconds and no process of it was stopped
// since. Otherwise it asks the root
// service, one read at a time: a caller that comes while a read runs waits for that read and
// takes its answer, so a page shown during the look never meets the root service's "busy".
func (service *Service) Read(ctx context.Context) (*Reading, error) {
	service.lock.Lock()
	if kept := service.kept; kept != nil && !service.mustReadAgain && service.now().Sub(kept.Moment) < keptFor {
		service.lock.Unlock()
		return kept, nil
	}
	if service.running == nil {
		service.running = &flight{done: make(chan struct{})}
		// The read is everybody's who waits for it, so the first caller's end does not end it.
		go service.read(context.WithoutCancel(ctx), service.running)
	}
	running := service.running
	service.lock.Unlock()
	select {
	case <-running.done:
		return running.reading, running.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// read asks the root service and keeps what it answered.
func (service *Service) read(ctx context.Context, running *flight) {
	processes, err := service.rootService.ReadProcesses(ctx)
	uptime, uptimeErr := service.uptime()
	err = errors.Join(err, uptimeErr)
	service.lock.Lock()
	if err == nil {
		running.reading = &Reading{Moment: service.now(), Uptime: uptime, Processes: processes, before: service.kept.withoutBefore()}
		service.kept = running.reading
		service.mustReadAgain = false
	}
	running.err = err
	service.running = nil
	service.lock.Unlock()
	close(running.done)
}

// withoutBefore is a copy of the reading that forgets the one before it, so that only two reads
// are ever held.
func (reading *Reading) withoutBefore() *Reading {
	if reading == nil {
		return nil
	}
	copied := *reading
	copied.before = nil
	return &copied
}

// usage is what a process used between two reads.
type usage struct {
	ticks        int64
	writtenBytes int64
}

// usedSince works out what each process of the reading used since an earlier read: its ticks and
// written bytes now less those then; all of them when it started after the earlier read; nothing
// without an earlier read, or when the earlier read did not list a process that ran then.
func (reading *Reading) usedSince(earlier *Reading) map[monitorrules.Process]usage {
	used := make(map[monitorrules.Process]usage, len(reading.Entries))
	if earlier == nil {
		return used
	}
	then := make(map[monitorrules.Process]rootapi.ProcessEntry, len(earlier.Entries))
	for _, entry := range earlier.Entries {
		then[processOf(entry)] = entry
	}
	earlierTicks := ticksOf(earlier.Uptime)
	for _, entry := range reading.Entries {
		process := processOf(entry)
		before, wasListed := then[process]
		switch {
		case wasListed:
			used[process] = usage{ticks: max(0, entry.Ticks-before.Ticks), writtenBytes: max(0, entry.WrittenBytes-before.WrittenBytes)}
		case entry.Start >= earlierTicks:
			used[process] = usage{ticks: entry.Ticks, writtenBytes: entry.WrittenBytes}
		}
	}
	return used
}

// secondsSince is the time between an earlier read and this one.
func (reading *Reading) secondsSince(earlier *Reading) float64 {
	if earlier == nil {
		return 0
	}
	return reading.Moment.Sub(earlier.Moment).Seconds()
}

// ticksOf is a length of time in the kernel's clock ticks.
func ticksOf(length time.Duration) int64 {
	return int64(length.Seconds() * monitorrules.ClockTicksPerSecond)
}

// durationOfTicks is a number of clock ticks as a length of time.
func durationOfTicks(ticks int64) time.Duration {
	return time.Duration(ticks) * (time.Second / monitorrules.ClockTicksPerSecond)
}

// coreShare is the share of one core, in per cent, that ticks are of the seconds between two
// reads; 0 without seconds between them.
func coreShare(ticks int64, seconds float64) float64 {
	if seconds <= 0 {
		return 0
	}
	return float64(ticks) / (seconds * monitorrules.ClockTicksPerSecond) * 100
}
