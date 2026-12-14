package rootservice

import (
	"bytes"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
)

// pairStandIn stands in for systemd and the two programs: a started program "runs" the version
// its file in /usr/local/bin holds, and the started panel-web gives its proof of life as
// read_panel_update would.
type pairStandIn struct {
	fileRoot string

	lock         sync.Mutex
	actions      []string
	restarts     int
	rootRestarts int
	// isRestartingVersion makes the pair of this version restart in a loop.
	isRestartingVersion string
	// isRootRestartingVersion makes only panel-root of this version restart in a loop.
	isRootRestartingVersion string
	// staleProofVersion is a version whose panel-web gives a proof of life dated before the start.
	staleProofVersion string
	// withoutProofOfLife is a version whose panel-web never gives its proof of life.
	withoutProofOfLife string
	// rootAnswers replaces what the root service answers, when it is set.
	rootAnswers string
	// failing names actions that fail, such as "copy previous".
	failing map[string]bool
	// failFirst counts the first calls of an action that fail, as a call that collides with an
	// admin's restart does.
	failFirst map[string]int
}

func (pair *pairStandIn) versionOf(program string) string {
	content, _ := os.ReadFile(pair.fileRoot + programsFolder + "/" + program)
	_, version, _ := strings.Cut(string(content), " ")
	return version
}

func (pair *pairStandIn) Run(command Command) ([]byte, error) {
	pair.lock.Lock()
	defer pair.lock.Unlock()
	action := command.Arguments[0]
	pair.actions = append(pair.actions, action)
	if pair.failing[action] {
		return nil, exitedWith(1)
	}
	if pair.failFirst[action] > 0 {
		pair.failFirst[action]--
		return nil, exitedWith(1)
	}
	switch {
	case command.Program == journalctlProgram:
		return []byte("panel-web[1]: the database is of schema 11\n"), nil
	case action == "start":
		if version := pair.versionOf("panel-web"); version != pair.withoutProofOfLife {
			moment := time.Now().Unix()
			if version == pair.staleProofVersion {
				moment -= 3600
			}
			writeUpdateFile(pair.fileRoot+aliveFile, proofOfLife{Version: version, Moment: moment})
		}
	case action == "show":
		if pair.versionOf("panel-web") == pair.isRestartingVersion {
			pair.restarts++
		}
		if pair.versionOf("panel-root") == pair.isRootRestartingVersion {
			pair.rootRestarts++
		}
		return []byte("ActiveState=active\nNRestarts=" + strconv.Itoa(pair.restarts) + "\n\nActiveState=active\nNRestarts=" + strconv.Itoa(pair.rootRestarts) + "\n"), nil
	}
	return nil, nil
}

func (pair *pairStandIn) readRootVersion() (string, error) {
	if pair.rootAnswers != "" {
		return pair.rootAnswers, nil
	}
	return pair.versionOf("panel-root"), nil
}

func (pair *pairStandIn) actionsDone() []string {
	pair.lock.Lock()
	defer pair.lock.Unlock()
	return slices.Clone(pair.actions)
}

type applyMachine struct {
	unit   *UpdateUnit
	pair   *pairStandIn
	system *fakeSystem
}

// newApplyMachine has version 0.10.0 installed with its database, and 0.11.0 staged.
func newApplyMachine(t *testing.T) *applyMachine {
	t.Helper()
	fileRoot := newFileRoot(t)
	pair := &pairStandIn{fileRoot: fileRoot, failing: map[string]bool{}, failFirst: map[string]int{}}
	system := &fakeSystem{answerCommand: pair.Run}
	machine := &applyMachine{pair: pair, system: system, unit: &UpdateUnit{
		FileRoot: fileRoot, System: system, ReadRootVersion: pair.readRootVersion,
		FreeBytes:   func(string) (uint64, error) { return 1 << 40, nil },
		Own:         releaserules.Build{Version: runningVersion, Built: runningBuilt, Deploy: 1},
		WatchLength: 50 * time.Millisecond, LookPause: 5 * time.Millisecond,
		Logger: log.New(&bytes.Buffer{}, "", 0),
	}}
	// previous is left out: the first update of a server has none, and the unit makes it.
	for _, folder := range []string{incomingPart, stagedPart, programsFolder, panelStateFolder} {
		if err := os.MkdirAll(fileRoot+folder, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, program := range panelPrograms {
		writeFile(t, fileRoot+programsFolder+"/"+program, program+" "+runningVersion)
		writeFile(t, fileRoot+stagedPart+"/"+releaserules.TopFolder(newVersion)+"/build/"+program, program+" "+newVersion)
	}
	writeFile(t, fileRoot+incomingPart+"/"+releaserules.TarballName(newVersion), "tarball")
	writeFile(t, fileRoot+panelDatabase, "database of 0.10.0")
	if err := writeUpdateFile(fileRoot+stagedUpdateFile, stagedUpdate{Version: newVersion, Entry: updateEntry}); err != nil {
		t.Fatal(err)
	}
	return machine
}

func (machine *applyMachine) read(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(machine.unit.FileRoot + name)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(content)
}

func (machine *applyMachine) result(t *testing.T) rootapi.UpdateResult {
	t.Helper()
	result, err := readResult(machine.unit.FileRoot + resultFile)
	if err != nil || result == nil {
		t.Fatalf("the result: %v", err)
	}
	return *result
}

func inode(t *testing.T, path string) uint64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Sys().(*syscall.Stat_t).Ino
}

func TestApplyUpdateThatHolds(t *testing.T) {
	machine := newApplyMachine(t)
	before := inode(t, machine.unit.FileRoot+programsFolder+"/panel-web")
	if err := machine.unit.Apply(); err != nil {
		t.Fatal(err)
	}
	result := machine.result(t)
	if result.State != rootapi.UpdateDone || result.From != runningVersion || result.To != newVersion || result.Entry != updateEntry {
		t.Errorf("the result is %+v", result)
	}
	if got := machine.read(t, programsFolder+"/panel-root"); got != "panel-root "+newVersion {
		t.Errorf("panel-root holds %q", got)
	}
	if got := machine.read(t, previousPart+"/panel-web"); got != "panel-web "+runningVersion {
		t.Errorf("previous holds %q", got)
	}
	if got := machine.read(t, previousPart+"/panel.db"); got != "database of 0.10.0" {
		t.Errorf("the database copy holds %q", got)
	}
	if inode(t, machine.unit.FileRoot+programsFolder+"/panel-web") == before {
		t.Error("panel-web was written in place, not renamed over")
	}
	if machine.read(t, currentPart+"/"+releaserules.TopFolder(newVersion)+"/build/panel-web") == "" {
		t.Error("staged was not moved to current")
	}
	if names, _ := os.ReadDir(machine.unit.FileRoot + incomingPart); len(names) != 0 {
		t.Error("incoming was not emptied")
	}
	if isThere, _ := exists(machine.unit.FileRoot + swappedFile); isThere {
		t.Error("the mark of the swap outlived the update")
	}
	actions := machine.pair.actionsDone()
	if first := slices.Index(actions, "stop"); first < 0 || slices.Index(actions, "reset-failed") < first || slices.Index(actions, "start") < slices.Index(actions, "reset-failed") {
		t.Errorf("the actions were %q", actions)
	}
}

// Rule: when the new programs do not keep running or the root service answers the old version,
// the previous programs and the database as it was are put back and started.
func TestApplyUpdateGoesBack(t *testing.T) {
	cases := map[string]func(machine *applyMachine){
		"a restarting pair":                      func(machine *applyMachine) { machine.pair.isRestartingVersion = newVersion },
		"a restarting root service":              func(machine *applyMachine) { machine.pair.isRootRestartingVersion = newVersion },
		"a proof of life from before the update": func(machine *applyMachine) { machine.pair.staleProofVersion = newVersion },
		"no proof of life":                       func(machine *applyMachine) { machine.pair.withoutProofOfLife = newVersion },
		"the old root answers":                   func(machine *applyMachine) { machine.pair.rootAnswers = runningVersion },
		"a start that fails":                     func(machine *applyMachine) { machine.pair.failing["start"] = true },
		"step 5 fails": func(machine *applyMachine) {
			os.Remove(machine.unit.FileRoot + stagedPart + "/" + releaserules.TopFolder(newVersion) + "/build/panel-root")
		},
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			machine := newApplyMachine(t)
			prepare(machine)
			// The new panel-web takes a schema step: its database and a journal change.
			machine.system.whileRunning = func() {
				if machine.pair.versionOf("panel-web") == newVersion {
					os.WriteFile(machine.unit.FileRoot+panelDatabase, []byte("database of 0.11.0"), 0o600)
					os.WriteFile(machine.unit.FileRoot+panelJournal, []byte("journal"), 0o600)
				}
			}
			machine.unit.Apply()
			result := machine.result(t)
			wantState := rootapi.UpdateFailed
			if name == "a start that fails" {
				wantState = rootapi.UpdateNotPutBack
			}
			if result.State != wantState {
				t.Fatalf("the result is %+v, want %s", result, wantState)
			}
			if wantState == rootapi.UpdateNotPutBack {
				return
			}
			if got := machine.read(t, programsFolder+"/panel-web"); got != "panel-web "+runningVersion {
				t.Errorf("panel-web holds %q", got)
			}
			if got := machine.read(t, panelDatabase); got != "database of 0.10.0" {
				t.Errorf("the database holds %q", got)
			}
			if machine.read(t, panelJournal) != "" {
				t.Error("the journal the copy lacked is still there")
			}
			if names, _ := os.ReadDir(machine.unit.FileRoot + stagedPart); len(names) != 0 {
				t.Error("staged was not emptied")
			}
			if name != "step 5 fails" && !strings.Contains(machine.read(t, outputFile), "schema 11") {
				t.Errorf("the output holds %q", machine.read(t, outputFile))
			}
			actions := machine.pair.actionsDone()
			for position, action := range actions {
				if action == "start" && (position == 0 || actions[position-1] != "reset-failed") {
					t.Errorf("a start without reset-failed before it: %q", actions)
				}
			}
		})
	}
}

func TestApplyUpdateWithTooLittleRoomChangesNothing(t *testing.T) {
	machine := newApplyMachine(t)
	machine.unit.FreeBytes = func(string) (uint64, error) { return 0, nil }
	machine.unit.Apply()
	result := machine.result(t)
	if result.State != rootapi.UpdateFailed || !strings.HasPrefix(result.Reason, "there is not enough room for it") {
		t.Errorf("the result is %+v", result)
	}
	if got := machine.read(t, programsFolder+"/panel-web"); got != "panel-web "+runningVersion {
		t.Errorf("panel-web holds %q", got)
	}
	if actions := machine.pair.actionsDone(); len(actions) != 0 {
		t.Errorf("ran %q", actions)
	}
}

// Rule: a go-back that fails, or whose old pair does not hold, says not_put_back.
func TestApplyUpdateThatCannotGoBack(t *testing.T) {
	machine := newApplyMachine(t)
	machine.pair.isRestartingVersion = newVersion
	machine.pair.withoutProofOfLife = runningVersion
	machine.unit.Apply()
	if result := machine.result(t); result.State != rootapi.UpdateNotPutBack {
		t.Errorf("the result is %+v", result)
	}
}

// Rule: a run cut off after step 3 is read as cut off.
func TestApplyUpdateCutOffIsReadAsCutOff(t *testing.T) {
	machine := newApplyMachine(t)
	// The unit was killed after its stop: the result it wrote at its start says running.
	writeUpdateFile(machine.unit.FileRoot+resultFile, rootapi.UpdateResult{State: rootapi.UpdateRunning, Entry: updateEntry, From: runningVersion, To: newVersion, Started: 1})
	job := &job{system: &fakeSystem{answerCommand: func(Command) ([]byte, error) { return []byte("ActiveState=inactive\n"), nil }}, fileRoot: machine.unit.FileRoot}
	writeFile(t, machine.unit.FileRoot+updateUnitFile, "")
	current, err := job.freshUpdate()
	if err != nil || current.Result.State != rootapi.UpdateFailed || current.Result.Reason != rootapi.UpdateReasonCutOff {
		t.Errorf("read %+v, %v", current.Result, err)
	}
}

// Rule: a run cut off after the programs were swapped is taken back: the root service starts the
// unit again instead of closing the result, and the unit puts the previous programs and the
// database back under its watch before it writes the result as failed, cut off.
func TestApplyUpdateCutOffAfterTheSwapIsTakenBack(t *testing.T) {
	machine := newApplyMachine(t)
	fileRoot := machine.unit.FileRoot
	if err := machine.unit.putInPlace(newVersion, &updateProgress{}); err != nil {
		t.Fatal(err)
	}
	// The unit was killed in its watch, with the new pair running on a database it changed.
	writeUpdateFile(fileRoot+resultFile, rootapi.UpdateResult{State: rootapi.UpdateRunning, Entry: updateEntry, From: runningVersion, To: newVersion, Started: 1})
	writeFile(t, fileRoot+panelDatabase, "database of 0.11.0")
	var started []string
	job := &job{system: &fakeSystem{answerCommand: func(command Command) ([]byte, error) {
		if command.Arguments[0] == "start" {
			started = append(started, strings.Join(command.Arguments, " "))
		}
		return []byte("ActiveState=inactive\n"), nil
	}}, fileRoot: fileRoot}
	current, err := job.freshUpdate()
	if err != nil || current.Result.State != rootapi.UpdateRunning || !current.UnitRuns {
		t.Fatalf("read %+v, unit runs %v, %v; want the update running", current.Result, current.UnitRuns, err)
	}
	if want := []string{"start --no-block " + updateUnit}; !slices.Equal(started, want) {
		t.Fatalf("started %q, want %q", started, want)
	}

	// The unit starts with the new panel-root, the one in /usr/local/bin.
	machine.unit.Own = releaserules.Build{Version: newVersion, Built: runningBuilt + 1, Deploy: 1}
	machine.unit.Apply()
	result := machine.result(t)
	if result.State != rootapi.UpdateFailed || result.Reason != rootapi.UpdateReasonCutOff || result.From != runningVersion || result.To != newVersion {
		t.Errorf("the result is %+v", result)
	}
	if got := machine.read(t, programsFolder+"/panel-web"); got != "panel-web "+runningVersion {
		t.Errorf("panel-web holds %q", got)
	}
	if got := machine.read(t, panelDatabase); got != "database of 0.10.0" {
		t.Errorf("the database holds %q", got)
	}
	if isThere, _ := exists(fileRoot + swappedFile); isThere {
		t.Error("the mark of the swap is still there")
	}
}

// Rule: whether the old version was put back is decided by what holds after the go-back, not by
// one systemctl call along the way: a stop, a reset-failed or a start that fails once or twice is
// tried again, and the result is failed, cut off, with the old programs and database in place.
func TestApplyUpdateGoBackSurvivesFailingSystemctlCalls(t *testing.T) {
	machine := newApplyMachine(t)
	fileRoot := machine.unit.FileRoot
	if err := machine.unit.putInPlace(newVersion, &updateProgress{}); err != nil {
		t.Fatal(err)
	}
	writeUpdateFile(fileRoot+resultFile, rootapi.UpdateResult{State: rootapi.UpdateRunning, Entry: updateEntry, From: runningVersion, To: newVersion, Started: 1})
	machine.pair.failFirst["stop"], machine.pair.failFirst["reset-failed"], machine.pair.failFirst["start"] = 2, 2, 1
	machine.unit.Own = releaserules.Build{Version: newVersion, Built: runningBuilt + 1, Deploy: 1}
	machine.unit.Apply()
	result := machine.result(t)
	if result.State != rootapi.UpdateFailed || result.Reason != rootapi.UpdateReasonCutOff {
		t.Errorf("the result is %+v", result)
	}
	if got := machine.read(t, programsFolder+"/panel-web"); got != "panel-web "+runningVersion {
		t.Errorf("panel-web holds %q", got)
	}
}

// Rule: a take-back whose unit does not start is not_put_back.
func TestApplyUpdateTakeBackThatDoesNotStart(t *testing.T) {
	machine := newApplyMachine(t)
	fileRoot := machine.unit.FileRoot
	if err := machine.unit.putInPlace(newVersion, &updateProgress{}); err != nil {
		t.Fatal(err)
	}
	writeUpdateFile(fileRoot+resultFile, rootapi.UpdateResult{State: rootapi.UpdateRunning, Entry: updateEntry, From: runningVersion, To: newVersion, Started: 1})
	job := &job{system: &fakeSystem{answerCommand: func(command Command) ([]byte, error) {
		if command.Arguments[0] == "start" {
			return nil, exitedWith(1)
		}
		return []byte("ActiveState=inactive\n"), nil
	}}, fileRoot: fileRoot}
	current, err := job.freshUpdate()
	if err != nil || current.Result.State != rootapi.UpdateNotPutBack || current.UnitRuns {
		t.Errorf("read %+v, unit runs %v, %v; want not_put_back", current.Result, current.UnitRuns, err)
	}
}

// killPoint is where a test kills the update unit: at the nth call of a systemctl action, before
// that call runs, as systemctl kill leaves the files the unit wrote so far and runs nothing more.
type killPoint struct {
	action string
	nth    int
}

// unitKilled is what the stand-in panics with to end Apply where it stands.
type unitKilled struct{}

// Rule 19: wherever the update unit is killed, from the stop of the old pair to the watch of the
// new one, the next read of the result ends with the old programs and the old database in place
// and the result failed, cut off. Two kills land between the renames of the programs: a staged
// program that is missing makes its copy fail, and the unit is killed at the stop of its way back.
func TestApplyUpdateKilledAtEachStepIsTakenBack(t *testing.T) {
	stagedBuild := stagedPart + "/" + releaserules.TopFolder(newVersion) + "/build/"
	cases := map[string]struct {
		missingStaged string
		kill          killPoint
	}{
		"at the stop of the old pair":      {kill: killPoint{"stop", 1}},
		"after the mark, before panel-web": {missingStaged: "panel-web", kill: killPoint{"stop", 2}},
		"between panel-web and panel-root": {missingStaged: "panel-root", kill: killPoint{"stop", 2}},
		"after both programs":              {kill: killPoint{"reset-failed", 1}},
		"at the start of the new pair":     {kill: killPoint{"start", 1}},
		"in the watch of the new pair":     {kill: killPoint{"show", 1}},
	}
	for name, cut := range cases {
		t.Run(name, func(t *testing.T) {
			machine := newApplyMachine(t)
			fileRoot := machine.unit.FileRoot
			if cut.missingStaged != "" {
				os.Remove(fileRoot + stagedBuild + cut.missingStaged)
			}
			machine.unit.WatchLength = time.Hour
			calls := map[string]int{}
			isKilled := false
			machine.system.answerCommand = func(command Command) ([]byte, error) {
				action := command.Arguments[0]
				calls[action]++
				if !isKilled && action == cut.kill.action && calls[action] == cut.kill.nth {
					isKilled = true
					panic(unitKilled{})
				}
				return machine.pair.Run(command)
			}
			// The new panel-web takes a schema step while it runs.
			machine.system.whileRunning = func() {
				if machine.pair.versionOf("panel-web") == newVersion {
					os.WriteFile(fileRoot+panelDatabase, []byte("database of 0.11.0"), 0o600)
				}
			}
			func() {
				defer func() {
					if killed := recover(); killed != (unitKilled{}) {
						t.Fatalf("Apply was not killed at %v: %v", cut.kill, killed)
					}
				}()
				machine.unit.Apply()
			}()
			machine.unit.WatchLength = 50 * time.Millisecond

			isUnitStarted := false
			job := &job{system: &fakeSystem{answerCommand: func(command Command) ([]byte, error) {
				isUnitStarted = isUnitStarted || command.Arguments[0] == "start"
				return []byte("ActiveState=inactive\n"), nil
			}}, fileRoot: fileRoot}
			if _, err := job.freshUpdate(); err != nil {
				t.Fatal(err)
			}
			if isUnitStarted {
				machine.unit.Own = releaserules.Build{Version: machine.pair.versionOf("panel-root"), Built: runningBuilt + 1, Deploy: 1}
				machine.unit.Apply()
			}

			result := machine.result(t)
			if result.State != rootapi.UpdateFailed || result.Reason != rootapi.UpdateReasonCutOff {
				t.Errorf("the result is %+v, want failed, cut off", result)
			}
			for _, program := range panelPrograms {
				if got := machine.read(t, programsFolder+"/"+program); got != program+" "+runningVersion {
					t.Errorf("%s holds %q", program, got)
				}
			}
			if got := machine.read(t, panelDatabase); got != "database of 0.10.0" {
				t.Errorf("the database holds %q", got)
			}
			if isThere, _ := exists(fileRoot + swappedFile); isThere {
				t.Error("the mark of the swap is still there")
			}
		})
	}
}

func TestRunApplyUpdateDoesNothingUnlessRoot(t *testing.T) {
	if os.Getuid() == rootUid {
		t.Skip("the test runs as root")
	}
	if err := RunApplyUpdate("/nonexistent/socket"); err == nil || !strings.Contains(err.Error(), "runs as root only") {
		t.Errorf("RunApplyUpdate as uid %d: %v", os.Getuid(), err)
	}
}
