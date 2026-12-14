package services

import (
	"context"
	"errors"
)

// AdminPagePath is the address of System / services info at Admin level (021), which the
// message about a unit that went down leads to.
const AdminPagePath = "/admin/services"

const (
	// looksBeforeTelling is how many looks in a row must find a unit down before the admins are
	// told, so that a restart the look happens to meet tells nobody.
	looksBeforeTelling = 2
	// startedByConnection is the unit whose socket starts it with the first connection, so that
	// not running is its usual state.
	startedByConnection = "ssh.service"
)

// downWatch is what the looks remember of each unit. It lives in memory and starts again with
// the panel.
type downWatch struct {
	// looksDown is how many looks in a row found the unit down.
	looksDown map[string]int
	// isTold says the admins were told of the unit and it has not run since.
	isTold map[string]bool
}

func newDownWatch() downWatch {
	return downWatch{looksDown: map[string]int{}, isTold: map[string]bool{}}
}

// LookForDown is the services' part of the look every 60 seconds. A unit of the list that is
// loaded and enabled, is not ssh.service and was not stopped from the page, and that two looks in
// a row find not running, has every admin told once, while Administrator settings says so; the
// next message for it comes after it has run again. A unit stopped from the page that runs again
// is no longer kept as stopped.
func (service *Service) LookForDown(ctx context.Context) error {
	units, err := service.Units(ctx)
	if err != nil {
		return err
	}
	stopped, err := service.stoppedUnits(ctx)
	if err != nil {
		return err
	}
	service.downLock.Lock()
	defer service.downLock.Unlock()
	var failures []error
	for _, unit := range units {
		switch {
		case unit.Status == Running:
			delete(service.down.looksDown, unit.Unit)
			delete(service.down.isTold, unit.Unit)
			if stopped[unit.Unit] {
				failures = append(failures, service.forgetStopped(ctx, unit.Unit))
			}
		case unit.Unit == startedByConnection || !unit.IsEnabled || stopped[unit.Unit]:
			delete(service.down.looksDown, unit.Unit)
		default:
			service.down.looksDown[unit.Unit]++
			failures = append(failures, service.tellOfDownUnit(ctx, unit))
		}
	}
	return errors.Join(failures...)
}

// tellOfDownUnit tells the admins of a unit the look found down, when that is due.
func (service *Service) tellOfDownUnit(ctx context.Context, unit Unit) error {
	isDue := service.down.looksDown[unit.Unit] >= looksBeforeTelling && !service.down.isTold[unit.Unit]
	if !isDue || !service.isTellingAdmins() {
		return nil
	}
	subject := unit.Name + " is not running"
	text := subject + ". System / services info shows its state and starts it again: " + AdminPagePath
	if err := service.tellAdmins(ctx, subject, text); err != nil {
		return err
	}
	service.down.isTold[unit.Unit] = true
	return nil
}
