package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/rootapi"
)

// This file holds the operations of operating-system updates: read_updates, refresh_updates and
// install_updates, write_automatic_updates and restart_server. apt-get update and the upgrade run
// in two units of their own, without a sandbox, since the packages' scripts need the whole system.
//
// refresh_updates and install_updates take the apt lock first, or are answered busy, and hold it
// while their unit runs. Inside it they take the one-operation lock twice, once to check and once
// to read the unit's output, and give it back while the unit runs. Nothing takes the apt lock
// while it holds the one-operation lock.

const (
	aptGetProgram    = "/usr/bin/apt-get"
	aptConfigProgram = "/usr/bin/apt-config"
	aptOutputFolder  = "/var/lib/server-panel-updates"
	aptUpdateUnit    = "server-panel-apt-update.service"
	aptUpgradeUnit   = "server-panel-apt-upgrade.service"
	// automaticUpdatesFile is the panel's part of apt's configuration; until an admin saves,
	// there is none and Ubuntu's own setting stands.
	automaticUpdatesFile     = "/etc/apt/apt.conf.d/52server-panel"
	automaticUpdatesTemplate = "automatic-updates.tmpl"

	simulateLimit  = 60 * time.Second
	aptConfigLimit = 10 * time.Second
	// maxAptOutputBytes is how much of the end of a unit's output file is read; the answer keeps
	// its last maxOutputLines lines.
	maxAptOutputBytes = 65536

	// The two values of Automatic updates in apt's configuration, and what they hold when on.
	unattendedUpgradeName = "APT::Periodic::Unattended-Upgrade"
	automaticRebootName   = "Unattended-Upgrade::Automatic-Reboot"
	unattendedUpgradeOff  = "0"
	automaticRebootOn     = "true"
	instPrefix            = "Inst "
	// unitSucceeded is a unit's Result when its last run ended well.
	unitSucceeded = "success"
	// unitLookPause is how long the root service waits between two looks at a unit's state.
	unitLookPause = time.Second
)

var (
	errAptNotInstalled         = errors.New("the units for operating system updates are not installed; run deploy/install-server-care.sh")
	errAptUnitRuns             = errors.New("operating system updates are being checked or installed")
	errAutomaticUpdatesNotRead = errors.New("apt's configuration does not have the values written; the file that was there was put back")
)

// aptUnit is a unit an operation starts: where its output goes and how long it may run.
type aptUnit struct {
	unit       string
	outputFile string
	limit      time.Duration
}

// aptUnitOperations are the operations that start an apt unit. The server serves them beside
// operateOneAtATime.
var aptUnitOperations = map[rootapi.Operation]aptUnit{
	rootapi.RefreshUpdates: {unit: aptUpdateUnit, outputFile: "check-output", limit: 330 * time.Second},
	rootapi.InstallUpdates: {unit: aptUpgradeUnit, outputFile: "output", limit: 3660 * time.Second},
}

func (job *job) checkAptIsInstalled() error {
	return job.checkInstalled(errAptNotInstalled, aptGetProgram, aptOutputFolder,
		"/etc/systemd/system/"+aptUpdateUnit, "/etc/systemd/system/"+aptUpgradeUnit)
}

// readUpdates asks apt what an upgrade would install now; the simulation needs no network and
// writes nothing.
func (job *job) readUpdates(rootapi.NoFields) (jsontext.Value, error) {
	if err := job.checkAptIsInstalled(); err != nil {
		return nil, err
	}
	output, err := job.system.Run(Command{Program: aptGetProgram, Arguments: []string{"--simulate", "--with-new-pkgs", "upgrade"}, Timeout: simulateLimit})
	if err != nil {
		job.sayOutputOf(output)
		return nil, withCode(rootapi.CodeFailed, err)
	}
	updates := waitingUpdatesOf(string(output))
	values, err := job.readAptConfiguration()
	if err != nil {
		return nil, err
	}
	updates.AutomaticInstall = isAutomaticInstallOn(values)
	updates.AutomaticRestart = values[automaticRebootName] == automaticRebootOn
	return marshalResult(updates)
}

// waitingUpdatesOf reads the Inst lines of the simulation: at most the cap, and the lines that do
// not fit their form counted.
func waitingUpdatesOf(output string) rootapi.Updates {
	updates := rootapi.Updates{Waiting: []rootapi.WaitingUpdate{}}
	for line := range strings.Lines(output) {
		line = strings.TrimSuffix(line, "\n")
		if !strings.HasPrefix(line, instPrefix) {
			continue
		}
		waiting, isUpdate := logparse.ParseInstLine(line)
		switch {
		case !isUpdate:
			updates.SkippedLines++
		case len(updates.Waiting) == rootapi.MaxWaitingUpdates:
			updates.HasMore = true
		default:
			updates.Waiting = append(updates.Waiting, rootapi.WaitingUpdate(waiting))
		}
	}
	return updates
}

// isAutomaticInstallOn: apt's daily run installs while the value is there and not "0".
func isAutomaticInstallOn(values map[string]string) bool {
	value, isSet := values[unattendedUpgradeName]
	return isSet && value != unattendedUpgradeOff
}

// readAptConfiguration runs apt-config dump and returns its values by name.
func (job *job) readAptConfiguration() (map[string]string, error) {
	output, err := job.system.Run(Command{Program: aptConfigProgram, Arguments: []string{"dump"}, Timeout: aptConfigLimit})
	if err != nil {
		job.sayOutputOf(output)
		return nil, withCode(rootapi.CodeFailed, err)
	}
	return aptValuesOf(string(output)), nil
}

// aptValuesOf reads the lines `Name "value";` of apt-config dump; other lines are left out.
func aptValuesOf(dump string) map[string]string {
	values := map[string]string{}
	for line := range strings.Lines(dump) {
		name, quoted, hasValue := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		quoted, isEnded := strings.CutSuffix(quoted, ";")
		value, err := strconv.Unquote(quoted)
		if hasValue && isEnded && err == nil && strings.HasPrefix(quoted, `"`) {
			values[name] = value
		}
	}
	return values
}

// writeAutomaticUpdates writes the panel's apt file and keeps it only when apt then reads the two
// values from it.
func (job *job) writeAutomaticUpdates(fields rootapi.AutomaticUpdatesFields) error {
	if err := job.checkAptIsInstalled(); err != nil {
		return err
	}
	content, err := render(automaticUpdatesTemplate, fields)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if err := job.stage(automaticUpdatesFile, content); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	kept, err := job.keptFiles(filepath.Dir(automaticUpdatesFile), func(fileName string) bool { return fileName == filepath.Base(automaticUpdatesFile) })
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	values, err := job.readAptConfiguration()
	if err == nil && (isAutomaticInstallOn(values) != fields.Install || (values[automaticRebootName] == automaticRebootOn) != fields.Restart) {
		err = errAutomaticUpdatesNotRead
	}
	if err != nil {
		return withCode(rootapi.CodeFailed, errors.Join(err, job.putBackKept(kept)))
	}
	return failedUnlessCoded(job.dropKept(kept))
}

// restartServer restarts the server. systemd answers before it goes down.
func (job *job) restartServer(rootapi.NoFields) error {
	if err := job.run(Command{Program: systemctlProgram, Arguments: []string{"reboot"}}); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("the server restarts")
	return nil
}

// operateAptUnit runs refresh_updates or install_updates as the lines at the top of this file say.
func (server *Server) operateAptUnit(request rootapi.Request, unit aptUnit) rootapi.Answer {
	job := server.newJob()
	err := server.runAptUnit(job, request, unit)
	return server.answerOf(job, request, nil, err)
}

func (server *Server) runAptUnit(job *job, request rootapi.Request, unit aptUnit) error {
	if !server.aptLock.TryLock() {
		return withCode(rootapi.CodeBusy, errAptUnitRuns)
	}
	defer server.aptLock.Unlock()
	var err error
	server.alone(func() { err = job.checkAptUnitMayStart(request) })
	if err != nil {
		return err
	}
	deadline := time.Now().Add(unit.limit)
	if _, startErr := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"start", unit.unit}, Timeout: unit.limit}); startErr != nil {
		job.say("systemctl start: %v", startErr)
	}
	// An upgrade that re-executes systemd cuts systemctl start off while the unit goes on, so
	// the unit's own result decides, once it has ended.
	result, waitErr := job.waitForUnitResult(unit.unit, deadline)
	server.alone(func() { job.sayAptOutput(unit) })
	if waitErr != nil {
		return withCode(rootapi.CodeFailed, waitErr)
	}
	if result != unitSucceeded {
		return withCode(rootapi.CodeFailed, fmt.Errorf("%s ended with the result %q", unit.unit, result))
	}
	return nil
}

// checkAptUnitMayStart refuses on a server without apt's units, and while either of them runs
// what a root service before a restart started.
func (job *job) checkAptUnitMayStart(request rootapi.Request) error {
	if _, err := readFields[rootapi.NoFields](request.Fields); err != nil {
		return withCode(rootapi.CodeInvalid, err)
	}
	if err := job.checkAptIsInstalled(); err != nil {
		return err
	}
	for _, unit := range []string{aptUpdateUnit, aptUpgradeUnit} {
		if err := job.checkUnitIsIdle(unit, errAptUnitRuns); err != nil {
			return err
		}
	}
	return nil
}

// waitForUnitResult reads the unit's state once a second until it no longer runs, and returns
// its Result then. A look that fails is tried again the next second.
func (job *job) waitForUnitResult(unit string, deadline time.Time) (string, error) {
	for {
		output, err := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"show", unit, "--property=ActiveState,Result"}})
		if err == nil {
			blocks := logparse.ParseShowBlocks(string(output))
			if len(blocks) == 1 && blocks[0]["ActiveState"] != "" && !isUnitRunning(blocks[0]["ActiveState"]) {
				return blocks[0]["Result"], nil
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("%s still runs after the operation's limit", unit)
		}
		time.Sleep(unitLookPause)
	}
}

func isUnitRunning(activeState string) bool {
	return slices.Contains(unitRunningStates, activeState)
}

// sayAptOutput adds the last lines of the unit's output file to the output.
func (job *job) sayAptOutput(unit aptUnit) {
	text, err := readTail(job.path(aptOutputFolder+"/"+unit.outputFile), maxAptOutputBytes)
	if err != nil {
		job.say("the output of %s was not read: %v", unit.unit, err)
		return
	}
	job.sayOutputOf([]byte(text))
}
