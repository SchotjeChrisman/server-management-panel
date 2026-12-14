package services

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/steps"
)

// startWindow is the time in which the panel starts one unit at most monitorrules.MaxServiceStarts
// times.
const startWindow = monitorrules.ServiceStartWindowSeconds * time.Second

// starter hands the starts the look asks for to the goroutine of StartWhenAsked. A unit is asked
// for once until its start has ended, so the channel never holds more than the list's units and
// the look never waits on it.
type starter struct {
	asked chan string

	lock      sync.Mutex
	isWaiting map[string]bool
}

func newStarter() starter {
	return starter{asked: make(chan string, len(carerules.Services)), isWaiting: map[string]bool{}}
}

func (starter *starter) isWaitingFor(unit string) bool {
	starter.lock.Lock()
	defer starter.lock.Unlock()
	return starter.isWaiting[unit]
}

func (starter *starter) ask(unit string) {
	starter.lock.Lock()
	starter.isWaiting[unit] = true
	starter.lock.Unlock()
	starter.asked <- unit
}

func (starter *starter) ended(unit string) {
	starter.lock.Lock()
	defer starter.lock.Unlock()
	delete(starter.isWaiting, unit)
}

// askStart has the unit started by the panel, unless its start waits or runs already or the
// panel started it as often as it may within the hour before the moment.
func (service *Service) askStart(ctx context.Context, unit string, moment time.Time) error {
	if service.starts.isWaitingFor(unit) {
		return nil
	}
	var started int
	err := service.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM service_starts WHERE unit = ? AND moment > ?",
		unit, moment.Add(-startWindow).Unix()).Scan(&started)
	if err != nil {
		return fmt.Errorf("count the starts of %s: %w", unit, err)
	}
	if started >= monitorrules.MaxServiceStarts {
		return nil
	}
	service.starts.ask(unit)
	return nil
}

// StartWhenAsked starts the units the look asks for, one after the other, until ctx ends. Each
// start is an Activity entry "Start <unit>" whose watcher watch makes, started by the panel. It
// runs apart from the look because systemctl start takes as long as the unit takes to start.
func (service *Service) StartWhenAsked(ctx context.Context, watch func(what string) steps.Watcher) {
	for {
		select {
		case <-ctx.Done():
			return
		case unit := <-service.starts.asked:
			service.startForPanel(ctx, unit, watch)
		}
	}
}

// startForPanel notes the start before it runs, so that a start that never ends still counts
// against the hour's starts.
func (service *Service) startForPanel(ctx context.Context, unit string, watch func(what string) steps.Watcher) {
	defer service.starts.ended(unit)
	_, err := service.database.ExecContext(ctx, "INSERT INTO service_starts (unit, moment) VALUES (?, ?)", unit, service.now().Unix())
	if err != nil {
		log.Printf("%s was not started: note the start: %v", NameOf(unit), err)
		return
	}
	phrase := ControlPhrase(carerules.ActionStart, unit)
	if err := service.Control(ctx, unit, carerules.ActionStart, watch(phrase)); err != nil {
		log.Printf("%s failed: %v", phrase, err)
	}
}
