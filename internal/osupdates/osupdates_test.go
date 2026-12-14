package osupdates

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"serverpanel/internal/rootapi"
)

// fakeRoot stands in for the root service: it counts the reads, keeps the operations it was asked
// for, and while held is open does not answer refresh_updates and install_updates.
type fakeRoot struct {
	lock      sync.Mutex
	waiting   []rootapi.WaitingUpdate
	reads     int
	asked     []string
	automatic rootapi.AutomaticUpdatesFields
	held      chan struct{}
}

func (fake *fakeRoot) ReadUpdates(context.Context) (rootapi.Updates, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.reads++
	return rootapi.Updates{Waiting: fake.waiting}, nil
}

func (fake *fakeRoot) note(operation string) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, operation)
}

func (fake *fakeRoot) RefreshUpdates(context.Context) ([]string, error) {
	fake.note("refresh_updates")
	if fake.held != nil {
		<-fake.held
	}
	return nil, nil
}

func (fake *fakeRoot) InstallUpdates(context.Context) ([]string, error) {
	fake.note("install_updates")
	if fake.held != nil {
		<-fake.held
	}
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.waiting = fake.waiting[:1]
	return []string{"Setting up openssl"}, nil
}

func (fake *fakeRoot) WriteAutomaticUpdates(_ context.Context, fields rootapi.AutomaticUpdatesFields) ([]string, error) {
	fake.note("write_automatic_updates")
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.automatic = fields
	return nil, nil
}

func (fake *fakeRoot) RestartServer(context.Context) ([]string, error) {
	fake.note("restart_server")
	return nil, nil
}

func (fake *fakeRoot) readCount() int {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.reads
}

// notes is a watcher that writes down what it is told, its entry always number 7.
type notes struct {
	lock sync.Mutex
	told []string
}

func (notes *notes) add(line string) {
	notes.lock.Lock()
	defer notes.lock.Unlock()
	notes.told = append(notes.told, line)
}

func (notes *notes) Begin(_ context.Context, _ string, phrases []string) {
	notes.add("begin " + strings.Join(phrases, ", "))
}

func (notes *notes) StepStarts(context.Context, int) bool { return true }

func (notes *notes) StepEnded(_ context.Context, position int, output []string, hasFailed bool) {
	notes.add(fmt.Sprintf("step %d failed %t: %s", position, hasFailed, strings.Join(output, " | ")))
}

func (notes *notes) End(_ context.Context, hasFailed bool) {
	notes.add(fmt.Sprintf("end failed %t", hasFailed))
}

func (notes *notes) Entry() int64 { return 7 }

func (notes *notes) want(t *testing.T, want ...string) {
	t.Helper()
	notes.lock.Lock()
	defer notes.lock.Unlock()
	if !slices.Equal(notes.told, want) {
		t.Errorf("the watcher was told\n%q, want\n%q", notes.told, want)
	}
}

// clock is a time that a test moves on.
type clock struct {
	lock   sync.Mutex
	moment time.Time
}

func (clock *clock) now() time.Time {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	return clock.moment
}

func (clock *clock) pass(length time.Duration) {
	clock.lock.Lock()
	defer clock.lock.Unlock()
	clock.moment = clock.moment.Add(length)
}

func newTestService(root *fakeRoot, runFiles fstest.MapFS) (*Service, *clock) {
	testClock := &clock{moment: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)}
	return New(root, runFiles, testClock.now), testClock
}

var twoUpdates = []rootapi.WaitingUpdate{
	{Package: "tar", Installed: "1.35+dfsg-4ubuntu0.4", Available: "1.35+dfsg-4ubuntu0.5", IsSecurity: true},
	{Package: "openssl", Installed: "3.5.1-1ubuntu2", Available: "3.5.1-1ubuntu3"},
}

// Rule: an answer is kept for 60 seconds, and a job that ends has the next read ask again.
func TestTheReadIsKeptFor60Seconds(t *testing.T) {
	root := &fakeRoot{waiting: twoUpdates}
	service, clock := newTestService(root, fstest.MapFS{})
	ctx := context.Background()
	for range 2 {
		if _, err := service.Updates(ctx); err != nil {
			t.Fatal(err)
		}
	}
	clock.pass(59 * time.Second)
	service.Updates(ctx)
	if reads := root.readCount(); reads != 1 {
		t.Fatalf("three reads within 59 seconds asked %d times, want once", reads)
	}
	clock.pass(time.Second)
	service.Updates(ctx)
	if reads := root.readCount(); reads != 2 {
		t.Fatalf("a read after 60 seconds asked %d times in all, want twice", reads)
	}
	if err := service.StartCheck(ctx, &notes{}); err != nil {
		t.Fatal(err)
	}
	service.Wait()
	service.Updates(ctx)
	if reads := root.readCount(); reads != 3 {
		t.Errorf("a read after a check asked %d times in all, want 3", reads)
	}
}

// Rule: Install all runs its two steps in the background, the second reading what waits anew;
// while it runs it is Running with its entry, and afterwards nothing runs.
func TestInstallRunsInTheBackground(t *testing.T) {
	held := make(chan struct{})
	root := &fakeRoot{waiting: twoUpdates, held: held}
	service, _ := newTestService(root, fstest.MapFS{})
	watcher := &notes{}
	if err := service.StartInstall(context.Background(), watcher); err != nil {
		t.Fatal(err)
	}
	if running := service.Running(); running != (Running{Job: Installing, Entry: 7}) {
		t.Errorf("while the install runs Running is %+v", running)
	}
	close(held)
	service.Wait()
	watcher.want(t,
		"begin Install the updates, Read what waits now",
		"step 0 failed false: Setting up openssl",
		"step 1 failed false: 1 update waits now.",
		"end failed false",
	)
	if running := service.Running(); running.Job != NoJob {
		t.Errorf("after the install Running is %+v", running)
	}
	updates, _ := service.Updates(context.Background())
	if len(updates.Waiting) != 1 {
		t.Errorf("after the install %d updates are kept, want the 1 read last", len(updates.Waiting))
	}
}

// Rule: while a check or an install runs, both and a restart are refused.
func TestOneJobAtATime(t *testing.T) {
	held := make(chan struct{})
	root := &fakeRoot{waiting: twoUpdates, held: held}
	service, _ := newTestService(root, fstest.MapFS{})
	ctx := context.Background()
	if err := service.StartCheck(ctx, &notes{}); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"a check":    service.StartCheck(ctx, &notes{}),
		"an install": service.StartInstall(ctx, &notes{}),
		"a restart":  service.Restart(ctx, &notes{}),
	} {
		if !errors.Is(err, ErrBusy) {
			t.Errorf("%s while a check runs answered %v, want ErrBusy", name, err)
		}
	}
	close(held)
	service.Wait()
	if err := service.Restart(ctx, &notes{}); err != nil {
		t.Errorf("a restart after the check: %v", err)
	}
	if !slices.Equal(root.asked, []string{"refresh_updates", "restart_server"}) {
		t.Errorf("the root service was asked for %q", root.asked)
	}
}

// Rule: a restart is one job of one step.
func TestRestart(t *testing.T) {
	root := &fakeRoot{}
	service, _ := newTestService(root, fstest.MapFS{})
	watcher := &notes{}
	if err := service.Restart(context.Background(), watcher); err != nil {
		t.Fatal(err)
	}
	watcher.want(t, "begin Restart the server", "step 0 failed false: ", "end failed false")
}

// Rule: saving Automatic updates sends both values and has the next read ask again.
func TestSetAutomatic(t *testing.T) {
	root := &fakeRoot{}
	service, _ := newTestService(root, fstest.MapFS{})
	ctx := context.Background()
	service.Updates(ctx)
	if err := service.SetAutomatic(ctx, true, false, &notes{}); err != nil {
		t.Fatal(err)
	}
	if root.automatic != (rootapi.AutomaticUpdatesFields{Install: true, Restart: false}) {
		t.Errorf("the root service was sent %+v", root.automatic)
	}
	service.Updates(ctx)
	if reads := root.readCount(); reads != 2 {
		t.Errorf("a read after saving asked %d times in all, want twice", reads)
	}
}

// Rule: a restart is needed while /run/reboot-required exists; the names of the list follow the
// package-name rule, each once, at most 20.
func TestRestartNeed(t *testing.T) {
	var listed []string
	for number := range 25 {
		listed = append(listed, fmt.Sprintf("package%d", number))
	}
	tooMany := "linux-image-generic\nlinux-image-generic\nBAD\nbad;name\nlibc6:amd64\n" + strings.Join(listed, "\n")
	for _, test := range []struct {
		name  string
		files fstest.MapFS
		want  RestartNeed
	}{
		{"no file", fstest.MapFS{"reboot-required.pkgs": {Data: []byte("libc6\n")}}, RestartNeed{}},
		{"no list", fstest.MapFS{"reboot-required": {}}, RestartNeed{IsNeeded: true}},
		{
			"a list", fstest.MapFS{"reboot-required": {}, "reboot-required.pkgs": {Data: []byte(tooMany)}},
			RestartNeed{IsNeeded: true, Packages: append([]string{"linux-image-generic", "libc6:amd64"}, listed[:18]...)},
		},
	} {
		service, _ := newTestService(&fakeRoot{}, test.files)
		need, err := service.RestartNeed()
		if err != nil {
			t.Fatal(err)
		}
		if need.IsNeeded != test.want.IsNeeded || !slices.Equal(need.Packages, test.want.Packages) {
			t.Errorf("%s: %+v, want %+v", test.name, need, test.want)
		}
	}
}
