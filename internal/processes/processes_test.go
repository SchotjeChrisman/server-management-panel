package processes

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

var ctx = context.Background()

// fakeRoot answers read_processes with what the test set, after release when the test holds it,
// and records the processes it was asked to stop.
type fakeRoot struct {
	lock      sync.Mutex
	processes rootapi.Processes
	reads     int
	// held, when set, keeps every read from answering until it is closed; started tells the test
	// that a read waits.
	held    chan struct{}
	started chan struct{}
	stops   []rootapi.StopProcessFields
	stopErr error
}

func (root *fakeRoot) ReadProcesses(ctx context.Context) (rootapi.Processes, error) {
	root.lock.Lock()
	held, started := root.held, root.started
	root.reads++
	answer := root.processes
	root.lock.Unlock()
	if held != nil {
		started <- struct{}{}
		<-held
	}
	return answer, nil
}

func (root *fakeRoot) StopProcess(ctx context.Context, fields rootapi.StopProcessFields) ([]string, error) {
	root.lock.Lock()
	defer root.lock.Unlock()
	root.stops = append(root.stops, fields)
	return nil, root.stopErr
}

func (root *fakeRoot) answer(entries []rootapi.ProcessEntry, perUid ...rootapi.UidCount) {
	root.lock.Lock()
	defer root.lock.Unlock()
	root.processes = rootapi.Processes{Entries: entries, ProcessCount: rootapi.ProcessCount{Counted: len(entries), PerUid: perUid}}
}

func (root *fakeRoot) readCount() int {
	root.lock.Lock()
	defer root.lock.Unlock()
	return root.reads
}

// clock is a time the test moves, with the server's uptime moving along.
type clock struct {
	lock   sync.Mutex
	moment time.Time
	uptime time.Duration
}

func (clock *clock) Now() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.moment
}

func (clock *clock) Uptime() (time.Duration, error) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.uptime, nil
}

func (clock *clock) pass(length time.Duration) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.moment = clock.moment.Add(length)
	clock.uptime += length
}

var tenOClock = time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

func newFixture() (*Service, *fakeRoot, *clock) {
	root := &fakeRoot{}
	clock := &clock{moment: tenOClock, uptime: 1000 * time.Second}
	return New(root, clock.Uptime, clock.Now), root, clock
}

// process is an entry of read_processes; start and ticks in clock ticks.
func process(id int64, user string, isAccount bool, start, ticks int64, command string) rootapi.ProcessEntry {
	return rootapi.ProcessEntry{
		ID: id, Start: start, Uid: uidOf[user], User: user, IsPanelAccount: isAccount, Ticks: ticks,
		ResidentBytes: 1000, Command: command,
	}
}

var uidOf = map[string]uint32{"root": 0, "mysql": 110, "alice": 1001, "bob": 1002}

func want(t *testing.T, what string, got, wanted any) {
	t.Helper()
	if !reflect.DeepEqual(got, wanted) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, wanted)
	}
}

func mustShow(t *testing.T, service *Service) Shown {
	t.Helper()
	shown, err := service.Shown(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return shown
}

// Rule: a read is kept 5 seconds; every caller within them takes it, and the next asks anew.
func TestAReadIsKeptFiveSeconds(t *testing.T) {
	t.Parallel()
	service, root, clock := newFixture()
	root.answer([]rootapi.ProcessEntry{process(10, "alice", true, 0, 0, "sleep 100")})
	mustShow(t, service)
	clock.pass(4 * time.Second)
	mustShow(t, service)
	want(t, "the reads within 5 seconds", root.readCount(), 1)
	clock.pass(time.Second)
	mustShow(t, service)
	want(t, "the reads after 5 seconds", root.readCount(), 2)
}

// Rule: one read at a time; a look that comes while a page's read runs waits for it and takes
// its answer, without asking the root service a second time.
func TestALookDuringAPageReadTakesItsAnswer(t *testing.T) {
	t.Parallel()
	service, root, _ := newFixture()
	root.answer([]rootapi.ProcessEntry{process(10, "alice", true, 0, 0, "sleep 100")})
	root.held, root.started = make(chan struct{}), make(chan struct{})
	shownDone := make(chan Shown)
	go func() {
		shown, _ := service.Shown(ctx)
		shownDone <- shown
	}()
	<-root.started
	lookDone := make(chan Look)
	go func() {
		look, _ := service.LookAt(ctx, tenOClock)
		lookDone <- look
	}()
	// The look waits on the read under way; give it the time to get there before the read ends.
	time.Sleep(50 * time.Millisecond)
	close(root.held)
	shown, look := <-shownDone, <-lookDone
	want(t, "the reads", root.readCount(), 1)
	want(t, "the page's processes", len(shown.Processes), 1)
	want(t, "the look's accounts", len(look.Accounts), 1)
}

// Rule: a page's Processor is the share of one core since the read before, by the seconds between
// the two: a process's ticks now less its ticks then; all its ticks when it started after the
// read before (a pid given out again has another start); nothing for a process the read before
// did not list although it ran then, and nothing without a read before. Running for counts from
// the process's start.
func TestTheShareOfOneCoreBetweenTwoReads(t *testing.T) {
	t.Parallel()
	service, root, clock := newFixture()
	root.answer([]rootapi.ProcessEntry{
		process(10, "alice", true, 50000, 100, "php import.php"),
		process(11, "bob", true, 60000, 300, "old process 11"),
	})
	first := mustShow(t, service)
	want(t, "the shares without a read before", []float64{first.Processes[0].ProcessorPercent, first.Processes[1].ProcessorPercent}, []float64{0, 0})
	want(t, "running for", first.Processes[0].RunningFor, 500*time.Second)
	clock.pass(10 * time.Second)
	afterFirst := int64(100100)
	root.answer([]rootapi.ProcessEntry{
		process(10, "alice", true, 50000, 600, "php import.php"),
		process(11, "bob", true, afterFirst, 200, "new process 11"),
		process(12, "bob", true, afterFirst+10, 50, "started after"),
		process(13, "mysql", false, 1000, 900, "mariadbd"),
	})
	second := mustShow(t, service)
	var shares []float64
	for _, shown := range second.Processes {
		shares = append(shares, shown.ProcessorPercent)
	}
	want(t, "the shares", shares, []float64{50, 20, 5, 0})
}

// Rule: per account and look the processor time, the memory, the written bytes and the PHP workers
// of the processes whose real uid is its own, and the read's count for that uid; a process an
// account named like a pool counts as that account's worker; processes of the system count for
// nobody.
func TestTheLookSumsWhatEachAccountUsed(t *testing.T) {
	t.Parallel()
	service, root, clock := newFixture()
	worker := process(10, "alice", true, 50000, 100, "php-fpm: pool panel-alice.example")
	worker.WrittenBytes = 1000
	root.answer([]rootapi.ProcessEntry{worker, process(20, "root", false, 0, 50, "php-fpm: master process")},
		rootapi.UidCount{Uid: 1001, Processes: 4}, rootapi.UidCount{Uid: 0, Processes: 1})
	if _, err := service.LookAt(ctx, tenOClock); err != nil {
		t.Fatal(err)
	}
	clock.pass(time.Minute)
	worker.Ticks, worker.WrittenBytes = 400, 5000
	named := process(30, "bob", true, 105000, 70, "php-fpm: pool panel-other.example")
	root.answer([]rootapi.ProcessEntry{worker, process(11, "alice", true, 104000, 20, "wp cron"), named, process(20, "root", false, 0, 90, "php-fpm: master process")},
		rootapi.UidCount{Uid: 1001, Processes: 4}, rootapi.UidCount{Uid: 1002, Processes: 1}, rootapi.UidCount{Uid: 0, Processes: 1})
	look, err := service.LookAt(ctx, tenOClock.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the accounts", look.Accounts, []AccountUse{
		{Username: "alice", ProcessorMilliseconds: 3200, MemoryBytes: 2000, Processes: 4, WrittenBytes: 4000, PHPWorkers: 1},
		{Username: "bob", ProcessorMilliseconds: 700, MemoryBytes: 1000, Processes: 1, PHPWorkers: 1},
	})
	want(t, "the processes counted", look.Counted, 4)
	want(t, "the pools", look.Pools, map[Pool]int{{Username: "alice", Domain: "alice.example"}: 1, {Username: "bob", Domain: "other.example"}: 1})
}

// Rule: a worker of a pool is a process of a panel account whose command line is "php-fpm: pool
// panel-<domain>", padded or not; the pool is named with the account that runs it, so a line an
// account wrote itself names no other account's pool.
func TestPoolOf(t *testing.T) {
	t.Parallel()
	taken := map[string]rootapi.ProcessEntry{
		"shop.example.org": process(10, "shopco", true, 0, 0, "php-fpm: pool panel-shop.example.org"),
		"padded":           process(11, "shopco", true, 0, 0, "php-fpm: pool panel-shop.example.org   "),
	}
	for what, entry := range taken {
		if pool, isWorker := PoolOf(entry); !isWorker || pool != (Pool{Username: "shopco", Domain: "shop.example.org"}) {
			t.Errorf("%s: PoolOf = %+v, %v", what, pool, isWorker)
		}
	}
	refused := map[string]rootapi.ProcessEntry{
		"the master":         process(20, "root", false, 0, 0, "php-fpm: master process (/etc/php/8.5/fpm/php-fpm.conf)"),
		"of the system":      process(21, "www-data", false, 0, 0, "php-fpm: pool panel-shop.example.org"),
		"no domain":          process(22, "shopco", true, 0, 0, "php-fpm: pool panel-"),
		"a path in the name": process(23, "shopco", true, 0, 0, "php-fpm: pool panel-../etc"),
		"another command":    process(24, "shopco", true, 0, 0, "php import.php"),
	}
	for what, entry := range refused {
		if pool, isWorker := PoolOf(entry); isWorker {
			t.Errorf("%s: taken as a worker of %+v", what, pool)
		}
	}
}

// Rule: the look compares with the read the look before used and with no other, so five pages
// shown between two looks leave the look the whole minute's processor time.
func TestPagesBetweenTwoLooksLeaveTheLookItsMinute(t *testing.T) {
	t.Parallel()
	service, root, clock := newFixture()
	busy := process(10, "alice", true, 50000, 0, "php import.php")
	root.answer([]rootapi.ProcessEntry{busy})
	if _, err := service.LookAt(ctx, tenOClock); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		clock.pass(10 * time.Second)
		busy.Ticks += 1000
		root.answer([]rootapi.ProcessEntry{busy})
		mustShow(t, service)
	}
	clock.pass(10 * time.Second)
	busy.Ticks += 1000
	root.answer([]rootapi.ProcessEntry{busy})
	look, err := service.LookAt(ctx, tenOClock.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	want(t, "the processor time of the minute", look.Accounts[0].ProcessorMilliseconds, int64(60000))
}

// Rule: a busy process used 90 % or more of one core in each of 10 looks in a row: not at 9, at
// 10 with the look it began at; a calmer look starts the count anew.
func TestABusyProcessTakesTenLooksInARow(t *testing.T) {
	t.Parallel()
	service, root, clock := newFixture()
	busy := process(48213, "alice", true, 50000, 0, "php import.php")
	idle := process(1204, "mysql", false, 0, 0, "mariadbd")
	lookAt := func(minute int, ticksBusy, ticksIdle int64) Look {
		t.Helper()
		busy.Ticks += ticksBusy
		idle.Ticks += ticksIdle
		root.answer([]rootapi.ProcessEntry{busy, idle})
		look, err := service.LookAt(ctx, tenOClock.Add(time.Duration(minute)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		clock.pass(time.Minute)
		return look
	}
	lookAt(0, 0, 0)
	for minute := 1; minute <= 9; minute++ {
		if look := lookAt(minute, 5400, 5300); len(look.Busy) > 0 {
			t.Fatalf("busy after %d looks: %v", minute, look.Busy)
		}
	}
	look := lookAt(10, 5400, 5300)
	want(t, "the busy process at 10 looks", look.Busy, []BusyProcess{{ID: 48213, User: "alice", Username: "alice", Began: tenOClock.Add(time.Minute)}})
	if look := lookAt(11, 5300, 0); len(look.Busy) != 0 {
		t.Errorf("a process at 88 %% is still busy: %v", look.Busy)
	}
}

// Rule: the account of a stop comes from the newest read; the root service is asked with its pid
// and start; a process that is gone answers ErrNotRunning; the read after a stop is asked anew.
func TestStoppingAProcessOfAnAccount(t *testing.T) {
	t.Parallel()
	service, root, _ := newFixture()
	root.answer([]rootapi.ProcessEntry{process(10, "alice", true, 500, 0, "sleep 100"), process(20, "mysql", false, 0, 0, "mariadbd")})
	if username, isListed := service.AccountOf(monitorrules.Process{ID: 10, Start: 500}); isListed {
		t.Errorf("a process was listed before any read, as %q", username)
	}
	mustShow(t, service)
	for _, test := range []struct {
		process  monitorrules.Process
		username string
		isListed bool
	}{
		{monitorrules.Process{ID: 10, Start: 500}, "alice", true},
		{monitorrules.Process{ID: 10, Start: 501}, "", false},
		{monitorrules.Process{ID: 20, Start: 0}, "", true},
	} {
		username, isListed := service.AccountOf(test.process)
		want(t, "the account of a process", []any{username, isListed}, []any{test.username, test.isListed})
	}
	if err := service.Stop(ctx, "alice", monitorrules.Process{ID: 10, Start: 500}, nil); err != nil {
		t.Fatal(err)
	}
	want(t, "the stop asked", root.stops, []rootapi.StopProcessFields{{Username: "alice", ID: 10, Start: 500}})
	mustShow(t, service)
	want(t, "the reads", root.readCount(), 2)
	root.stopErr = &rootapi.RefusedError{Reason: rootapi.CodeMissing}
	if err := service.Stop(ctx, "alice", monitorrules.Process{ID: 10, Start: 500}, nil); !errors.Is(err, ErrNotRunning) {
		t.Errorf("a gone process answered %v", err)
	}
}
