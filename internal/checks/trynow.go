package checks

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"time"

	"serverpanel/internal/monitorrules"
)

// ErrTestedTooOften refuses a "Test now" over its caps.
var ErrTestedTooOften = errors.New("Wait a moment before testing again.")

// testCounts counts in memory the "Test now" runs of each account: their starts in the window,
// and whether one runs.
type testCounts struct {
	lock    sync.Mutex
	started map[string][]time.Time
	running map[string]bool
}

func newTestCounts() *testCounts {
	return &testCounts{started: map[string][]time.Time{}, running: map[string]bool{}}
}

// take notes a start for the account when it has room: one at a moment, and
// monitorrules.MaxTestsPerAccount in monitorrules.TestWindowSeconds.
func (counts *testCounts) take(username string, moment time.Time) bool {
	counts.lock.Lock()
	defer counts.lock.Unlock()
	window := monitorrules.TestWindowSeconds * time.Second
	started := counts.started[username]
	for len(started) > 0 && moment.Sub(started[0]) >= window {
		started = started[1:]
	}
	counts.started[username] = started
	if counts.running[username] || len(started) >= monitorrules.MaxTestsPerAccount {
		return false
	}
	counts.started[username] = append(started, moment)
	counts.running[username] = true
	return true
}

func (counts *testCounts) end(username string) {
	counts.lock.Lock()
	defer counts.lock.Unlock()
	delete(counts.running, username)
}

// Test runs the check a form describes once for the account that asks, under the reach rule and
// outside the runner's room, and stores nothing. It returns the check as read with its result.
func (service *Service) Test(ctx context.Context, asker string, owner Owner, kind monitorrules.Kind, typed url.Values) (Check, Result, error) {
	sites, err := service.reach.Sites(ctx)
	if err != nil {
		return Check{}, Result{}, err
	}
	check, err := service.read(form{owner: owner, kind: kind, typed: typed, sites: sites})
	if err != nil {
		return Check{}, Result{}, err
	}
	if !service.tests.take(asker, service.now()) {
		return Check{}, Result{}, ErrTestedTooOften
	}
	defer service.tests.end(asker)
	return check, service.ask(ctx, check, sites), nil
}
