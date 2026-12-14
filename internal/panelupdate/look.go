package panelupdate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

// The automatic look runs every hour and once a minute after panel-web starts. While "Update the
// panel automatically" is ticked and the panel can check, it checks as Check now does once 24
// hours have passed since its last check, by the panel, and updates to what that offers. When
// other entries run, the update waits for the next look, without a new check.

// automaticEvery is how long an automatic check waits after the one before.
const automaticEvery = 24 * time.Hour

// looks is the one row of panel_update_looks.
type looks struct {
	lastAutomatic time.Time
	lastTold      string
}

// Look is the automatic look. watcherFor gives the watcher of an update the panel starts.
func (service *Service) Look(ctx context.Context, watcherFor func(what string) Watcher) {
	if !service.reach.IsAutomatic() || service.CheckReach() != nil {
		return
	}
	if version := service.takePending(); version != "" {
		service.updateAutomatically(ctx, version, watcherFor)
		return
	}
	stored, err := service.readLooks(ctx)
	if err != nil {
		log.Printf("the automatic look for panel updates did not run: %v", err)
		return
	}
	if service.now().Sub(stored.lastAutomatic) < automaticEvery {
		return
	}
	stored.lastAutomatic = service.now()
	if err := service.writeLooks(ctx, stored); err != nil {
		log.Printf("the automatic look for panel updates did not run: %v", err)
		return
	}
	outcome, err := service.Check(ctx, ByPanel)
	if err != nil {
		log.Printf("the automatic check for panel updates did not run: %v", err)
		return
	}
	if outcome.IsOffered() {
		service.updateAutomatically(ctx, outcome.Release.Version.Text, watcherFor)
	}
}

// updateAutomatically updates as Update panel does, started by the panel, or keeps the version for
// the next look while other entries run.
func (service *Service) updateAutomatically(ctx context.Context, version string, watcherFor func(what string) Watcher) {
	err := service.Update(ctx, version, watcherFor(WhatUpdate(version)))
	var busy *BusyError
	switch {
	case errors.As(err, &busy):
		service.lock.Lock()
		service.pending = version
		service.lock.Unlock()
	case err != nil:
		log.Printf("the automatic update of the panel to %s did not start: %v", version, err)
	}
}

func (service *Service) takePending() string {
	service.lock.Lock()
	defer service.lock.Unlock()
	version := service.pending
	service.pending = ""
	return version
}

func (service *Service) readLooks(ctx context.Context) (looks, error) {
	var stored looks
	var lastAutomatic int64
	const statement = "SELECT last_automatic, last_told FROM panel_update_looks WHERE only_row = 1"
	err := service.database.QueryRowContext(ctx, statement).Scan(&lastAutomatic, &stored.lastTold)
	if errors.Is(err, sql.ErrNoRows) {
		return looks{}, nil
	}
	if err != nil {
		return looks{}, fmt.Errorf("read the last look for panel updates: %w", err)
	}
	if lastAutomatic != 0 {
		stored.lastAutomatic = time.Unix(lastAutomatic, 0)
	}
	return stored, nil
}

func (service *Service) writeLooks(ctx context.Context, stored looks) error {
	lastAutomatic := int64(0)
	if !stored.lastAutomatic.IsZero() {
		lastAutomatic = stored.lastAutomatic.Unix()
	}
	const statement = `INSERT INTO panel_update_looks (only_row, last_automatic, last_told) VALUES (1, ?, ?)
		ON CONFLICT (only_row) DO UPDATE SET last_automatic = excluded.last_automatic, last_told = excluded.last_told`
	if _, err := service.database.ExecContext(ctx, statement, lastAutomatic, stored.lastTold); err != nil {
		return fmt.Errorf("write the last look for panel updates: %w", err)
	}
	return nil
}
