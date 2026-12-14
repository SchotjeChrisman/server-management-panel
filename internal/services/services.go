// Package services holds what System / services info shows and does (021, 072, 087): the state
// of the units of carerules.Services, Start, Stop and Restart of one of them, the message to the
// admins when one goes down, and the figures of the machine the panel reads itself. It also holds
// Service uptime (052): the outages of the watched units and their starts by the panel.
//
// Where what is:
//
//	services.go  the service, the read of the units and how long it is kept
//	control.go   Start, Stop and Restart, and the units stopped from the page
//	down.go      the look that counts the units that are down, tells the admins and asks for starts
//	starts.go    the starts by the panel, run one after the other apart from the look
//	outages.go   the tables of outages and starts, and how long their rows are kept
//	uptime.go    what 052 shows of each unit
//	system.go    uptime, load, memory, processors and the system's name
//
// It reaches the root service through RootService, and the admins through the function the
// program hands it.
package services

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"sync"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
)

// Schema holds the table of this package, for accounts.UpgradeSchemaTo: the units an admin
// stopped from the page and nothing has started since.
const Schema = `
CREATE TABLE stopped_services (
	unit TEXT PRIMARY KEY
) STRICT;
`

// KeptFor is how long a read of the units is handed out again, so that the pages of all three
// levels cost one read.
const KeptFor = 10 * time.Second

// RootService is what this package asks of the root service.
type RootService interface {
	ReadServices(ctx context.Context) (rootapi.Services, error)
	ControlService(ctx context.Context, fields rootapi.ServiceFields) ([]string, error)
}

// TellAdmins sends every admin one message from the server.
type TellAdmins func(ctx context.Context, subject, text string) error

// Machine is what the figures of the machine are read from: its files from the root folder on,
// so that /proc/uptime is "proc/uptime", and the number of processors.
type Machine struct {
	Files      fs.FS
	Processors int
}

// Status is the state of a unit as the pages name it.
type Status string

const (
	Running  Status = "Running"
	Stopped  Status = "Stopped"
	Failed   Status = "Failed"
	Starting Status = "Starting"
	Stopping Status = "Stopping"
)

// Unit is one service of the list that systemd has loaded.
type Unit struct {
	// Unit is systemd's name, "proftpd.service", and Name the one the pages show, "proftpd".
	Unit    string
	Name    string
	Purpose string
	// Version is the package's version as the pages show it; empty: the package is not installed.
	Version   string
	Status    Status
	IsEnabled bool
	// MemoryBytes and RunningSince are known only while the unit runs; 0 and the zero time
	// otherwise, and when systemd has no figure.
	MemoryBytes  int64
	RunningSince time.Time
}

// Service reads and controls the units.
type Service struct {
	database        *sql.DB
	rootService     RootService
	machine         Machine
	isTellingAdmins func() bool
	tellAdmins      TellAdmins
	now             func() time.Time

	readLock sync.Mutex
	units    []Unit
	// readAt is when units was read; the zero time: never, or forgotten after a change.
	readAt time.Time

	downLock sync.Mutex
	down     downWatch
	// startedAt is when the panel built the service, which is when panel-web started.
	startedAt time.Time
	starts    starter
}

// New builds the service. isTellingAdmins says whether Administrator settings has the admins
// told of a unit that went down, and tellAdmins tells them. now is the clock; the look's first
// two minutes count from the moment New is called.
func New(database *sql.DB, rootService RootService, machine Machine, isTellingAdmins func() bool, tellAdmins TellAdmins, now func() time.Time) *Service {
	return &Service{
		database: database, rootService: rootService, machine: machine, isTellingAdmins: isTellingAdmins, tellAdmins: tellAdmins, now: now,
		down: newDownWatch(), startedAt: now(), starts: newStarter(),
	}
}

// Units returns the services of the list that systemd has loaded, in the list's order. The
// caller must not change the list.
func (service *Service) Units(ctx context.Context) ([]Unit, error) {
	service.readLock.Lock()
	defer service.readLock.Unlock()
	if !service.readAt.IsZero() && service.now().Sub(service.readAt) < KeptFor {
		return service.units, nil
	}
	read, err := service.rootService.ReadServices(ctx)
	if err != nil {
		return nil, err
	}
	var units []Unit
	for _, state := range read.Units {
		listed, isListed := carerules.ServiceOf(state.Unit)
		if !isListed || state.LoadState != loadedState {
			continue
		}
		units = append(units, unitOf(listed, state))
	}
	service.units, service.readAt = units, service.now()
	return units, nil
}

// forgetUnits has the next read ask the root service, after a change of a unit.
func (service *Service) forgetUnits() {
	service.readLock.Lock()
	defer service.readLock.Unlock()
	service.readAt = time.Time{}
}

// What systemd says of a unit.
const (
	loadedState  = "loaded"
	enabledState = "enabled"
)

func unitOf(listed carerules.Service, state rootapi.UnitState) Unit {
	unit := Unit{
		Unit: listed.Unit, Name: NameOf(listed.Unit), Purpose: listed.Purpose, Version: ShownVersion(state.Version),
		Status: statusOf(state.ActiveState), IsEnabled: state.UnitFileState == enabledState,
	}
	if unit.Status != Running {
		return unit
	}
	unit.MemoryBytes = state.MemoryBytes
	if state.ActiveSinceUnix > 0 {
		unit.RunningSince = time.Unix(state.ActiveSinceUnix, 0)
	}
	return unit
}

// statusOf names systemd's ActiveState. A unit that reloads runs all the while, and one in a
// state systemd may add later counts as stopped.
func statusOf(activeState string) Status {
	switch activeState {
	case "active", "reloading", "refreshing":
		return Running
	case "failed":
		return Failed
	case "activating":
		return Starting
	case "deactivating":
		return Stopping
	}
	return Stopped
}

const unitSuffix = ".service"

// NameOf is the name a page shows for a unit: "proftpd" for proftpd.service.
func NameOf(unit string) string {
	return strings.TrimSuffix(unit, unitSuffix)
}

// ShownVersion is a package's version as the pages show it: without its epoch and cut before
// the first "-", "+" or "~", so "1:10.2p1-2ubuntu3.8" is "10.2p1".
func ShownVersion(version string) string {
	if _, withoutEpoch, hasEpoch := strings.Cut(version, ":"); hasEpoch {
		version = withoutEpoch
	}
	if end := strings.IndexAny(version, "-+~"); end >= 0 {
		version = version[:end]
	}
	return version
}
