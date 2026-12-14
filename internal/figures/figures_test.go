package figures

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/charts"
	"serverpanel/internal/logparse"
	"serverpanel/internal/mailqueue"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/processes"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// clock is a time the test moves.
type clock struct {
	lock   sync.Mutex
	moment time.Time
}

func (clock *clock) Now() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.moment
}

func (clock *clock) set(moment time.Time) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.moment = moment
}

// machine is what a look reads, written as the kernel writes it.
type machine struct {
	// cpu is the first eight figures of /proc/stat's first line.
	cpu [8]uint64
	// sectors are read and written by sda, the one disk; dm-0 and loop0 count the same bytes
	// again and are no disks.
	sectorsRead, sectorsWritten uint64
	network                     Counters
	hasNetwork                  bool
	networkErr                  error
}

func (machine machine) files() fstest.MapFS {
	cpu := machine.cpu
	diskLine := func(name string) string {
		return fmt.Sprintf("   8       0 %s 100 0 %d 0 200 0 %d 0 0 0 0 0 0 0 0 0 0\n", name, machine.sectorsRead, machine.sectorsWritten)
	}
	return fstest.MapFS{
		"proc/stat": {Data: fmt.Appendf(nil, "cpu  %d %d %d %d %d %d %d %d 0 0\ncpu0 1 2 3 4 5 6 7 8 0 0\nintr 1\n",
			cpu[0], cpu[1], cpu[2], cpu[3], cpu[4], cpu[5], cpu[6], cpu[7])},
		"proc/loadavg":           {Data: []byte("1.31 1.28 1.22 2/310 4711\n")},
		"proc/meminfo":           {Data: []byte("MemTotal:        8000000 kB\nMemFree:  100 kB\nMemAvailable:    5000000 kB\nSwapTotal:       2000000 kB\nSwapFree:        1500000 kB\n")},
		"proc/diskstats":         {Data: []byte(diskLine("loop0") + diskLine("sda") + diskLine("dm-0"))},
		"sys/block/sda/device":   {Data: []byte("")},
		"sys/block/dm-0/dm/name": {Data: []byte("ubuntu--vg-root\n")},
		"sys/block/loop0/size":   {Data: []byte("0\n")},
	}
}

type fixture struct {
	t        *testing.T
	database *sql.DB
	clock    *clock
	files    fstest.MapFS
	machine  machine
	// processes is what the next look reads of the processes, or processesErr.
	processes    processes.Look
	processesErr error
	// visitLogs are the sites' logs the next look reads, or visitLogsErr.
	visitLogs    []VisitLog
	visitLogsErr error
	// webWorkers is what the web server's status page answers, or webWorkersErr.
	webWorkers    logparse.WebWorkers
	webWorkersErr error
	// databaseServer is what the database server answers, or databaseErr.
	databaseServer rootapi.DatabaseStatus
	databaseErr    error
	// fileSystems and diskHealth are what the next hourly look reads, or their errors.
	fileSystems    []rootapi.FileSystem
	fileSystemsErr error
	diskHealth     rootapi.DiskHealth
	diskHealthErr  error
	// mail is what the next look reads of the mail from the place it is handed in mailFrom, or
	// mailErr; holds records every list the looks hand to be held.
	mail     mailqueue.Look
	mailErr  error
	mailFrom []rootapi.MailLogFields
	holds    []heldLists
	holdErr  error
	// journal is what the reads of the sign-ins answer per service, one answer per read, the
	// last one again when they run out; journalErr fails a service's reads; sinces records the
	// moments the reads asked from. noted and signedIn record what the looks handed over.
	journal    map[string][]rootapi.SignIns
	journalErr map[string]error
	sinces     map[string][]int64
	noted      map[string][]rootapi.SignInFailure
	signedIn   []rootapi.SignedIn
	service    *Service
}

// processesCounted is how many processes the looks of a test count unless it says otherwise.
const processesCounted = 187

var zone = time.FixedZone("CET", 3600)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := accounts.NewStore(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, sites.Schema, Schema); err != nil {
		t.Fatal(err)
	}
	fixture := &fixture{t: t, database: database, clock: &clock{moment: time.Date(2026, 12, 11, 10, 0, 37, 0, zone)}}
	fixture.processes = processes.Look{Counted: processesCounted}
	fixture.webWorkers = logparse.WebWorkers{Busy: 1, Idle: 49}
	fixture.databaseErr = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	fixture.journal, fixture.journalErr = map[string][]rootapi.SignIns{}, map[string]error{}
	fixture.sinces, fixture.noted = map[string][]int64{}, map[string][]rootapi.SignInFailure{}
	fixture.machine = machine{cpu: [8]uint64{1000, 0, 0, 8000, 1000, 0, 0, 0}, hasNetwork: true}
	fixture.files = fixture.machine.files()
	fixture.service = New(database, Reach{
		Machine: fixture.files,
		InterfaceCounters: func(context.Context) (Counters, bool, error) {
			return fixture.machine.network, fixture.machine.hasNetwork, fixture.machine.networkErr
		},
		Processors: 4,
		After:      time.After,
		LookAtProcesses: func(context.Context, time.Time) (processes.Look, error) {
			return fixture.processes, fixture.processesErr
		},
		VisitLogs: func(context.Context) ([]VisitLog, error) { return fixture.visitLogs, fixture.visitLogsErr },
		WebWorkers: func(context.Context) (logparse.WebWorkers, error) {
			return fixture.webWorkers, fixture.webWorkersErr
		},
		ReadDatabaseStatus: func(context.Context) (rootapi.DatabaseStatus, error) {
			return fixture.databaseServer, fixture.databaseErr
		},
		FileSystems: func(context.Context) ([]rootapi.FileSystem, error) {
			return fixture.fileSystems, fixture.fileSystemsErr
		},
		ReadDiskHealth: func(context.Context) (rootapi.DiskHealth, error) {
			return fixture.diskHealth, fixture.diskHealthErr
		},
		LookAtMail: func(_ context.Context, from rootapi.MailLogFields) (mailqueue.Look, error) {
			fixture.mailFrom = append(fixture.mailFrom, from)
			return fixture.mail, fixture.mailErr
		},
		HoldMail: func(_ context.Context, held, newlyHeld []string) error {
			fixture.holds = append(fixture.holds, heldLists{held: held, newlyHeld: newlyHeld})
			return fixture.holdErr
		},
		ReadSignIns: fixture.readSignIns,
		NoteSignInFailures: func(_ context.Context, service string, failures []rootapi.SignInFailure) error {
			fixture.noted[service] = append(fixture.noted[service], failures...)
			return nil
		},
		NoteMailboxSignIns: func(_ context.Context, signedIn []rootapi.SignedIn) error {
			fixture.signedIn = append(fixture.signedIn, signedIn...)
			return nil
		},
	}, fixture.clock.Now)
	return fixture
}

// readSignIns answers the next answer queued for the service; with none queued, nothing after
// the moment asked from.
func (fixture *fixture) readSignIns(_ context.Context, fields rootapi.SignInsFields) (rootapi.SignIns, error) {
	fixture.sinces[fields.Service] = append(fixture.sinces[fields.Service], fields.SinceMicro)
	if err := fixture.journalErr[fields.Service]; err != nil {
		return rootapi.SignIns{}, err
	}
	answers := fixture.journal[fields.Service]
	if len(answers) == 0 {
		return rootapi.SignIns{LastMomentMicro: fields.SinceMicro}, nil
	}
	fixture.journal[fields.Service] = answers[1:]
	return answers[0], nil
}

// lookAt has the machine as it is now read by a look at the moment.
func (fixture *fixture) lookAt(moment time.Time) error {
	fixture.t.Helper()
	for name, file := range fixture.machine.files() {
		if _, isThere := fixture.files[name]; isThere {
			fixture.files[name] = file
		}
	}
	return fixture.service.look(ctx, moment)
}

func (fixture *fixture) mustLookAt(moment time.Time) {
	fixture.t.Helper()
	if err := fixture.lookAt(moment); err != nil {
		fixture.t.Fatal(err)
	}
}

// minute reads the row of a moment; nil for an empty figure.
func (fixture *fixture) minute(moment time.Time) map[Figure]any {
	fixture.t.Helper()
	var figures Figures
	query := "SELECT " + strings.Join(columnsOf(minuteColumn), ", ") + " FROM server_minutes WHERE moment = ?"
	if err := fixture.database.QueryRow(query, moment.Unix()).Scan(targetsOf(&figures)...); err != nil {
		fixture.t.Fatalf("the row of %s: %v", moment, err)
	}
	return shown(figures)
}

// shown keeps the measured figures of a row, so a test names only those.
func shown(figures Figures) map[Figure]any {
	kept := map[Figure]any{}
	for figure, value := range figures {
		if value.Valid {
			kept[Figure(figure)] = value.Int64
		}
	}
	return kept
}

func want(t *testing.T, what string, got, wanted any) {
	t.Helper()
	if !reflect.DeepEqual(got, wanted) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, wanted)
	}
}

var (
	tenOClock = time.Date(2026, 12, 11, 10, 0, 0, 0, zone)
	gauges    = map[Figure]any{
		Load: int64(131), MemoryUsed: int64(3000000 * 1024), MemoryTotal: int64(8000000 * 1024),
		SwapUsed: int64(500000 * 1024), SwapTotal: int64(2000000 * 1024), Processes: int64(processesCounted),
		Requests: int64(0), Errors: int64(0), AnswerMicroseconds: int64(0), RequestsWithTime: int64(0),
		BusyWorkers: int64(1), IdleWorkers: int64(49),
	}
)

func withGauges(figures map[Figure]any) map[Figure]any {
	all := map[Figure]any{}
	for figure, value := range gauges {
		all[figure] = value
	}
	for figure, value := range figures {
		all[figure] = value
	}
	return all
}

// The first look has no reading before it: the figures that stand as read are there, the growths
// are empty.
func TestTheFirstLookHasNoGrowth(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.mustLookAt(tenOClock)
	want(t, "the first row", fixture.minute(tenOClock), gauges)
}

// Rule: processor is the growth of everything but idle and iowait, waiting for the disk that of
// iowait, each of the growth of the first eight figures; disk bytes are the sectors of the names
// with a device entry, 512 bytes each; network the interface's growth; bytes per minute.
func TestTheLookWritesTheGrowthSinceTheLookBefore(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.machine.sectorsRead, fixture.machine.sectorsWritten = 1000, 2000
	fixture.machine.network = Counters{Received: 10000, Sent: 50000}
	fixture.mustLookAt(tenOClock)
	// 6000 ticks: 1500 working (user 1000, system 400, softirq 100), 3600 idle, 900 waiting.
	fixture.machine.cpu = [8]uint64{2000, 0, 400, 11600, 1900, 0, 100, 0}
	fixture.machine.sectorsRead, fixture.machine.sectorsWritten = 3000, 2500
	fixture.machine.network = Counters{Received: 70000, Sent: 50600}
	next := tenOClock.Add(time.Minute)
	fixture.mustLookAt(next)
	want(t, "the second row", fixture.minute(next), withGauges(map[Figure]any{
		Processor: int64(2500), DiskWait: int64(1500),
		DiskRead: int64(2000 * 512), DiskWritten: int64(500 * 512),
		NetworkReceived: int64(60000), NetworkSent: int64(600),
	}))
}

// A skipped minute does not count double: bytes are per minute.
func TestBytesAreCountedPerMinuteOverASkippedMinute(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.mustLookAt(tenOClock)
	fixture.machine.sectorsRead = 4000
	fixture.machine.network = Counters{Received: 1200, Sent: 600}
	later := tenOClock.Add(2 * time.Minute)
	fixture.mustLookAt(later)
	figures := fixture.minute(later)
	want(t, "the disk reads", figures[DiskRead], int64(2000*512))
	want(t, "the bytes received", figures[NetworkReceived], int64(600))
	want(t, "the bytes sent", figures[NetworkSent], int64(300))
}

// Rule: a counter that fell counts from zero. The processor's figures are judged together: when
// their sum fell they count from zero; iowait that fell alone grows by nothing.
func TestCountersThatFellCountFromZero(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.machine.sectorsRead, fixture.machine.sectorsWritten = 9000, 9000
	fixture.machine.network = Counters{Received: 90000, Sent: 90000}
	fixture.mustLookAt(tenOClock)

	fixture.machine.cpu = [8]uint64{300, 0, 0, 600, 100, 0, 0, 0}
	fixture.machine.sectorsRead, fixture.machine.sectorsWritten = 10, 20
	fixture.machine.network = Counters{Received: 700, Sent: 800}
	restarted := tenOClock.Add(time.Minute)
	fixture.mustLookAt(restarted)
	want(t, "after a restart", fixture.minute(restarted), withGauges(map[Figure]any{
		Processor: int64(3000), DiskWait: int64(1000),
		DiskRead: int64(10 * 512), DiskWritten: int64(20 * 512),
		NetworkReceived: int64(700), NetworkSent: int64(800),
	}))

	// 1000 more ticks: 500 working, 500 idle; iowait went back by 50.
	fixture.machine.cpu = [8]uint64{850, 0, 0, 1100, 50, 0, 0, 0}
	wentBack := restarted.Add(time.Minute)
	fixture.mustLookAt(wentBack)
	figures := fixture.minute(wentBack)
	want(t, "the processor when iowait went back", figures[Processor], int64(5000))
	want(t, "waiting for the disk when it went back", figures[DiskWait], int64(0))
}

// Rule: a figure that could not be read is empty and the look goes on with the others.
func TestAMissingFileLeavesItsFiguresEmpty(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.mustLookAt(tenOClock)
	delete(fixture.files, "proc/stat")
	delete(fixture.files, "proc/loadavg")
	fixture.machine.hasNetwork = false
	fixture.machine.sectorsRead = 60
	next := tenOClock.Add(time.Minute)
	if err := fixture.lookAt(next); err == nil {
		t.Error("the look said nothing of the files it could not read")
	}
	want(t, "the row", fixture.minute(next), map[Figure]any{
		MemoryUsed: gauges[MemoryUsed], MemoryTotal: gauges[MemoryTotal], SwapUsed: gauges[SwapUsed], SwapTotal: gauges[SwapTotal],
		DiskRead: int64(60 * 512), DiskWritten: int64(0), Processes: gauges[Processes],
		Requests: int64(0), Errors: int64(0), AnswerMicroseconds: int64(0), RequestsWithTime: int64(0),
		BusyWorkers: int64(1), IdleWorkers: int64(49),
	})

	fixture.machine.networkErr = errors.New("the network counters have no interface eth0")
	later := next.Add(time.Minute)
	if err := fixture.lookAt(later); err == nil {
		t.Error("the look said nothing of the network counters it could not read")
	}
	if _, isThere := fixture.minute(later)[NetworkReceived]; isThere {
		t.Error("the bytes received were written without counters")
	}
}

// putMinute stores a minute row with a processor share and the memory in use; a negative share is
// empty.
func (fixture *fixture) putMinute(moment time.Time, processor, memoryUsed int64) {
	fixture.t.Helper()
	share := sql.NullInt64{Int64: processor, Valid: processor >= 0}
	_, err := fixture.database.Exec("INSERT INTO server_minutes (moment, processor, memory_used) VALUES (?, ?, ?)", moment.Unix(), share, memoryUsed)
	if err != nil {
		fixture.t.Fatal(err)
	}
}

func (fixture *fixture) hours() []string {
	fixture.t.Helper()
	rows, err := fixture.database.Query(`SELECT moment, processor_average, processor_highest, memory_used_average,
		memory_used_highest, load_average FROM server_hours ORDER BY moment`)
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	var hours []string
	for rows.Next() {
		var moment int64
		var processorAverage, processorHighest, memoryAverage, memoryHighest, load sql.NullInt64
		if err := rows.Scan(&moment, &processorAverage, &processorHighest, &memoryAverage, &memoryHighest, &load); err != nil {
			fixture.t.Fatal(err)
		}
		hours = append(hours, fmt.Sprintf("%s %v %v %v %v %v", time.Unix(moment, 0).In(zone).Format("15:04"),
			shownNumber(processorAverage), shownNumber(processorHighest), shownNumber(memoryAverage), shownNumber(memoryHighest), shownNumber(load)))
	}
	return hours
}

func shownNumber(figure sql.NullInt64) string {
	if !figure.Valid {
		return "-"
	}
	return fmt.Sprint(figure.Int64)
}

// Rule: an hour row is the average and the highest of each figure over the hour's minute rows,
// from 60 rows and from 7; an empty figure stays empty; the hour still running has no row yet.
func TestHourRowsAreTheAverageAndTheHighestOfTheirMinutes(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	for minute := range 60 {
		fixture.putMinute(tenOClock.Add(time.Duration(minute)*time.Minute), int64(minute*100), 1000)
	}
	elevenOClock := tenOClock.Add(time.Hour)
	for minute, share := range []int64{100, 200, 300, -1, 500, 600, 700} {
		fixture.putMinute(elevenOClock.Add(time.Duration(minute)*time.Minute), share, int64(minute))
	}
	fixture.mustLookAt(elevenOClock.Add(time.Hour + 5*time.Minute))
	want(t, "the hour rows", fixture.hours(), []string{
		"10:00 2950 5900 1000 1000 -",
		"11:00 400 700 3 6 -",
	})
	fixture.mustLookAt(elevenOClock.Add(time.Hour + 6*time.Minute))
	want(t, "the hour rows a minute later", len(fixture.hours()), 2)
}

// Rule: the hours the panel did not see end are made up from the minutes there are, at the first
// look; an hour without a minute row gets none.
func TestHoursThePanelMissedAreMadeUpFromTheirMinutes(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.putMinute(tenOClock.Add(30*time.Minute), 1000, 1)
	fixture.putMinute(tenOClock.Add(59*time.Minute), 3000, 1)
	fixture.putMinute(tenOClock.Add(80*time.Minute), 500, 1)
	fixture.mustLookAt(tenOClock.Add(3*time.Hour + 30*time.Minute))
	want(t, "the hour rows", fixture.hours(), []string{"10:00 2000 3000 1 1 -", "11:00 500 500 1 1 -"})
}

// Rule: a look at the first minute of an hour does not write that hour's row, even though its own
// minute row lies in the hour; the hour is made up when it has ended, from all its minutes.
func TestTheHourOfALookAtItsFirstMinuteGetsNoRowYet(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	elevenOClock := tenOClock.Add(time.Hour)
	fixture.putMinute(tenOClock.Add(30*time.Minute), 1000, 1)
	fixture.mustLookAt(elevenOClock)
	want(t, "the hour rows at the look of 11:00", fixture.hours(), []string{"10:00 1000 1000 1 1 -"})
	fixture.putMinute(elevenOClock.Add(30*time.Minute), 3000, 1)
	fixture.mustLookAt(elevenOClock.Add(time.Hour + 5*time.Minute))
	want(t, "the hour rows once 11:00 has ended", len(fixture.hours()), 2)
}

// Rule: the count at 00:10 removes the minute rows older than 7 days and the hour rows older than
// 400 days, and keeps the rest.
func TestOldRowsAreRemoved(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	now := time.Date(2026, 12, 11, 0, 10, 0, 0, zone)
	fixture.clock.set(now)
	minutesKept := now.AddDate(0, 0, -monitorrules.ServerMinutesKeptDays)
	hoursKept := now.AddDate(0, 0, -monitorrules.ServerHoursKeptDays)
	for _, moment := range []time.Time{minutesKept.Add(-time.Second), minutesKept, now} {
		fixture.putMinute(moment, 1, 1)
	}
	for _, moment := range []time.Time{hoursKept.Add(-time.Second), hoursKept, minutesKept.Add(-time.Hour)} {
		if _, err := fixture.database.Exec("INSERT INTO server_hours (moment) VALUES (?)", moment.Unix()); err != nil {
			t.Fatal(err)
		}
	}
	if err := fixture.service.RemoveOld(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, "the minute rows", fixture.moments("server_minutes"), []int64{minutesKept.Unix(), now.Unix()})
	want(t, "the hour rows", fixture.moments("server_hours"), []int64{hoursKept.Unix(), minutesKept.Add(-time.Hour).Unix()})
}

func (fixture *fixture) moments(table string) []int64 {
	fixture.t.Helper()
	rows, err := fixture.database.Query("SELECT moment FROM " + table + " ORDER BY moment")
	if err != nil {
		fixture.t.Fatal(err)
	}
	defer rows.Close()
	var moments []int64
	for rows.Next() {
		var moment int64
		if err := rows.Scan(&moment); err != nil {
			fixture.t.Fatal(err)
		}
		moments = append(moments, moment)
	}
	return moments
}

// timer stands in for time.After: it hands each wait asked for to the test, which fires it.
type timer struct {
	asked chan time.Duration
	fire  chan time.Time
}

func (timer *timer) after(wait time.Duration) <-chan time.Time {
	timer.asked <- wait
	return timer.fire
}

// Rule: the look starts at the start of a minute although the program started at 10:00:37, and
// its moment is that start; a look that runs into the next minute skips it, which has no row.
func TestTheLookStartsAtTheStartOfAMinute(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	waits := &timer{asked: make(chan time.Duration), fire: make(chan time.Time)}
	fixture.service.reach.After = waits.after
	lookingCtx, stop := context.WithCancel(ctx)
	ended := make(chan struct{})
	go func() {
		fixture.service.LookEveryMinute(lookingCtx, func(context.Context, time.Time) {})
		close(ended)
	}()
	t.Cleanup(func() {
		stop()
		<-ended
	})

	want(t, "the first wait", <-waits.asked, 23*time.Second)
	fixture.clock.set(tenOClock.Add(time.Minute + 200*time.Millisecond))
	// The look takes 70 seconds: it reads the network counters until 10:02:10.
	slow := fixture.service.reach.InterfaceCounters
	fixture.service.reach.InterfaceCounters = func(ctx context.Context) (Counters, bool, error) {
		fixture.clock.set(tenOClock.Add(2*time.Minute + 10*time.Second))
		return slow(ctx)
	}
	waits.fire <- time.Time{}
	want(t, "the wait after a slow look", <-waits.asked, 50*time.Second)
	want(t, "the rows", fixture.moments("server_minutes"), []int64{tenOClock.Add(time.Minute).Unix()})
}

// history reads the history of the period that ends at the clock's moment.
func (fixture *fixture) history(period string) History[Figures] {
	fixture.t.Helper()
	chosen, isPeriod := monitorrules.PeriodNamed(period)
	if !isPeriod {
		fixture.t.Fatalf("no period %s", period)
	}
	history, err := fixture.service.History(ctx, chosen)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return history
}

// Rule: a period ends with the point now is in, and its points start at whole minutes; a point is
// the average of its rows, a point without a row is a gap; the peak is the highest row with its
// moment; now is the last look's.
func TestTheHistoryOfAnHour(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.clock.set(tenOClock.Add(59*time.Minute + 30*time.Second))
	fixture.putMinute(tenOClock.Add(-time.Minute), 9900, 1)
	fixture.putMinute(tenOClock, 1000, 1)
	fixture.putMinute(tenOClock.Add(2*time.Minute), 3000, 1)
	fixture.putMinute(tenOClock.Add(3*time.Minute), -1, 1)
	fixture.putMinute(tenOClock.Add(59*time.Minute), 2000, 1)
	history := fixture.history("hour")
	points := history.Points(Figures.ProcessorPercent)
	want(t, "the number of points", len(points), 60)
	want(t, "the first points", points[:4], []charts.Point{
		{Moment: tenOClock, Value: charts.Value{Number: 10, IsMeasured: true}},
		{Moment: tenOClock.Add(time.Minute)},
		{Moment: tenOClock.Add(2 * time.Minute), Value: charts.Value{Number: 30, IsMeasured: true}},
		{Moment: tenOClock.Add(3 * time.Minute)},
	})
	want(t, "the last point", points[59].Value, charts.Value{Number: 20, IsMeasured: true})
	peak, isThere := history.Peak(Figures.ProcessorPercent)
	want(t, "the peak", peak, Peak{Moment: time.Unix(tenOClock.Add(2*time.Minute).Unix(), 0), Value: 30})
	want(t, "a peak", isThere, true)
	want(t, "now", history.Now(Figures.ProcessorPercent), charts.Value{Number: 20, IsMeasured: true})
}

// Rule: a longer period reads the hour rows: a point averages their averages, the peak is the
// highest of their highest values at the hour's moment.
func TestTheHistoryOfAWeekReadsTheHourRows(t *testing.T) {
	t.Parallel()
	fixture := newFixture(t)
	fixture.clock.set(tenOClock.Add(30 * time.Minute))
	insert := "INSERT INTO server_hours (moment, processor_average, processor_highest) VALUES (?, ?, ?)"
	for _, row := range [][3]int64{{tenOClock.Add(-2 * time.Hour).Unix(), 1000, 9000}, {tenOClock.Add(-time.Hour).Unix(), 3000, 4000}} {
		if _, err := fixture.database.Exec(insert, row[0], row[1], row[2]); err != nil {
			t.Fatal(err)
		}
	}
	history := fixture.history("week")
	points := history.Points(Figures.ProcessorPercent)
	want(t, "the number of points", len(points), 168)
	want(t, "the last points", []charts.Value{points[165].Value, points[166].Value, points[167].Value},
		[]charts.Value{{Number: 10, IsMeasured: true}, {Number: 30, IsMeasured: true}, {}})
	peak, _ := history.Peak(Figures.ProcessorPercent)
	want(t, "the peak", peak, Peak{Moment: time.Unix(tenOClock.Add(-2*time.Hour).Unix(), 0), Value: 90})
	if history.Now(Figures.ProcessorPercent).IsMeasured {
		t.Error("now was measured without a look")
	}
	if _, isThere := fixture.history("hour").Peak(Figures.ProcessorPercent); isThere {
		t.Error("a period without rows has a peak")
	}
}

// The values a chart draws, in the units their names say.
func TestTheValuesOfAChart(t *testing.T) {
	t.Parallel()
	var figures Figures
	for figure, number := range map[Figure]int64{
		Processor: 3150, DiskWait: 120, Load: 164, MemoryUsed: 3 << 30, MemoryTotal: 8 << 30,
		DiskRead: 6000, NetworkSent: 120, Requests: 1080,
	} {
		figures[figure] = measured(number)
	}
	for name, test := range map[string]struct {
		got  charts.Value
		want float64
	}{
		"processor":         {figures.ProcessorPercent(), 31.5},
		"waiting":           {figures.DiskWaitPercent(), 1.2},
		"load":              {figures.LoadAverage(), 1.64},
		"memory":            {figures.MemoryPercent(), 37.5},
		"disk reads":        {figures.DiskReadBytesPerSecond(), 100},
		"bytes sent":        {figures.NetworkSentBytesPerSecond(), 2},
		"requests a second": {figures.RequestsPerSecond(), 18},
	} {
		if !test.got.IsMeasured || test.got.Number != test.want {
			t.Errorf("%s = %+v, want %v", name, test.got, test.want)
		}
	}
	if (Figures{}).MemoryPercent().IsMeasured || (Figures{}).SwapUsedBytes().IsMeasured {
		t.Error("an empty figure has a value")
	}
}
