package services

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

var ctx = context.Background()

// standIn stands in for the root service: it answers read_services from states it holds, and
// control_service by setting the unit's state, or with failControl. beforeControl, when set, runs
// first, as long as a start takes.
type standIn struct {
	lock          sync.Mutex
	states        map[string]rootapi.UnitState
	reads         int
	controls      []rootapi.ServiceFields
	failControl   error
	beforeControl func()
}

func (fake *standIn) ReadServices(context.Context) (rootapi.Services, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.reads++
	var read rootapi.Services
	for _, listed := range carerules.Services {
		state, has := fake.states[listed.Unit]
		if !has {
			state = rootapi.UnitState{Unit: listed.Unit, LoadState: "not-found"}
		}
		read.Units = append(read.Units, state)
	}
	return read, nil
}

func (fake *standIn) ControlService(_ context.Context, fields rootapi.ServiceFields) ([]string, error) {
	if fake.beforeControl != nil {
		fake.beforeControl()
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.controls = append(fake.controls, fields)
	if fake.failControl != nil {
		return []string{"journal line"}, fake.failControl
	}
	state := fake.states[fields.Unit]
	state.ActiveState = "active"
	if fields.Action == carerules.ActionStop {
		state.ActiveState = "inactive"
	}
	fake.states[fields.Unit] = state
	return nil, nil
}

func (fake *standIn) set(unit, activeState, unitFileState string) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.states[unit] = rootapi.UnitState{Unit: unit, LoadState: "loaded", ActiveState: activeState, UnitFileState: unitFileState}
}

// clock is a clock a test moves on.
type clock struct {
	lock   sync.Mutex
	moment time.Time
}

func (clock *clock) now() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.moment
}

func (clock *clock) passes(length time.Duration) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.moment = clock.moment.Add(length)
}

// told keeps the messages the admins were sent.
type told struct {
	lock     sync.Mutex
	subjects []string
	isOn     bool
}

func (told *told) tell(_ context.Context, subject, _ string) error {
	told.lock.Lock()
	defer told.lock.Unlock()
	told.subjects = append(told.subjects, subject)
	return nil
}

type fixture struct {
	service *Service
	root    *standIn
	clock   *clock
	told    *told
}

func newFixture(t *testing.T, machine Machine) fixture {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, Schema, UptimeSchema); err != nil {
		t.Fatal(err)
	}
	root := &standIn{states: map[string]rootapi.UnitState{}}
	clock := &clock{moment: time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)}
	told := &told{isOn: true}
	isOn := func() bool {
		told.lock.Lock()
		defer told.lock.Unlock()
		return told.isOn
	}
	service := New(database, root, machine, isOn, told.tell, clock.now)
	// The looks of a test come after the quiet start unless the test is about it.
	clock.passes(quietAfterStart)
	return fixture{service: service, root: root, clock: clock, told: told}
}

func TestUnitsListsTheLoadedUnitsAsThePagesShowThem(t *testing.T) {
	fixture := newFixture(t, Machine{})
	since := time.Date(2026, 11, 2, 3, 4, 5, 0, time.UTC)
	fixture.root.states["apache2.service"] = rootapi.UnitState{
		Unit: "apache2.service", LoadState: "loaded", ActiveState: "active", UnitFileState: "enabled",
		MemoryBytes: 222298112, ActiveSinceUnix: since.Unix(), Version: "2.4.66-2ubuntu2.10",
	}
	// A stopped unit still reports its last memory figure and moment; neither is shown.
	fixture.root.states["proftpd.service"] = rootapi.UnitState{
		Unit: "proftpd.service", LoadState: "loaded", ActiveState: "inactive", UnitFileState: "enabled",
		MemoryBytes: 1000, ActiveSinceUnix: since.Unix(), Version: "1.3.9~dfsg-4",
	}
	fixture.root.states["named.service"] = rootapi.UnitState{Unit: "named.service", LoadState: "masked", ActiveState: "inactive"}

	units, err := fixture.service.Units(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []Unit{
		{Unit: "apache2.service", Name: "apache2", Purpose: "Web server", Version: "2.4.66", Status: Running, IsEnabled: true, MemoryBytes: 222298112, RunningSince: time.Unix(since.Unix(), 0)},
		{Unit: "proftpd.service", Name: "proftpd", Purpose: "FTP", Version: "1.3.9", Status: Stopped, IsEnabled: true},
	}
	if !slices.Equal(units, want) {
		t.Errorf("Units = %+v\nwant %+v", units, want)
	}
}

func TestStatusesNameSystemdsStates(t *testing.T) {
	for activeState, want := range map[string]Status{
		"active": Running, "reloading": Running, "refreshing": Running, "inactive": Stopped, "failed": Failed,
		"activating": Starting, "deactivating": Stopping, "maintenance": Stopped, "": Stopped,
	} {
		if got := statusOf(activeState); got != want {
			t.Errorf("statusOf(%q) = %q, want %q", activeState, got, want)
		}
	}
}

func TestShownVersionLeavesOutTheEpochAndWhatUbuntuAdds(t *testing.T) {
	for version, want := range map[string]string{
		"1:10.2p1-2ubuntu3.8":  "10.2p1",
		"2.4.66-2ubuntu2.10":   "2.4.66",
		"1.3.9~dfsg-4":         "1.3.9",
		"1:11.8.3+maria~ubu1":  "11.8.3",
		"4.99.1":               "4.99.1",
		"3.0pl1-198ubuntu1.1":  "3.0pl1",
		"":                     "",
		"1:9.20.11-1ubuntu2.1": "9.20.11",
	} {
		if got := ShownVersion(version); got != want {
			t.Errorf("ShownVersion(%q) = %q, want %q", version, got, want)
		}
	}
}

func TestAReadIsKeptForTenSeconds(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("cron.service", "active", "enabled")
	for range 2 {
		if _, err := fixture.service.Units(ctx); err != nil {
			t.Fatal(err)
		}
		fixture.clock.passes(KeptFor - time.Second)
	}
	if fixture.root.reads != 1 {
		t.Fatalf("%d reads within %v, want 1", fixture.root.reads, KeptFor)
	}
	fixture.clock.passes(time.Second)
	if _, err := fixture.service.Units(ctx); err != nil {
		t.Fatal(err)
	}
	if fixture.root.reads != 2 {
		t.Errorf("%d reads after %v, want 2", fixture.root.reads, KeptFor)
	}
}

func TestControlRefusesWhatIsNotOnTheLists(t *testing.T) {
	fixture := newFixture(t, Machine{})
	for _, asked := range []rootapi.ServiceFields{
		{Unit: "panel-web.service", Action: "stop"},
		{Unit: "proftpd", Action: "stop"},
		{Unit: "proftpd.service", Action: "reload"},
		{Unit: "proftpd.service", Action: "Stop"},
	} {
		if err := fixture.service.Control(ctx, asked.Unit, asked.Action, nil); !errors.Is(err, ErrUnknown) {
			t.Errorf("Control(%q, %q) = %v, want ErrUnknown", asked.Unit, asked.Action, err)
		}
	}
	if len(fixture.root.controls) != 0 {
		t.Errorf("the root service was asked %+v", fixture.root.controls)
	}
}

func stoppedUnits(t *testing.T, service *Service) []string {
	t.Helper()
	stopped, err := service.stoppedUnits(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var units []string
	for unit := range stopped {
		units = append(units, unit)
	}
	slices.Sort(units)
	return units
}

// recordingWatcher keeps the phrases of the jobs it is told of.
type recordingWatcher struct {
	subject string
	phrases []string
}

func (watcher *recordingWatcher) Begin(_ context.Context, subject string, phrases []string) {
	watcher.subject, watcher.phrases = subject, phrases
}
func (*recordingWatcher) StepStarts(context.Context, int) bool           { return true }
func (*recordingWatcher) StepEnded(context.Context, int, []string, bool) {}
func (*recordingWatcher) End(context.Context, bool)                      {}

func TestAStopIsKeptUntilTheUnitIsStartedOrRestarted(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "active", "enabled")
	if _, err := fixture.service.Units(ctx); err != nil {
		t.Fatal(err)
	}

	watcher := &recordingWatcher{}
	if err := fixture.service.Control(ctx, "proftpd.service", carerules.ActionStop, watcher); err != nil {
		t.Fatal(err)
	}
	if watcher.subject != "proftpd" || !slices.Equal(watcher.phrases, []string{"Stop proftpd"}) {
		t.Errorf("the job is about %q with %q, want proftpd with the one step Stop proftpd", watcher.subject, watcher.phrases)
	}
	if got := stoppedUnits(t, fixture.service); !slices.Equal(got, []string{"proftpd.service"}) {
		t.Errorf("stopped after Stop: %q", got)
	}
	units, err := fixture.service.Units(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 || units[0].Status != Stopped {
		t.Errorf("the page right after Stop shows %+v, want the unit stopped", units)
	}

	for _, action := range []string{carerules.ActionStart, carerules.ActionRestart} {
		if err := fixture.service.noteStopped(ctx, "proftpd.service"); err != nil {
			t.Fatal(err)
		}
		if err := fixture.service.Control(ctx, "proftpd.service", action, nil); err != nil {
			t.Fatal(err)
		}
		if got := stoppedUnits(t, fixture.service); len(got) != 0 {
			t.Errorf("stopped after %s: %q", action, got)
		}
	}
}

func TestAControlThatFailsKeepsNothing(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "active", "enabled")
	fixture.root.failControl = &rootapi.RefusedError{Reason: rootapi.CodeFailed}

	err := fixture.service.Control(ctx, "proftpd.service", carerules.ActionStop, nil)
	var failed *steps.FailedError
	if !errors.As(err, &failed) || failed.Phrase != "Stop proftpd" || !slices.Equal(failed.Output, []string{"journal line"}) {
		t.Fatalf("Control = %v, want the failed step with the journal lines", err)
	}
	if got := stoppedUnits(t, fixture.service); len(got) != 0 {
		t.Errorf("stopped after a failed Stop: %q", got)
	}
}

// look runs the look once, as the minute between two looks has passed.
func (fixture fixture) look(t *testing.T) {
	t.Helper()
	fixture.clock.passes(time.Minute)
	if err := fixture.service.LookForDown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestTheAdminsAreToldOnceOfAUnitThatTwoLooksFindDown(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "failed", "enabled")

	fixture.look(t)
	if len(fixture.told.subjects) != 0 {
		t.Fatalf("told after one look: %q", fixture.told.subjects)
	}
	fixture.look(t)
	fixture.look(t)
	if !slices.Equal(fixture.told.subjects, []string{"proftpd is not running"}) {
		t.Fatalf("told %q after three looks, want one message", fixture.told.subjects)
	}

	fixture.root.set("proftpd.service", "active", "enabled")
	fixture.look(t)
	fixture.root.set("proftpd.service", "inactive", "enabled")
	fixture.look(t)
	fixture.look(t)
	if len(fixture.told.subjects) != 2 {
		t.Errorf("told %q, want a second message after the unit ran again", fixture.told.subjects)
	}
}

func TestADownUnitBetweenTwoRunningLooksTellsNobody(t *testing.T) {
	fixture := newFixture(t, Machine{})
	for _, state := range []string{"inactive", "active", "inactive", "active"} {
		fixture.root.set("proftpd.service", state, "enabled")
		fixture.look(t)
	}
	if len(fixture.told.subjects) != 0 {
		t.Errorf("told %q, want nobody", fixture.told.subjects)
	}
}

func TestTheLookLeavesOutWhatIsNotExpectedToRun(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("named.service", "inactive", "disabled")
	fixture.root.set("proftpd.service", "inactive", "enabled")
	if err := fixture.service.noteStopped(ctx, "proftpd.service"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		fixture.look(t)
	}
	if len(fixture.told.subjects) != 0 {
		t.Errorf("told %q, want nobody", fixture.told.subjects)
	}
}

func TestNobodyIsToldWhileTheSettingIsOff(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.told.isOn = false
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.look(t)
	fixture.look(t)
	if len(fixture.told.subjects) != 0 {
		t.Fatalf("told %q while the setting is off", fixture.told.subjects)
	}
	fixture.told.isOn = true
	fixture.look(t)
	if len(fixture.told.subjects) != 1 {
		t.Errorf("told %q once the setting is on, want one message", fixture.told.subjects)
	}
}

func TestAStoppedUnitThatRunsAgainIsWatchedAgain(t *testing.T) {
	fixture := newFixture(t, Machine{})
	if err := fixture.service.noteStopped(ctx, "proftpd.service"); err != nil {
		t.Fatal(err)
	}
	fixture.root.set("proftpd.service", "active", "enabled")
	fixture.look(t)
	if got := stoppedUnits(t, fixture.service); len(got) != 0 {
		t.Fatalf("stopped after the unit ran again: %q", got)
	}
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.look(t)
	fixture.look(t)
	if len(fixture.told.subjects) != 1 {
		t.Errorf("told %q, want one message", fixture.told.subjects)
	}
}

var machineFiles = fstest.MapFS{
	"proc/uptime":  {Data: []byte("3564000.47 234388.90\n")},
	"proc/loadavg": {Data: []byte("1.31 1.28 1.22 2/310 4711\n")},
	"proc/meminfo": {Data: []byte("MemTotal:        8388608 kB\nMemFree:          100000 kB\nMemAvailable:    5138022 kB\nHugePages_Total:       0\n")},
	"etc/os-release": {Data: []byte(`NAME="Ubuntu"
VERSION_ID="26.04"
PRETTY_NAME="Ubuntu 26.04 LTS"
ID=ubuntu
`)},
}

func TestSystemInfoReadsTheMachinesFiles(t *testing.T) {
	fixture := newFixture(t, Machine{Files: machineFiles, Processors: 4})
	info, err := fixture.service.SystemInfo()
	if err != nil {
		t.Fatal(err)
	}
	want := SystemInfo{
		Uptime: 3564000*time.Second + 470*time.Millisecond, Load: [3]float64{1.31, 1.28, 1.22},
		MemoryUsedBytes: (8388608 - 5138022) * 1024, MemoryTotalBytes: 8388608 * 1024, Processors: 4, System: "Ubuntu 26.04 LTS",
	}
	if info != want {
		t.Errorf("SystemInfo = %+v\nwant %+v", info, want)
	}
}

func TestSystemInfoTakesAnUnquotedName(t *testing.T) {
	files := fstest.MapFS{}
	for name, file := range machineFiles {
		files[name] = file
	}
	files["etc/os-release"] = &fstest.MapFile{Data: []byte("PRETTY_NAME=Debian\n")}
	fixture := newFixture(t, Machine{Files: files})
	info, err := fixture.service.SystemInfo()
	if err != nil {
		t.Fatal(err)
	}
	if info.System != "Debian" {
		t.Errorf("System = %q, want Debian", info.System)
	}
}

func TestSystemInfoFailsWithoutAFigure(t *testing.T) {
	for name, broken := range map[string]string{
		"proc/meminfo":   "MemTotal:        8388608 kB\n",
		"proc/loadavg":   "1.31 1.28\n",
		"proc/uptime":    "soon\n",
		"etc/os-release": "NAME=Ubuntu\n",
	} {
		files := fstest.MapFS{}
		for name, file := range machineFiles {
			files[name] = file
		}
		files[name] = &fstest.MapFile{Data: []byte(broken)}
		fixture := newFixture(t, Machine{Files: files})
		if _, err := fixture.service.SystemInfo(); err == nil {
			t.Errorf("SystemInfo with %s holding %q did not fail", name, broken)
		}
	}
}
