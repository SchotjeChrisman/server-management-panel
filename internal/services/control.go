package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// ErrUnknown means a unit outside the list or an action other than start, stop and restart.
var ErrUnknown = errors.New("no such service or action")

// ControlPhrase is what Start, Stop or Restart of a unit is called in Activity, as its entry and
// its one step: "Start proftpd". action is one of carerules' three.
func ControlPhrase(action, unit string) string {
	return capitalized(action) + " " + NameOf(unit)
}

func capitalized(word string) string {
	return strings.ToUpper(word[:1]) + word[1:]
}

// Control starts, stops or restarts a unit of the list as one job of one step about the unit's
// name. The job fails, with a *steps.FailedError, when the unit is not in the state asked for
// afterwards. A stop that worked is kept until something starts the unit, so that the look does
// not take the unit for one that went down.
func (service *Service) Control(ctx context.Context, unit, action string, watcher steps.Watcher) error {
	if _, isListed := carerules.ServiceOf(unit); !isListed || !carerules.IsServiceAction(action) {
		return ErrUnknown
	}
	defer service.forgetUnits()
	control := steps.Step{Phrase: ControlPhrase(action, unit), Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.ControlService(ctx, rootapi.ServiceFields{Unit: unit, Action: action})
	}}
	return steps.Run(ctx, watcher, NameOf(unit), []steps.Step{control}, func(ctx context.Context) error {
		if action == carerules.ActionStop {
			return service.noteStopped(ctx, unit)
		}
		return service.forgetStopped(ctx, unit)
	})
}

func (service *Service) noteStopped(ctx context.Context, unit string) error {
	if _, err := service.database.ExecContext(ctx, "INSERT INTO stopped_services (unit) VALUES (?) ON CONFLICT DO NOTHING", unit); err != nil {
		return fmt.Errorf("note that %s was stopped: %w", unit, err)
	}
	return nil
}

func (service *Service) forgetStopped(ctx context.Context, unit string) error {
	if _, err := service.database.ExecContext(ctx, "DELETE FROM stopped_services WHERE unit = ?", unit); err != nil {
		return fmt.Errorf("forget that %s was stopped: %w", unit, err)
	}
	return nil
}

// stoppedUnits returns the units stopped from the page that nothing has started since.
func (service *Service) stoppedUnits(ctx context.Context) (map[string]bool, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT unit FROM stopped_services")
	if err != nil {
		return nil, fmt.Errorf("read the stopped services: %w", err)
	}
	defer rows.Close()
	stopped := map[string]bool{}
	for rows.Next() {
		var unit string
		if err := rows.Scan(&unit); err != nil {
			return nil, fmt.Errorf("read the stopped services: %w", err)
		}
		stopped[unit] = true
	}
	return stopped, rows.Err()
}
