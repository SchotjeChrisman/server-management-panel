package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/logparse"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/version"
)

// This file holds read_services and control_service, over the fixed list of units in carerules,
// and read_root_version. A unit and an action reach a command line only as one of those lists.

const (
	dpkgQueryProgram    = "/usr/bin/dpkg-query"
	serviceReadLimit    = 10 * time.Second
	serviceControlLimit = 120 * time.Second
	serviceProperties   = "--property=Id,LoadState,ActiveState,SubState,UnitFileState,MemoryCurrent,ActiveEnterTimestamp"
	// packagesMissingStatus is dpkg-query's exit when a package named is not installed; it
	// prints the others all the same.
	packagesMissingStatus = 1
	// serviceJournalLines is how many of a unit's journal lines a failed control answers with.
	serviceJournalLines = 20
	unitActive          = "active"
	unitNotFound        = "not-found"
	maxVersionBytes     = 100
	versionCharacters   = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.+~:-"
	// systemdMomentPrefix begins a moment of systemctl show --timestamp=unix.
	systemdMomentPrefix = "@"
	// Ubuntu runs ssh.service through ssh.socket: the service sits inactive until someone connects,
	// and since 26.04 a new install enables the socket alone and leaves the service disabled.
	sshUnit     = "ssh.service"
	sshSocket   = "ssh.socket"
	unitRunning = "running"
	unitEnabled = "enabled"
)

var (
	errNoService       = errors.New("that unit is not one of the panel's services")
	errNoServiceAction = errors.New("the action is start, stop or restart")
)

// readServices answers the state of every unit of the list and the version of its package.
func (job *job) readServices(rootapi.NoFields) (jsontext.Value, error) {
	arguments := []string{"show", "--timestamp=unix", serviceProperties, "--"}
	for _, service := range carerules.Services {
		arguments = append(arguments, service.Unit)
	}
	arguments = append(arguments, sshSocket)
	output, err := job.system.Run(Command{Program: systemctlProgram, Arguments: arguments, Timeout: serviceReadLimit})
	if err != nil {
		job.sayOutputOf(output)
		return nil, withCode(rootapi.CodeFailed, err)
	}
	blocks := map[string]map[string]string{}
	for _, block := range logparse.ParseShowBlocks(string(output)) {
		blocks[block["Id"]] = block
	}
	versions, err := job.readPackageVersions()
	if err != nil {
		return nil, err
	}
	services := rootapi.Services{Units: []rootapi.UnitState{}}
	for _, service := range carerules.Services {
		state := unitStateOf(service, blocks[service.Unit], versions[service.Package])
		if service.Unit == sshUnit && state.ActiveState != unitActive && blocks[sshSocket]["ActiveState"] == unitActive {
			state.ActiveState, state.SubState = unitActive, unitRunning
		}
		if service.Unit == sshUnit && state.UnitFileState != unitEnabled && blocks[sshSocket]["UnitFileState"] == unitEnabled {
			state.UnitFileState = unitEnabled
		}
		services.Units = append(services.Units, state)
	}
	return marshalResult(services)
}

// unitStateOf reads a unit's block of systemctl show; a unit systemd printed no block of counts
// as not found.
func unitStateOf(service carerules.Service, block map[string]string, version string) rootapi.UnitState {
	state := rootapi.UnitState{Unit: service.Unit, LoadState: unitNotFound, Version: version}
	if block == nil {
		return state
	}
	state.LoadState = block["LoadState"]
	state.ActiveState = block["ActiveState"]
	state.SubState = block["SubState"]
	state.UnitFileState = block["UnitFileState"]
	// "[not set]" and the largest number, systemd's "infinity", are no figure.
	if memory, err := strconv.ParseInt(block["MemoryCurrent"], 10, 64); err == nil && memory >= 0 {
		state.MemoryBytes = memory
	}
	if moment, isMoment := strings.CutPrefix(block["ActiveEnterTimestamp"], systemdMomentPrefix); isMoment {
		state.ActiveSinceUnix, _ = strconv.ParseInt(moment, 10, 64)
	}
	return state
}

// readPackageVersions asks dpkg for the versions of the packages of the list, by package. A
// package that is not installed has none.
func (job *job) readPackageVersions() (map[string]string, error) {
	arguments := []string{"--show", "--showformat", "${Package} ${Version}\n"}
	for _, service := range carerules.Services {
		arguments = append(arguments, service.Package)
	}
	output, err := job.system.Run(Command{Program: dpkgQueryProgram, Arguments: arguments, Timeout: serviceReadLimit})
	if status, hasEnded := exitStatus(err); err != nil && !(hasEnded && status == packagesMissingStatus) {
		job.sayOutputOf(output)
		return nil, withCode(rootapi.CodeFailed, err)
	}
	versions := map[string]string{}
	for line := range strings.Lines(string(output)) {
		name, version, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		if isServicePackage(name) && isPackageVersion(version) {
			versions[name] = version
		}
	}
	return versions, nil
}

func isServicePackage(name string) bool {
	for _, service := range carerules.Services {
		if service.Package == name {
			return true
		}
	}
	return false
}

// isPackageVersion says whether a text is a version of a package: 1 to 100 of letters, digits
// and ".+~:-".
func isPackageVersion(text string) bool {
	return text != "" && len(text) <= maxVersionBytes &&
		!strings.ContainsFunc(text, func(character rune) bool { return !strings.ContainsRune(versionCharacters, character) })
}

// controlService starts, stops or restarts the unit and is done when the unit is then in the state
// asked for: active after start and restart, not active after stop.
func (job *job) controlService(fields rootapi.ServiceFields) error {
	if _, isService := carerules.ServiceOf(fields.Unit); !isService {
		return errNoService
	}
	if !carerules.IsServiceAction(fields.Action) {
		return errNoServiceAction
	}
	actionOutput, actionErr := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{fields.Action, "--", fields.Unit}, Timeout: serviceControlLimit})
	state, err := job.activeStateOf(fields.Unit)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	wantsActive := fields.Action != carerules.ActionStop
	if (state == unitActive) == wantsActive {
		job.say("%s is %s", fields.Unit, state)
		return nil
	}
	if actionErr != nil {
		job.sayOutputOf(actionOutput)
		job.say("%v", actionErr)
	}
	job.sayJournalOf(fields.Unit, serviceJournalLines, "short-iso")
	return withCode(rootapi.CodeFailed, fmt.Errorf("%s is %s after %s", fields.Unit, state, fields.Action))
}

// activeStateOf reads the unit's ActiveState.
func (job *job) activeStateOf(unit string) (string, error) {
	output, err := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"show", "--property=ActiveState", "--", unit}, Timeout: serviceReadLimit})
	if err != nil {
		job.sayOutputOf(output)
		return "", err
	}
	blocks := logparse.ParseShowBlocks(string(output))
	if len(blocks) != 1 || blocks[0]["ActiveState"] == "" {
		return "", fmt.Errorf("systemctl show said nothing of the state of %s", unit)
	}
	return blocks[0]["ActiveState"], nil
}

// readRootVersion answers the version built into this program.
func (job *job) readRootVersion(rootapi.NoFields) (jsontext.Value, error) {
	return marshalResult(rootapi.RootVersion{Version: version.Number})
}
