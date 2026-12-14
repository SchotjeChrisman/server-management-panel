package rootservice

import (
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/version"
)

// serviceMachine answers systemctl show of the services with shown, dpkg-query with packages and
// dpkgErr, and the state of one unit with state, after action fails with actionErr.
type serviceMachine struct {
	system    *fakeSystem
	job       *job
	shown     string
	packages  string
	dpkgErr   error
	state     string
	actionErr error
}

func newServiceMachine(t *testing.T) *serviceMachine {
	t.Helper()
	machine := &serviceMachine{system: &fakeSystem{}, state: "active"}
	machine.job = newJob(t, machine.system)
	machine.system.answerCommand = func(command Command) ([]byte, error) {
		switch {
		case command.Program == dpkgQueryProgram:
			return []byte(machine.packages), machine.dpkgErr
		case command.Program == journalctlProgram:
			return []byte("2026-12-12T10:00:00+0000 host apache2[1]: AH00526: Syntax error on line 3\n"), nil
		case command.Arguments[0] == "show" && command.Arguments[1] == "--timestamp=unix":
			return []byte(machine.shown), nil
		case command.Arguments[0] == "show":
			return []byte("ActiveState=" + machine.state + "\n"), nil
		}
		return []byte("Job for apache2.service failed.\n"), machine.actionErr
	}
	return machine
}

func (machine *serviceMachine) readServices(t *testing.T) map[string]rootapi.UnitState {
	t.Helper()
	var services rootapi.Services
	if err := json.Unmarshal(ask(t, machine.job, rootapi.ReadServices, rootapi.NoFields{}), &services); err != nil {
		t.Fatal(err)
	}
	if len(services.Units) != 10 {
		t.Fatalf("answered %d units, want the 10 of the list", len(services.Units))
	}
	byUnit := map[string]rootapi.UnitState{}
	for _, unit := range services.Units {
		byUnit[unit.Unit] = unit
	}
	return byUnit
}

func TestReadServicesReadsTheBlocksOfSystemctlAndTheVersionsOfDpkg(t *testing.T) {
	machine := newServiceMachine(t)
	machine.shown = "Id=apache2.service\nLoadState=loaded\nActiveState=active\nSubState=running\nUnitFileState=enabled\nMemoryCurrent=52428800\nActiveEnterTimestamp=@1796956946\n\n" +
		"Id=spamd.service\nLoadState=not-found\nActiveState=inactive\nSubState=dead\nUnitFileState=\nMemoryCurrent=[not set]\nActiveEnterTimestamp=\n\n" +
		"Id=cron.service\nLoadState=loaded\nActiveState=active\nSubState=running\nUnitFileState=enabled\nMemoryCurrent=18446744073709551615\nActiveEnterTimestamp=@1796956000\n"
	machine.packages = "apache2 2.4.65-3ubuntu1\ncron 3.0pl1-197ubuntu1\nbash 5.3\nmariadb-server 1:11.8.3-1; rm -rf /\n"
	// Seen in stage 1: dpkg-query exits 1 when a package named is not installed.
	machine.dpkgErr = exitedWith(1)

	units := machine.readServices(t)

	want := map[string]rootapi.UnitState{
		"apache2.service": {Unit: "apache2.service", LoadState: "loaded", ActiveState: "active", SubState: "running", UnitFileState: "enabled", MemoryBytes: 52428800, ActiveSinceUnix: 1796956946, Version: "2.4.65-3ubuntu1"},
		"spamd.service":   {Unit: "spamd.service", LoadState: "not-found", ActiveState: "inactive", SubState: "dead"},
		"cron.service":    {Unit: "cron.service", LoadState: "loaded", ActiveState: "active", SubState: "running", UnitFileState: "enabled", ActiveSinceUnix: 1796956000, Version: "3.0pl1-197ubuntu1"},
		"mariadb.service": {Unit: "mariadb.service", LoadState: "not-found"},
	}
	for unit, wanted := range want {
		if units[unit] != wanted {
			t.Errorf("read %+v, want %+v", units[unit], wanted)
		}
	}
	commands := machine.system.commandsRun()
	wantShow := []string{"/usr/bin/systemctl", "show", "--timestamp=unix", serviceProperties, "--", "apache2.service"}
	if !slices.Equal(commands[0][:len(wantShow)], wantShow) {
		t.Errorf("ran %q, want %q", commands[0], wantShow)
	}
}

func TestReadServicesFailsWhenDpkgFailsOtherwise(t *testing.T) {
	machine := newServiceMachine(t)
	machine.dpkgErr = exitedWith(2)
	wantCode(t, machine.job, rootapi.ReadServices, rootapi.NoFields{}, rootapi.CodeFailed)
}

func TestControlServiceIsDoneWhenTheUnitIsInTheStateAskedFor(t *testing.T) {
	tests := []struct {
		action, state string
	}{{"start", "active"}, {"restart", "active"}, {"stop", "inactive"}, {"stop", "failed"}}
	for _, test := range tests {
		machine := newServiceMachine(t)
		machine.state = test.state

		ask(t, machine.job, rootapi.ControlService, rootapi.ServiceFields{Unit: "apache2.service", Action: test.action})

		want := [][]string{{"/usr/bin/systemctl", test.action, "--", "apache2.service"}, {"/usr/bin/systemctl", "show", "--property=ActiveState", "--", "apache2.service"}}
		if commands := machine.system.commandsRun(); !reflect.DeepEqual(commands, want) {
			t.Errorf("ran %q, want %q", commands, want)
		}
	}
}

func TestControlServiceFailsWithTheJournalWhenTheUnitStaysInactive(t *testing.T) {
	machine := newServiceMachine(t)
	machine.state = "failed"
	machine.actionErr = exitedWith(1)

	reason := wantCode(t, machine.job, rootapi.ControlService, rootapi.ServiceFields{Unit: "apache2.service", Action: "restart"}, rootapi.CodeFailed)

	if !strings.Contains(reason, "failed after restart") {
		t.Errorf("refused with %q", reason)
	}
	if !slices.ContainsFunc(machine.job.output, func(line string) bool { return strings.Contains(line, "AH00526") }) {
		t.Errorf("output %q, want the unit's journal", machine.job.output)
	}
}

func TestControlServiceRefusesWhatIsNotOnTheLists(t *testing.T) {
	tests := []rootapi.ServiceFields{
		{Unit: "panel-root.service", Action: "stop"},
		{Unit: "apache2", Action: "stop"},
		{Unit: "apache2.service --now", Action: "stop"},
		{Unit: "apache2.service", Action: "reload"},
		{Unit: "apache2.service", Action: "disable"},
		{Unit: "apache2.service", Action: "Stop"},
	}
	for _, fields := range tests {
		machine := newServiceMachine(t)
		wantCode(t, machine.job, rootapi.ControlService, fields, rootapi.CodeInvalid)
		if commands := machine.system.commandsRun(); len(commands) != 0 {
			t.Errorf("%+v ran %q, want nothing", fields, commands)
		}
	}
}

func TestReadRootVersionAnswersItsOwnVersion(t *testing.T) {
	machine := newServiceMachine(t)
	var answered rootapi.RootVersion
	if err := json.Unmarshal(ask(t, machine.job, rootapi.ReadRootVersion, rootapi.NoFields{}), &answered); err != nil {
		t.Fatal(err)
	}
	if answered.Version != version.Number {
		t.Errorf("answered %q, want %q", answered.Version, version.Number)
	}
}

func TestReadServicesShowsSSHRunningWhileItsSocketListens(t *testing.T) {
	const sshBlock = "Id=ssh.service\nLoadState=loaded\nActiveState=inactive\nSubState=dead\nUnitFileState=enabled\n\n"
	for socketState, wantState := range map[string]string{"active": "active", "inactive": "inactive"} {
		machine := newServiceMachine(t)
		machine.shown = sshBlock + "Id=ssh.socket\nLoadState=loaded\nActiveState=" + socketState + "\n"

		if got := machine.readServices(t)["ssh.service"].ActiveState; got != wantState {
			t.Errorf("with the socket %s, ssh reads %q, want %q", socketState, got, wantState)
		}
	}
}

func TestReadServicesShowsSSHEnabledWhileItsSocketIs(t *testing.T) {
	const sshBlock = "Id=ssh.service\nLoadState=loaded\nActiveState=active\nSubState=running\nUnitFileState=disabled\n\n"
	for socketFileState, wantFileState := range map[string]string{"enabled": "enabled", "disabled": "disabled"} {
		machine := newServiceMachine(t)
		machine.shown = sshBlock + "Id=ssh.socket\nLoadState=loaded\nActiveState=active\nUnitFileState=" + socketFileState + "\n"

		if got := machine.readServices(t)["ssh.service"].UnitFileState; got != wantFileState {
			t.Errorf("with the socket %s, ssh reads %q, want %q", socketFileState, got, wantFileState)
		}
	}
}
