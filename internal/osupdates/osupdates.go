// Package osupdates holds Operating system updates (029): which updates wait, Check now and
// Install all as jobs that run in the background, whether a restart is needed and the restart
// itself, and Ubuntu's automatic updates.
//
// Where what is:
//
//	osupdates.go  the service, the read of what waits and how long it is kept, automatic updates
//	jobs.go       Check now and Install all, one at a time, in the background
//	restart.go    whether a restart is needed, and the restart
//
// It reaches the root service through RootService. Nothing of it is stored in the database: apt
// and the files under /run are asked each time, so the page never disagrees with the server.
package osupdates

import (
	"context"
	"errors"
	"io/fs"
	"sync"
	"time"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// KeptFor is how long a read of what waits is handed out again: apt's simulation takes a while.
const KeptFor = 60 * time.Second

// RootService is what this package asks of the root service. Its errors are those of
// rootapi.Client.
type RootService interface {
	ReadUpdates(ctx context.Context) (rootapi.Updates, error)
	RefreshUpdates(ctx context.Context) ([]string, error)
	InstallUpdates(ctx context.Context) ([]string, error)
	WriteAutomaticUpdates(ctx context.Context, fields rootapi.AutomaticUpdatesFields) ([]string, error)
	RestartServer(ctx context.Context) ([]string, error)
}

// Service reads and installs the updates and restarts the server.
type Service struct {
	rootService RootService
	// runFiles is /run, where packages note that they need a restart.
	runFiles fs.FS
	now      func() time.Time

	readLock sync.Mutex
	updates  rootapi.Updates
	// readAt is when updates was read; the zero time: never, or forgotten after a change.
	readAt time.Time

	jobLock sync.Mutex
	running Running
	jobs    sync.WaitGroup
}

// New builds the service. runFiles is the folder /run, now the clock.
func New(rootService RootService, runFiles fs.FS, now func() time.Time) *Service {
	return &Service{rootService: rootService, runFiles: runFiles, now: now}
}

// IsNotInstalled says whether the root service answered that the server lacks the panel's apt
// units, so that nothing about updates can be read or done.
func IsNotInstalled(err error) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable
}

// Updates returns what waits, in apt's order, and Automatic updates as apt has them in effect.
// The caller must not change the list.
func (service *Service) Updates(ctx context.Context) (rootapi.Updates, error) {
	service.readLock.Lock()
	defer service.readLock.Unlock()
	if !service.readAt.IsZero() && service.now().Sub(service.readAt) < KeptFor {
		return service.updates, nil
	}
	return service.readAnew(ctx)
}

// readAnew asks the root service and keeps the answer. The caller holds readLock.
func (service *Service) readAnew(ctx context.Context) (rootapi.Updates, error) {
	updates, err := service.rootService.ReadUpdates(ctx)
	if err != nil {
		return rootapi.Updates{}, err
	}
	service.updates, service.readAt = updates, service.now()
	return updates, nil
}

// forgetUpdates has the next read ask the root service, after something changed what waits.
func (service *Service) forgetUpdates() {
	service.readLock.Lock()
	defer service.readLock.Unlock()
	service.readAt = time.Time{}
}

// What Activity calls saving Automatic updates, as its entry and its one step.
const (
	WhatAutomatic  = "Save the automatic updates"
	writeAutomatic = "Write apt's configuration"
)

// SetAutomatic writes whether Ubuntu installs updates by itself and whether it restarts the server
// when one needs it, as one job of one step. When apt does not take the file, the job fails with
// a *steps.FailedError and the file that was there stays.
func (service *Service) SetAutomatic(ctx context.Context, install, restart bool, watcher steps.Watcher) error {
	defer service.forgetUpdates()
	write := steps.Step{Phrase: writeAutomatic, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteAutomaticUpdates(ctx, rootapi.AutomaticUpdatesFields{Install: install, Restart: restart})
	}}
	return steps.Run(ctx, watcher, "", []steps.Step{write}, nil)
}
