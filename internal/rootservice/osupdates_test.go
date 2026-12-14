package rootservice

import (
	"encoding/json/v2"
	"errors"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// The output of apt-get --simulate --with-new-pkgs upgrade with an upgrade of a security suite,
// one of two suites, a new package, and a line that breaks its form.
const simulatedUpgrade = `NOTE: This is only a simulation!
Reading package lists...
The following packages will be upgraded:
  tar libc6 linux-image-6
Inst tar [1.35+dfsg-4ubuntu0.4] (1.35+dfsg-4ubuntu0.5 Ubuntu:26.04/resolute-security [amd64])
Inst libc6 [2.42-0ubuntu3] (2.42-0ubuntu3.1 Ubuntu:26.04/resolute-updates, Ubuntu:26.04/resolute-security [amd64])
Inst linux-image-6 (6.17.0-12.12 Ubuntu:26.04/resolute-updates [amd64])
Inst ; rm -rf / [1] (2 x [amd64])
Conf tar (1.35+dfsg-4ubuntu0.5 Ubuntu:26.04/resolute-security [amd64])
`

// aptMachine is a machine with apt's units installed. Its apt-config prints what apt would read
// from the panel's file, unless configuration is set; its systemctl shows the unit states of
// states in turn, the last one for good.
type aptMachine struct {
	t             *testing.T
	server        *Server
	system        *fakeSystem
	job           *job
	configuration string
	startErr      error
	idleState     string
	states        []string
	output        string
}

func newAptMachine(t *testing.T) *aptMachine {
	t.Helper()
	system := &fakeSystem{}
	server, _ := newTestServer(t, system)
	machine := &aptMachine{t: t, server: server, system: system, job: server.newJob(), idleState: "inactive", states: []string{"ActiveState=inactive\nResult=success\n"}}
	for _, file := range []string{aptGetProgram, "/etc/systemd/system/" + aptUpdateUnit, "/etc/systemd/system/" + aptUpgradeUnit} {
		writeFile(t, machine.job.path(file), "")
	}
	for _, folder := range []string{aptOutputFolder, "/etc/apt/apt.conf.d"} {
		if err := os.MkdirAll(machine.job.path(folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	system.answerCommand = machine.answer
	return machine
}

func (machine *aptMachine) answer(command Command) ([]byte, error) {
	switch {
	case command.Program == aptGetProgram:
		return []byte(simulatedUpgrade), nil
	case command.Program == aptConfigProgram:
		return []byte(machine.dump()), nil
	case command.Arguments[0] == "is-active":
		return []byte(machine.idleState + "\n"), exitedWith(3)
	case command.Arguments[0] == "start":
		writeFile(machine.t, machine.job.path(aptOutputFolder+"/"+aptUnitOperations[rootapi.InstallUpdates].outputFile), machine.output)
		writeFile(machine.t, machine.job.path(aptOutputFolder+"/"+aptUnitOperations[rootapi.RefreshUpdates].outputFile), machine.output)
		return nil, machine.startErr
	case command.Arguments[0] == "show":
		state := machine.states[0]
		if len(machine.states) > 1 {
			machine.states = machine.states[1:]
		}
		return []byte(state), nil
	}
	return nil, nil
}

// dump is what apt-config dump prints: Ubuntu's own values, and the panel's file's after them.
func (machine *aptMachine) dump() string {
	if machine.configuration != "" {
		return machine.configuration
	}
	dump := "APT::Periodic::Update-Package-Lists \"1\";\nAPT::Periodic::Unattended-Upgrade \"1\";\n"
	content, err := os.ReadFile(machine.job.path(automaticUpdatesFile))
	if err != nil {
		return dump
	}
	for line := range strings.Lines(string(content)) {
		if !strings.HasPrefix(line, "//") {
			dump += line
		}
	}
	return dump
}

func (machine *aptMachine) readUpdates() rootapi.Updates {
	machine.t.Helper()
	var updates rootapi.Updates
	if err := json.Unmarshal(ask(machine.t, machine.job, rootapi.ReadUpdates, rootapi.NoFields{}), &updates); err != nil {
		machine.t.Fatal(err)
	}
	return updates
}

func (machine *aptMachine) startUnit(operation rootapi.Operation) rootapi.Answer {
	machine.t.Helper()
	return machine.server.operateAptUnit(requestFor(machine.t, operation, rootapi.NoFields{}), aptUnitOperations[operation])
}

func TestReadUpdatesAnswersTheInstLines(t *testing.T) {
	machine := newAptMachine(t)

	updates := machine.readUpdates()

	want := rootapi.Updates{
		Waiting: []rootapi.WaitingUpdate{
			{Package: "tar", Installed: "1.35+dfsg-4ubuntu0.4", Available: "1.35+dfsg-4ubuntu0.5", IsSecurity: true},
			{Package: "libc6", Installed: "2.42-0ubuntu3", Available: "2.42-0ubuntu3.1", IsSecurity: true},
			{Package: "linux-image-6", Installed: "", Available: "6.17.0-12.12", IsSecurity: false},
		},
		SkippedLines: 1, AutomaticInstall: true,
	}
	if !reflect.DeepEqual(updates, want) {
		t.Errorf("read %+v, want %+v", updates, want)
	}
	wantCommands := [][]string{{"/usr/bin/apt-get", "--simulate", "--with-new-pkgs", "upgrade"}, {"/usr/bin/apt-config", "dump"}}
	if commands := machine.system.commandsRun(); !reflect.DeepEqual(commands, wantCommands) {
		t.Errorf("ran %q, want %q", commands, wantCommands)
	}
}

func TestReadUpdatesReadsAutomaticUpdatesAsAptHasThem(t *testing.T) {
	tests := []struct {
		dump                 string
		wantInstall, restart bool
	}{
		{"APT::Periodic::Unattended-Upgrade \"1\";\n", true, false},
		{"APT::Periodic::Unattended-Upgrade \"0\";\nUnattended-Upgrade::Automatic-Reboot \"true\";\n", false, true},
		{"Unattended-Upgrade::Automatic-Reboot \"false\";\n", false, false},
		{"APT::Periodic::Unattended-Upgrade \"always\";\nUnattended-Upgrade::Automatic-Reboot \"TRUE\";\n", true, false},
		{"APT::Periodic::Unattended-Upgrade 1;\n", false, false},
	}
	for _, test := range tests {
		machine := newAptMachine(t)
		machine.configuration = test.dump
		updates := machine.readUpdates()
		if updates.AutomaticInstall != test.wantInstall || updates.AutomaticRestart != test.restart {
			t.Errorf("from %q read install %v and restart %v, want %v and %v", test.dump, updates.AutomaticInstall, updates.AutomaticRestart, test.wantInstall, test.restart)
		}
	}
}

func TestReadUpdatesAnswersAtMostItsCap(t *testing.T) {
	var output strings.Builder
	for range rootapi.MaxWaitingUpdates + 1 {
		output.WriteString("Inst tar [1] (2 Ubuntu:26.04/resolute-updates [amd64])\n")
	}
	updates := waitingUpdatesOf(output.String())
	if len(updates.Waiting) != rootapi.MaxWaitingUpdates || !updates.HasMore {
		t.Errorf("answered %d updates and more %v, want %d and more", len(updates.Waiting), updates.HasMore, rootapi.MaxWaitingUpdates)
	}
}

func TestWriteAutomaticUpdatesAgainstTheGoldenFiles(t *testing.T) {
	tests := map[string]rootapi.AutomaticUpdatesFields{
		"automatic-updates-on":               {Install: true, Restart: false},
		"automatic-updates-off-with-restart": {Install: false, Restart: true},
	}
	for golden, fields := range tests {
		t.Run(golden, func(t *testing.T) {
			machine := newAptMachine(t)

			ask(t, machine.job, rootapi.WriteAutomaticUpdates, fields)

			checkGolden(t, golden, []byte(readFile(t, machine.job.path(automaticUpdatesFile))))
			if entries, _ := os.ReadDir(machine.job.path("/etc/apt/apt.conf.d")); len(entries) != 1 {
				t.Errorf("apt's folder holds %v, want the panel's file alone", entries)
			}
		})
	}
}

func TestWriteAutomaticUpdatesPutsTheOldFileBackWhenAptReadsOtherValues(t *testing.T) {
	machine := newAptMachine(t)
	ask(t, machine.job, rootapi.WriteAutomaticUpdates, rootapi.AutomaticUpdatesFields{Install: true})
	before := filesOf(t, machine.job)
	// A file of someone else's, named after the panel's, wins.
	machine.configuration = "APT::Periodic::Unattended-Upgrade \"1\";\nUnattended-Upgrade::Automatic-Reboot \"false\";\n"

	wantCode(t, machine.job, rootapi.WriteAutomaticUpdates, rootapi.AutomaticUpdatesFields{Install: false, Restart: true}, rootapi.CodeFailed)

	if after := filesOf(t, machine.job); !reflect.DeepEqual(after, before) {
		t.Errorf("the files changed:\nbefore: %q\nafter:  %q", before, after)
	}
}

func TestTheUpdateOperationsRefuseWithoutAptsUnits(t *testing.T) {
	for _, missing := range []string{aptGetProgram, aptOutputFolder, "/etc/systemd/system/" + aptUpgradeUnit} {
		t.Run(missing, func(t *testing.T) {
			machine := newAptMachine(t)
			if err := os.RemoveAll(machine.job.path(missing)); err != nil {
				t.Fatal(err)
			}
			filesBefore := filesOf(t, machine.job)

			wantCode(t, machine.job, rootapi.ReadUpdates, rootapi.NoFields{}, rootapi.CodeUnreachable)
			wantCode(t, machine.job, rootapi.WriteAutomaticUpdates, rootapi.AutomaticUpdatesFields{}, rootapi.CodeUnreachable)
			wantRefusal(t, machine.startUnit(rootapi.RefreshUpdates), rootapi.CodeUnreachable)
			wantRefusal(t, machine.startUnit(rootapi.InstallUpdates), rootapi.CodeUnreachable)
			checkNothingWasDone(t, machine.job, filesBefore)
		})
	}
}

func TestRefreshUpdatesStartsItsUnitAndAnswersWithItsOutput(t *testing.T) {
	machine := newAptMachine(t)
	machine.output = "Hit:1 http://archive.ubuntu.com/ubuntu resolute InRelease\nReading package lists...\n"

	answer := machine.startUnit(rootapi.RefreshUpdates)

	wantAnswerOK(t, answer)
	if !slices.Contains(answer.Output, "Reading package lists...") {
		t.Errorf("output %q, want the unit's output", answer.Output)
	}
	wantStart := []string{"/usr/bin/systemctl", "start", "server-panel-apt-update.service"}
	if commands := machine.system.commandsRun(); !slices.ContainsFunc(commands, func(command []string) bool { return slices.Equal(command, wantStart) }) {
		t.Errorf("ran %q, want %q", commands, wantStart)
	}
}

// Seen in stage 1: an upgrade that re-executes systemd cuts systemctl start off with exit 1 while
// the unit goes on to succeed.
func TestInstallUpdatesWaitsForTheUnitsOwnResult(t *testing.T) {
	machine := newAptMachine(t)
	machine.startErr = exitedWith(1)
	machine.states = []string{"ActiveState=activating\nResult=success\n", "ActiveState=inactive\nResult=success\n"}
	machine.output = strings.Repeat("Unpacking a package ...\n", 100) + "Setting up libc6 (2.42-0ubuntu3.1) ...\n"

	answer := machine.startUnit(rootapi.InstallUpdates)

	wantAnswerOK(t, answer)
	if last := answer.Output[len(answer.Output)-1]; last != "Setting up libc6 (2.42-0ubuntu3.1) ..." {
		t.Errorf("the output ends with %q, want the unit's last line", last)
	}
	if len(answer.Output) != maxOutputLines {
		t.Errorf("the output has %d lines, want %d", len(answer.Output), maxOutputLines)
	}
	shows := 0
	for _, command := range machine.system.commandsRun() {
		if slices.Equal(command, []string{"/usr/bin/systemctl", "show", "server-panel-apt-upgrade.service", "--property=ActiveState,Result"}) {
			shows++
		}
	}
	if shows != 2 {
		t.Errorf("looked at the unit %d times, want 2", shows)
	}
}

func TestInstallUpdatesFailsWhenTheUnitFailed(t *testing.T) {
	machine := newAptMachine(t)
	machine.startErr = exitedWith(1)
	machine.states = []string{"ActiveState=failed\nResult=exit-code\n"}
	machine.output = "E: Could not get lock /var/lib/dpkg/lock-frontend\n"

	answer := machine.startUnit(rootapi.InstallUpdates)

	wantRefusal(t, answer, rootapi.CodeFailed)
	if !slices.Contains(answer.Output, "E: Could not get lock /var/lib/dpkg/lock-frontend") {
		t.Errorf("output %q, want the unit's output", answer.Output)
	}
}

func TestTheAptUnitsAreStartedOneAtATime(t *testing.T) {
	machine := newAptMachine(t)
	machine.idleState = "activating"
	wantRefusal(t, machine.startUnit(rootapi.RefreshUpdates), rootapi.CodeBusy)

	machine.idleState = "inactive"
	machine.server.aptLock.Lock()
	wantRefusal(t, machine.startUnit(rootapi.InstallUpdates), rootapi.CodeBusy)
	machine.server.aptLock.Unlock()

	for _, command := range machine.system.commandsRun() {
		if command[1] == "start" {
			t.Errorf("ran %q, want no unit started", command)
		}
	}
}

func TestTheAptUnitsHaveTheirLimits(t *testing.T) {
	machine := newAptMachine(t)
	limits := map[string]time.Duration{}
	machine.system.answerCommand = func(command Command) ([]byte, error) {
		if command.Program == systemctlProgram && command.Arguments[0] == "start" {
			limits[command.Arguments[1]] = command.Timeout
		}
		return machine.answer(command)
	}
	wantAnswerOK(t, machine.startUnit(rootapi.RefreshUpdates))
	wantAnswerOK(t, machine.startUnit(rootapi.InstallUpdates))
	want := map[string]time.Duration{aptUpdateUnit: 330 * time.Second, aptUpgradeUnit: 3660 * time.Second}
	if !reflect.DeepEqual(limits, want) {
		t.Errorf("gave the units %v, want %v", limits, want)
	}
}

func TestRestartServer(t *testing.T) {
	system := &fakeSystem{}
	job := newJob(t, system)
	ask(t, job, rootapi.RestartServer, rootapi.NoFields{})
	if commands := system.commandsRun(); !reflect.DeepEqual(commands, [][]string{{"/usr/bin/systemctl", "reboot"}}) {
		t.Errorf("ran %q, want systemctl reboot", commands)
	}
	system.commandErr = errors.New("Failed to reboot")
	wantCode(t, job, rootapi.RestartServer, rootapi.NoFields{}, rootapi.CodeFailed)
}
