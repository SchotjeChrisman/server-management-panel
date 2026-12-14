package ips

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// follower is the watcher of these tests: it writes down what a job tells it, and before the
// step at stopBefore it answers that the job is not to go on.
type follower struct {
	told       []string
	stopBefore int
}

func (follower *follower) Begin(ctx context.Context, subject string, steps []string) {
	follower.told = append(follower.told, "begin "+subject+": "+strings.Join(steps, ", "))
}

func (follower *follower) StepStarts(ctx context.Context, position int) bool {
	return position != follower.stopBefore
}

func (follower *follower) StepEnded(ctx context.Context, position int, output []string, hasFailed bool) {
	follower.told = append(follower.told, fmt.Sprintf("step %d ended, failed %t: %s", position, hasFailed, strings.Join(output, " | ")))
}

func (follower *follower) End(ctx context.Context, hasFailed bool) {
	follower.told = append(follower.told, fmt.Sprintf("end, failed %t", hasFailed))
}

func (follower *follower) want(t *testing.T, want ...string) {
	t.Helper()
	if got := strings.Join(follower.told, "\n"); got != strings.Join(want, "\n") {
		t.Errorf("the watcher was told\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

// Rule: a change of the address list is a job of two steps, about the addresses that changed,
// which are the ticked ones as the list has them, each once.
func TestAChangeOfTheListTellsTheWatcherItsSteps(t *testing.T) {
	ctx := context.Background()
	fixture := newFixture(t)
	boss := fixture.account("boss")
	fixture.put(Address{Address: serverAddress, Status: Server}, Address{Address: second, Status: Free}, Address{Address: third, Status: Free})

	added := &follower{stopBefore: -1}
	if err := fixture.service.Add(ctx, boss, fourth, netmask, added); err != nil {
		t.Fatal(err)
	}
	added.want(t,
		"begin "+fourth+": Write default sites, Reload web server",
		"step 0 ended, failed false: wrote the default sites", "step 1 ended, failed false: ",
		"end, failed false",
	)

	deleted := &follower{stopBefore: -1}
	if err := fixture.service.Delete(ctx, boss, []string{third, second, third}, deleted); err != nil {
		t.Fatal(err)
	}
	deleted.want(t,
		"begin "+third+", "+second+": Write default sites, Reload web server",
		"step 0 ended, failed false: wrote the default sites", "step 1 ended, failed false: ",
		"end, failed false",
	)
}

// Rule: what the root service says about a failed test goes to the watcher, for the Activity
// entry, with the reason behind it.
func TestAFailedChangeOfTheListTellsTheWatcherTheOutput(t *testing.T) {
	fixture := newFixture(t)
	fixture.put(Address{Address: serverAddress, Status: Server})
	fixture.webServer.failReload = &rootapi.RefusedError{Reason: "the web server did not accept its configuration"}
	fixture.webServer.output = []string{"AH00526: Syntax error on line 3 of panel-other.example.conf"}
	watcher := &follower{stopBefore: -1}

	if answer := answerOf(fixture.service.Add(context.Background(), fixture.account("boss"), second, netmask, watcher)); answer != "failed" {
		t.Errorf("the answer is %q, want a failure", answer)
	}
	watcher.want(t,
		"begin "+second+": Write default sites, Reload web server",
		"step 0 ended, failed false: wrote the default sites",
		"step 1 ended, failed true: AH00526: Syntax error on line 3 of panel-other.example.conf | the web server did not accept its configuration",
		"end, failed true",
	)
}

// Rule: Stop works between steps, and a stopped change of the list is undone like a failed one.
func TestAStoppedChangeOfTheListIsUndone(t *testing.T) {
	ctx := context.Background()
	for stopBefore, asked := range map[int][]string{0: nil, 1: {"write"}} {
		fixture := newFixture(t)
		boss := fixture.account("boss")
		fixture.put(Address{Address: serverAddress, Status: Server}, Address{Address: second, Status: Free})
		before := fixture.list()
		changes := map[string]func() error{
			"add": func() error { return fixture.service.Add(ctx, boss, third, netmask, &follower{stopBefore: stopBefore}) },
			"delete": func() error {
				return fixture.service.Delete(ctx, boss, []string{second}, &follower{stopBefore: stopBefore})
			},
		}
		for name, change := range changes {
			fixture.webServer.asked = nil
			if err := change(); !errors.Is(err, steps.ErrStopped) {
				t.Errorf("%s, stopped before step %d: the answer is %v, want that it was stopped", name, stopBefore, err)
			}
			if len(fixture.webServer.asked) != len(asked) {
				t.Errorf("%s, stopped before step %d: the root service was asked %v", name, stopBefore, fixture.webServer.asked)
			}
			fixture.wantList(before)
		}
	}
}
