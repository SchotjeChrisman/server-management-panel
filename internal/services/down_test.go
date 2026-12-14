package services

import (
	"context"
	"slices"
	"testing"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// outagesOf returns the outages of a unit, oldest first.
func outagesOf(t *testing.T, service *Service, unit string) []Outage {
	t.Helper()
	outages, err := service.outagesSince(ctx, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return outages[unit]
}

// startAsked runs the starts the looks asked for, as StartWhenAsked does, and returns their units.
func (fixture fixture) startAsked(t *testing.T) []string {
	t.Helper()
	var units []string
	for {
		select {
		case unit := <-fixture.service.starts.asked:
			fixture.service.startForPanel(ctx, unit, func(string) steps.Watcher { return &recordingWatcher{} })
			units = append(units, unit)
		default:
			return units
		}
	}
}

// lookAt runs the look once at the moment.
func (fixture fixture) lookAt(t *testing.T, moment time.Time) {
	t.Helper()
	fixture.clock.passes(moment.Sub(fixture.clock.now()))
	if err := fixture.service.LookForDown(ctx); err != nil {
		t.Fatal(err)
	}
}

func (fixture fixture) startsAsked() int {
	return len(fixture.service.starts.asked)
}

// Rule: a unit down at one look and running at the next has an outage of that minute, and no
// message.
func TestAUnitDownForOneLookHasAnOutageAndNoMessage(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.look(t)
	began := fixture.clock.now()
	fixture.root.set("proftpd.service", "active", "enabled")
	fixture.look(t)

	want := []Outage{{Began: time.Unix(began.Unix(), 0), Ended: time.Unix(began.Add(time.Minute).Unix(), 0)}}
	if got := outagesOf(t, fixture.service, "proftpd.service"); !slices.Equal(got, want) {
		t.Errorf("outages %+v, want %+v", got, want)
	}
	if len(fixture.told.subjects) != 0 {
		t.Errorf("told %q, want nobody", fixture.told.subjects)
	}
}

// Rule: at the second look that finds a unit down the admins are told, and the outage that began
// at the first look is open; the first look already asked for a start.
func TestTwoLooksDownTellTheAdminsOnTheOutagesCount(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.look(t)
	began := fixture.clock.now()
	if fixture.startsAsked() != 1 {
		t.Fatalf("%d starts asked at the first look, want 1", fixture.startsAsked())
	}
	fixture.look(t)

	if !slices.Equal(fixture.told.subjects, []string{"proftpd is not running"}) {
		t.Errorf("told %q, want the message at the second look", fixture.told.subjects)
	}
	want := []Outage{{Began: time.Unix(began.Unix(), 0)}}
	if got := outagesOf(t, fixture.service, "proftpd.service"); !slices.Equal(got, want) {
		t.Errorf("outages %+v, want one open since the first look %+v", got, want)
	}
}

// Rule: the panel starts a unit at most 3 times within 3600 seconds; the next start is possible
// when the oldest of the three is an hour old.
func TestThePanelStartsAUnitThreeTimesAnHour(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.root.failControl = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	var firstStart time.Time
	for look := range 4 {
		fixture.look(t)
		if look == 0 {
			firstStart = fixture.clock.now()
		}
		fixture.startAsked(t)
	}
	if len(fixture.root.controls) != 3 {
		t.Fatalf("%d starts within four minutes, want 3", len(fixture.root.controls))
	}
	for _, control := range fixture.root.controls {
		if control != (rootapi.ServiceFields{Unit: "proftpd.service", Action: carerules.ActionStart}) {
			t.Errorf("the root service was asked %+v", control)
		}
	}

	fixture.lookAt(t, firstStart.Add(startWindow-time.Second))
	if started := fixture.startAsked(t); len(started) != 0 {
		t.Errorf("started %q a second before the first start was an hour old", started)
	}
	fixture.lookAt(t, firstStart.Add(startWindow))
	if started := fixture.startAsked(t); !slices.Equal(started, []string{"proftpd.service"}) {
		t.Errorf("started %q once the first start was an hour old, want proftpd", started)
	}
}

// Rule: a start by the panel is the Activity entry "Start <unit>" with the unit's journal lines
// when it fails.
func TestAStartByThePanelIsAJobOfItsOwn(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.root.failControl = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	fixture.look(t)
	var asked string
	watcher := &outputWatcher{}
	fixture.service.startForPanel(ctx, <-fixture.service.starts.asked, func(what string) steps.Watcher {
		asked = what
		return watcher
	})
	if asked != "Start proftpd" || !slices.Equal(watcher.phrases, []string{"Start proftpd"}) {
		t.Errorf("the entry is %q with the steps %q, want Start proftpd", asked, watcher.phrases)
	}
	if len(watcher.output) == 0 || watcher.output[0] != "journal line" || !watcher.hasFailed {
		t.Errorf("the step showed %q, failed: %v; want it failed with the journal line", watcher.output, watcher.hasFailed)
	}
}

// outputWatcher keeps the phrases and the output of the one step of a job.
type outputWatcher struct {
	phrases   []string
	output    []string
	hasFailed bool
}

func (watcher *outputWatcher) Begin(_ context.Context, _ string, phrases []string) {
	watcher.phrases = phrases
}
func (*outputWatcher) StepStarts(context.Context, int) bool { return true }
func (watcher *outputWatcher) StepEnded(_ context.Context, _ int, output []string, hasFailed bool) {
	watcher.output, watcher.hasFailed = output, hasFailed
}
func (*outputWatcher) End(context.Context, bool) {}

// endWatcher says when its job has ended.
type endWatcher struct {
	*recordingWatcher
	ended chan struct{}
}

func (watcher endWatcher) End(context.Context, bool) {
	close(watcher.ended)
}

// Rule: a unit an admin stopped has no outage and is not started; stopping one that is down ends
// its outage.
func TestAUnitStoppedByHandIsLeftAlone(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.look(t)
	fixture.startAsked(t)
	fixture.root.set("proftpd.service", "inactive", "enabled")
	if err := fixture.service.noteStopped(ctx, "proftpd.service"); err != nil {
		t.Fatal(err)
	}
	fixture.look(t)
	fixture.look(t)

	outages := outagesOf(t, fixture.service, "proftpd.service")
	if len(outages) != 1 || outages[0].IsOpen() {
		t.Errorf("outages %+v, want the one before the stop, ended", outages)
	}
	if fixture.startsAsked() != 0 || len(fixture.told.subjects) != 0 {
		t.Errorf("%d starts asked and told %q after the stop by hand, want neither", fixture.startsAsked(), fixture.told.subjects)
	}
}

// Rule: a unit that is not installed, and one that is not enabled, has no outage and no start.
func TestAUnitThatIsNotWatchedHasNoOutage(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.states["proftpd.service"] = rootapi.UnitState{Unit: "proftpd.service", LoadState: "not-found", ActiveState: "inactive"}
	fixture.root.set("named.service", "failed", "disabled")
	fixture.look(t)
	fixture.look(t)
	for _, unit := range []string{"proftpd.service", "named.service"} {
		if outages := outagesOf(t, fixture.service, unit); len(outages) != 0 {
			t.Errorf("%s has outages %+v", unit, outages)
		}
	}
	if fixture.startsAsked() != 0 {
		t.Errorf("%d starts asked", fixture.startsAsked())
	}
}

// Rule: a unit that is starting between two looks that found it down is not known: its count
// stays, no start is asked and its outage stays open.
func TestAStartingUnitIsNotKnown(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.root.failControl = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	fixture.look(t)
	fixture.startAsked(t)

	fixture.root.set("proftpd.service", "activating", "enabled")
	fixture.look(t)
	if fixture.startsAsked() != 0 || len(fixture.told.subjects) != 0 {
		t.Fatalf("%d starts asked and told %q while starting, want neither", fixture.startsAsked(), fixture.told.subjects)
	}
	if outages := outagesOf(t, fixture.service, "proftpd.service"); len(outages) != 1 || !outages[0].IsOpen() {
		t.Errorf("outages %+v while starting, want the one open", outages)
	}

	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.look(t)
	if len(fixture.told.subjects) != 1 {
		t.Errorf("told %q at the second look that found it down, want one message", fixture.told.subjects)
	}
}

// Rule: a unit started by a connection is watched like the others: ssh.service read as running
// (its socket is) has no outage, and with both inactive it has one and is started.
func TestSSHIsWatchedLikeTheOthers(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("ssh.service", "active", "enabled")
	fixture.look(t)
	if outages := outagesOf(t, fixture.service, "ssh.service"); len(outages) != 0 {
		t.Errorf("outages %+v while it runs", outages)
	}
	fixture.root.set("ssh.service", "inactive", "enabled")
	fixture.look(t)
	if outages := outagesOf(t, fixture.service, "ssh.service"); len(outages) != 1 {
		t.Errorf("outages %+v with service and socket inactive, want one", outages)
	}
	if started := fixture.startAsked(t); !slices.Equal(started, []string{"ssh.service"}) {
		t.Errorf("started %q, want ssh.service", started)
	}
}

// Rule: in the first 120 seconds after the panel started a unit that does not run is not known:
// no count, no outage, no start.
func TestTheFirstTwoMinutesStartNothing(t *testing.T) {
	fixture := newFixture(t, Machine{})
	started := fixture.clock.now()
	fixture.service.startedAt = started
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.lookAt(t, started.Add(quietAfterStart-time.Second))
	if outages := outagesOf(t, fixture.service, "proftpd.service"); len(outages) != 0 || fixture.startsAsked() != 0 {
		t.Fatalf("outages %+v and %d starts 119 seconds after the start, want none", outages, fixture.startsAsked())
	}

	fixture.lookAt(t, started.Add(quietAfterStart))
	if outages := outagesOf(t, fixture.service, "proftpd.service"); len(outages) != 1 || fixture.startsAsked() != 1 {
		t.Errorf("outages %+v and %d starts 120 seconds after the start, want one each", outages, fixture.startsAsked())
	}
	if len(fixture.told.subjects) != 0 {
		t.Errorf("told %q at the first look that counted, want nobody", fixture.told.subjects)
	}
}

// Rule: a start that takes longer than a minute does not hold the next look, which asks for no
// second start of that unit.
func TestASlowStartHoldsNeitherTheLookNorASecondStart(t *testing.T) {
	fixture := newFixture(t, Machine{})
	fixture.root.set("proftpd.service", "failed", "enabled")
	began, release := make(chan struct{}), make(chan struct{})
	fixture.root.beforeControl = func() {
		began <- struct{}{}
		<-release
	}
	running, stop := context.WithCancel(ctx)
	startEnded, ended := make(chan struct{}), make(chan struct{})
	go func() {
		fixture.service.StartWhenAsked(running, func(string) steps.Watcher {
			return endWatcher{recordingWatcher: &recordingWatcher{}, ended: startEnded}
		})
		close(ended)
	}()

	fixture.look(t)
	<-began
	fixture.look(t)
	if fixture.startsAsked() != 0 {
		t.Errorf("%d more starts asked while the first runs", fixture.startsAsked())
	}

	close(release)
	<-startEnded
	stop()
	<-ended
	if len(fixture.root.controls) != 1 {
		t.Errorf("%d starts, want 1", len(fixture.root.controls))
	}
}

// downOf is what DownUnits answers of one unit.
func downOf(t *testing.T, service *Service, unit string) UnitDown {
	t.Helper()
	units, err := service.DownUnits()
	if err != nil {
		t.Fatal(err)
	}
	position := slices.IndexFunc(units, func(seen UnitDown) bool { return seen.Unit == unit })
	if position < 0 {
		t.Fatalf("DownUnits has no %s: %+v", unit, units)
	}
	return units[position]
}

// Rule: DownUnits answers nothing before the first look; then each watched unit with the looks
// in a row that found it down, a starting unit as not known with its count kept, and a unit
// stopped by hand or not enabled not at all.
func TestDownUnitsAnswerWhatTheLastLookFound(t *testing.T) {
	fixture := newFixture(t, Machine{})
	if _, err := fixture.service.DownUnits(); err != ErrNotLooked {
		t.Fatalf("before the first look: %v, want ErrNotLooked", err)
	}
	fixture.root.set("proftpd.service", "failed", "enabled")
	fixture.root.set("named.service", "failed", "disabled")
	fixture.look(t)
	fixture.look(t)
	if seen := downOf(t, fixture.service, "proftpd.service"); seen.LooksDown != 2 || !seen.IsKnown {
		t.Errorf("after two looks down: %+v", seen)
	}
	fixture.root.set("proftpd.service", "activating", "enabled")
	fixture.look(t)
	if seen := downOf(t, fixture.service, "proftpd.service"); seen.LooksDown != 2 || seen.IsKnown {
		t.Errorf("while starting: %+v, want the count kept and not known", seen)
	}
	fixture.root.set("proftpd.service", "active", "enabled")
	fixture.look(t)
	if seen := downOf(t, fixture.service, "proftpd.service"); seen.LooksDown != 0 || !seen.IsKnown {
		t.Errorf("running: %+v", seen)
	}
	units, _ := fixture.service.DownUnits()
	if slices.ContainsFunc(units, func(seen UnitDown) bool { return seen.Unit == "named.service" }) {
		t.Errorf("a unit that is not enabled is in %+v", units)
	}
}
