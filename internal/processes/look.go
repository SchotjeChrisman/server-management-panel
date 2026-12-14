package processes

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// Look is what the look every minute writes down of the processes: how many run, what each panel
// account used since the look before, the processes that are busy now, and the workers of each
// PHP pool that has any.
type Look struct {
	Counted  int
	Accounts []AccountUse
	Busy     []BusyProcess
	Pools    map[Pool]int
}

// AccountUse is what the processes of one panel account used: the processor time and the bytes
// written to disk since the look before, the resident memory added up, how many processes it
// runs (the read's own count for its uid, which a cut list does not lower) and how many of them
// are PHP workers. An account that runs nothing has none.
type AccountUse struct {
	Username              string
	ProcessorMilliseconds int64
	MemoryBytes           int64
	Processes             int
	WrittenBytes          int64
	PHPWorkers            int
}

// BusyProcess is a process that used monitorrules.BusyProcessPercent or more of one core in each
// of the last monitorrules.BusyProcessLooks looks. User names its system user as the Processes
// page does; Username is the panel account that runs it, empty for a process of the system; Began
// is the moment of the first of those looks.
type BusyProcess struct {
	ID       int64
	User     string
	Username string
	Began    time.Time
}

// busyRun counts the looks in a row at which a process was busy, from the look at began on.
type busyRun struct {
	looks int
	began time.Time
}

// PHPWorkerPrefix begins the command line of a worker of a panel account's PHP pool.
const PHPWorkerPrefix = "php-fpm: pool panel-"

const millisecondsPerTick = 1000 / monitorrules.ClockTicksPerSecond

// LookAt reads the processes for the look at the moment, kept as Read keeps them, and compares
// them with the read the look before used and with no other, so that what the look writes is the
// time between two looks however many pages were shown in between. Only the goroutine of the look
// calls it. The counts of busy looks live in memory, so a restart of the panel begins them anew.
func (service *Service) LookAt(ctx context.Context, moment time.Time) (Look, error) {
	reading, err := service.Read(ctx)
	if err != nil {
		return Look{}, err
	}
	earlier := service.lookBefore
	service.lookBefore = reading
	used := reading.usedSince(earlier)
	return Look{
		Counted:  reading.Counted,
		Accounts: accountUses(reading, used),
		Busy:     service.countBusy(reading, used, reading.secondsSince(earlier), moment),
		Pools:    PoolWorkers(reading.Entries),
	}, nil
}

// Pool is a domain's PHP pool as the workers of one panel account name it. The command line is
// the account's to set, so a pool counts for a domain only where the domain is that account's,
// which the caller checks.
type Pool struct {
	Username string
	Domain   string
}

// PoolOf is the pool a process is a worker of: a process of a panel account whose command line is
// "php-fpm: pool panel-<domain>". PHP-FPM pads the line with NUL bytes, which the read writes as
// spaces.
func PoolOf(entry rootapi.ProcessEntry) (pool Pool, isWorker bool) {
	domain, isPHP := strings.CutPrefix(entry.Command, PHPWorkerPrefix)
	domain = strings.TrimRight(domain, " ")
	if !entry.IsPanelAccount || !isPHP || siterules.CheckDomain(domain) != nil {
		return Pool{}, false
	}
	return Pool{Username: entry.User, Domain: domain}, true
}

// PoolWorkers counts the workers of each pool among the entries.
func PoolWorkers(entries []rootapi.ProcessEntry) map[Pool]int {
	workers := map[Pool]int{}
	for _, entry := range entries {
		if pool, isWorker := PoolOf(entry); isWorker {
			workers[pool]++
		}
	}
	return workers
}

// accountUses sums the listed processes of each panel account by its real uid, in the order of
// the usernames.
func accountUses(reading *Reading, used map[monitorrules.Process]usage) []AccountUse {
	byUid := map[uint32]*AccountUse{}
	for _, entry := range reading.Entries {
		if !entry.IsPanelAccount {
			continue
		}
		use, isCounted := byUid[entry.Uid]
		if !isCounted {
			use = &AccountUse{Username: entry.User}
			byUid[entry.Uid] = use
		}
		usedByProcess := used[processOf(entry)]
		use.ProcessorMilliseconds += usedByProcess.ticks * millisecondsPerTick
		use.WrittenBytes += usedByProcess.writtenBytes
		use.MemoryBytes += entry.ResidentBytes
		if strings.HasPrefix(entry.Command, PHPWorkerPrefix) {
			use.PHPWorkers++
		}
	}
	for _, count := range reading.PerUid {
		if use, isCounted := byUid[count.Uid]; isCounted {
			use.Processes = count.Processes
		}
	}
	uses := make([]AccountUse, 0, len(byUid))
	for _, use := range byUid {
		uses = append(uses, *use)
	}
	slices.SortFunc(uses, func(one, other AccountUse) int { return cmp.Compare(one.Username, other.Username) })
	return uses
}

// countBusy counts, for each process, the looks in a row at which it used the busy share of one
// core, and answers those that reached the number of looks. A process that is gone or calmer
// starts again from nothing.
func (service *Service) countBusy(reading *Reading, used map[monitorrules.Process]usage, seconds float64, moment time.Time) []BusyProcess {
	runs := map[monitorrules.Process]busyRun{}
	var busy []BusyProcess
	for _, entry := range reading.Entries {
		process := processOf(entry)
		if coreShare(used[process].ticks, seconds) < monitorrules.BusyProcessPercent {
			continue
		}
		run := service.busyRuns[process]
		if run.looks == 0 {
			run.began = moment
		}
		run.looks++
		runs[process] = run
		if run.looks >= monitorrules.BusyProcessLooks {
			busy = append(busy, BusyProcess{ID: entry.ID, User: UserOf(entry), Username: accountOf(entry), Began: run.began})
		}
	}
	service.busyRuns = runs
	return busy
}

// UserOf names a process's system user as the Processes page does: its name, or its uid when the
// name does not follow the page's rule.
func UserOf(entry rootapi.ProcessEntry) string {
	if entry.User == "" {
		return strconv.FormatUint(uint64(entry.Uid), 10)
	}
	return entry.User
}

// accountOf is the panel account that runs a process; empty for a process of the system.
func accountOf(entry rootapi.ProcessEntry) string {
	if !entry.IsPanelAccount {
		return ""
	}
	return entry.User
}
