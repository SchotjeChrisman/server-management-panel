package services

import (
	"context"
	"errors"
	"time"

	"serverpanel/internal/monitorrules"
)

// AdminPagePath is the address of System / services info at Admin level (021), which the
// message about a unit that went down leads to.
const AdminPagePath = "/admin/services"

const (
	// looksBeforeTelling is how many looks in a row must find a unit down before the admins are
	// told, so that a restart the look happens to meet tells nobody.
	looksBeforeTelling = 2
	// quietAfterStart is the time after panel-web started in which a unit that does not run may
	// still be one systemd is about to start.
	quietAfterStart = monitorrules.QuietSecondsAfterStart * time.Second
)

// downWatch is what the looks remember of each unit. It lives in memory and starts again with
// the panel.
type downWatch struct {
	// looksDown is how many looks in a row found the unit down.
	looksDown map[string]int
	// isTold says the admins were told of the unit and it has not run since.
	isTold map[string]bool
	// lastLook is what the last look found of each watched unit; isLooked is false before the
	// first look and after a look that could not read the units.
	lastLook []UnitDown
	isLooked bool
}

// UnitDown is what the last look found of a watched unit, for the alert rule "Service stops".
type UnitDown struct {
	Unit string
	Name string
	// LooksDown is how many looks in a row found the unit down; 0 when it runs.
	LooksDown int
	// IsKnown is false while the unit is starting and in the first two minutes after the start.
	IsKnown bool
}

// ErrNotLooked says the last look could not read the units, or none has looked yet.
var ErrNotLooked = errors.New("the look at the services has not read them")

// DownUnits returns what the last look found of every watched unit.
func (service *Service) DownUnits() ([]UnitDown, error) {
	service.downLock.Lock()
	defer service.downLock.Unlock()
	if !service.down.isLooked {
		return nil, ErrNotLooked
	}
	return service.down.lastLook, nil
}

// forgetLastLook is what a look that could not read the units leaves: nothing known.
func (service *Service) forgetLastLook() {
	service.downLock.Lock()
	defer service.downLock.Unlock()
	service.down.lastLook, service.down.isLooked = nil, false
}

func newDownWatch() downWatch {
	return downWatch{looksDown: map[string]int{}, isTold: map[string]bool{}}
}

// LookForDown is the services' part of the look every 60 seconds. It watches every unit of the
// list that is loaded and enabled and was not stopped from the page. A watched unit the look finds
// down adds one to its count, has its outage begun and a start by the panel asked for, and once
// two looks in a row found it down every admin is told once, while Administrator settings says so;
// the next message for it comes after it has run again. A unit that runs ends the count and the
// outage, and one stopped from the page that runs again is no longer kept as stopped.
//
// A unit that is starting, and any unit that does not run in the first two minutes after the
// panel started, is not known: its count and its outage stay as they are and nothing is started.
func (service *Service) LookForDown(ctx context.Context) error {
	units, err := service.Units(ctx)
	if err != nil {
		service.forgetLastLook()
		return err
	}
	stopped, err := service.stoppedUnits(ctx)
	if err != nil {
		service.forgetLastLook()
		return err
	}
	moment := service.now()
	isQuiet := moment.Sub(service.startedAt) < quietAfterStart
	service.downLock.Lock()
	defer service.downLock.Unlock()
	var failures []error
	keepsOutage := map[string]bool{}
	var lastLook []UnitDown
	for _, unit := range units {
		seen := UnitDown{Unit: unit.Unit, Name: unit.Name, IsKnown: true}
		switch {
		case unit.Status == Running:
			delete(service.down.looksDown, unit.Unit)
			delete(service.down.isTold, unit.Unit)
			if stopped[unit.Unit] {
				failures = append(failures, service.forgetStopped(ctx, unit.Unit))
			}
		case !unit.IsEnabled || stopped[unit.Unit]:
			delete(service.down.looksDown, unit.Unit)
			continue
		case unit.Status == Starting || isQuiet:
			keepsOutage[unit.Unit] = true
			seen.LooksDown, seen.IsKnown = service.down.looksDown[unit.Unit], false
		default:
			keepsOutage[unit.Unit] = true
			service.down.looksDown[unit.Unit]++
			seen.LooksDown = service.down.looksDown[unit.Unit]
			failures = append(failures,
				service.beginOutage(ctx, unit.Unit, moment),
				service.askStart(ctx, unit.Unit, moment),
				service.tellOfDownUnit(ctx, unit))
		}
		lastLook = append(lastLook, seen)
	}
	service.down.lastLook, service.down.isLooked = lastLook, true
	failures = append(failures, service.endOutagesBut(ctx, keepsOutage, moment))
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
