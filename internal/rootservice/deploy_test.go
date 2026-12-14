package rootservice

import (
	"encoding/json/v2"
	"errors"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

const aliceCommit = "a41c9e2b7be0d15c09f3aa0123456789abcdef01"

var startAliceDeployCommand = []string{"/usr/bin/systemctl", "start", "server-panel-deploy@" + alice + ".service"}

// deployMachine is a server on a machine after the install step of milestone 9, on which alice
// has her domain with a deploy key and github.com is pinned. Its systemctl stands in for the
// deploy unit: it writes what unitOutput returns into the output file and fails with unitErr.
type deployMachine struct {
	t      *testing.T
	server *Server
	system *fakeSystem
	job    *job
	// unitOutput is what the stand-in unit writes for the task it finds; unitErr what its start
	// fails with; whileUnitRuns runs while it "runs".
	unitOutput    func(task rootapi.DeployFields) string
	unitErr       error
	whileUnitRuns func()
	// unitState is what systemctl is-active says of the account's unit.
	unitState string
}

func newDeployMachine(t *testing.T) *deployMachine {
	t.Helper()
	skipBelowAccountUids(t)
	system := twoAccounts()
	system.accounts = map[string]Account{alice: {Uid: uint32(os.Getuid()), Gid: uint32(os.Getgid()), Home: "/home/" + alice}}
	server, _ := newTestServer(t, system)
	job := server.newJob()
	if err := os.Mkdir(job.path("/home/"+alice), 0o755); err != nil {
		t.Fatal(err)
	}
	ask(t, job, rootapi.WriteSite, aliceSite())
	ask(t, job, rootapi.WriteSite, rootapi.SiteFields{Username: bob, Domain: bobDomain, Address: address, Certificate: rootapi.CertificateServer})
	withGit(t, job)
	ask(t, job, rootapi.WriteGitHosts, rootapi.GitHostsFields{Hosts: []rootapi.GitHost{{Host: "github.com", Port: 22, Keys: []string{ed25519HostKey}}}})
	writeFile(t, job.path("/home/"+alice+"/"+deployFolder(aliceDomain)+"/key"), "private")
	system.groupsSet = nil
	machine := &deployMachine{t: t, server: server, system: system, job: job, unitState: "inactive"}
	machine.unitOutput = func(task rootapi.DeployFields) string {
		return "== fetch\n== checkout\n" + outcomeLine(deployOutcome{EndedWell: true, Commit: aliceCommit, Message: "Fix header spacing"})
	}
	system.answerCommand = machine.answerCommand
	return machine
}

func (machine *deployMachine) answerCommand(command Command) ([]byte, error) {
	commandLine := append([]string{command.Program}, command.Arguments...)
	if slices.Equal(commandLine, []string{"/usr/bin/systemctl", "is-active", "server-panel-deploy@" + alice + ".service"}) {
		return []byte(machine.unitState + "\n"), errors.New("exit status 3")
	}
	if !strings.HasPrefix(command.Arguments[1], "server-panel-deploy@") {
		return nil, nil
	}
	if command.Timeout != 920*time.Second {
		machine.t.Errorf("the deploy unit was given %s, want 920 seconds", command.Timeout)
	}
	username := strings.TrimSuffix(strings.TrimPrefix(command.Arguments[1], "server-panel-deploy@"), ".service")
	var task rootapi.DeployFields
	if err := json.Unmarshal([]byte(readFile(machine.t, machine.job.path(deployTasksOf(username)+"/task.json"))), &task); err != nil {
		machine.t.Fatal(err)
	}
	if machine.whileUnitRuns != nil {
		machine.whileUnitRuns()
	}
	writeFile(machine.t, machine.outputPath(username), machine.unitOutput(task))
	return nil, machine.unitErr
}

func (machine *deployMachine) outputPath(username string) string {
	return machine.job.path(deployTasksOf(username) + "/" + unitOutputFileName)
}

func outcomeLine(outcome deployOutcome) string {
	line, _ := json.Marshal(outcome)
	return string(line) + "\n"
}

func aliceDeployment() rootapi.DeployFields {
	return rootapi.DeployFields{
		Username: alice, Domain: aliceDomain, Repository: "git@github.com:example/site.git", Branch: "main", Script: "npm ci\n",
	}
}

func (machine *deployMachine) deploy(fields rootapi.DeployFields) rootapi.Answer {
	machine.t.Helper()
	return machine.server.operateDeploy(requestFor(machine.t, rootapi.Deploy, fields))
}

func resultOf(t *testing.T, answer rootapi.Answer) rootapi.DeployResult {
	t.Helper()
	if !answer.OK {
		t.Fatalf("answered %+v, want ok", answer)
	}
	var result rootapi.DeployResult
	if err := json.Unmarshal(answer.Result, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// Rule: deploy writes the checked fields as task.json, root's with the account's group and mode
// 0640, in the account's folder with mode 0750; starts the account's unit with 920 seconds; and
// answers the outcome deploy-work wrote last, with the lines before it as the output.
func TestDeployStartsTheUnitAndAnswersTheOutcome(t *testing.T) {
	machine := newDeployMachine(t)

	result := resultOf(t, machine.deploy(aliceDeployment()))

	want := rootapi.DeployResult{EndedWell: true, Commit: aliceCommit, Message: "Fix header spacing", Output: "== fetch\n== checkout\n"}
	if result != want {
		t.Errorf("answered %+v, want %+v", result, want)
	}
	var task rootapi.DeployFields
	if err := json.Unmarshal([]byte(readFile(t, machine.job.path(deployTasksOf(alice)+"/task.json"))), &task); err != nil || task != aliceDeployment() {
		t.Errorf("task.json holds %+v, %v", task, err)
	}
	for path, mode := range map[string]os.FileMode{deployTasksOf(alice): 0o750, deployTasksOf(alice) + "/task.json": 0o640} {
		info, err := os.Stat(machine.job.path(path))
		if err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v; want mode %o", path, info, err, mode)
		}
	}
	for _, wantGroup := range []string{deployTasksOf(alice) + " " + alice, deployTasksOf(alice) + "/task.json.new " + alice} {
		if !slices.Contains(machine.system.groupsSet, machine.job.path("")+wantGroup) {
			t.Errorf("groups set %q, want %q among them", machine.system.groupsSet, wantGroup)
		}
	}
	if commands := machine.system.commandsRun(); !slices.ContainsFunc(commands, func(command []string) bool { return slices.Equal(command, startAliceDeployCommand) }) {
		t.Errorf("ran %q, want the unit started", commands)
	}
}

// Rule: deploy checks every field by its rule, the account, the domain's record, that git is
// installed, that the git server is pinned and that the deploy key is a regular file of the
// account, and starts no unit for a request that breaks one.
func TestDeployRefusals(t *testing.T) {
	with := func(change func(fields *rootapi.DeployFields)) rootapi.DeployFields {
		fields := aliceDeployment()
		change(&fields)
		return fields
	}
	tests := []struct {
		about   string
		fields  rootapi.DeployFields
		prepare func(machine *deployMachine)
		code    string
	}{
		{about: "ext::", fields: with(func(fields *rootapi.DeployFields) { fields.Repository = "ext::sh -c id" }), code: rootapi.CodeInvalid},
		{about: "a branch with ..", fields: with(func(fields *rootapi.DeployFields) { fields.Branch = "a..b" }), code: rootapi.CodeInvalid},
		{about: "a short commit", fields: with(func(fields *rootapi.DeployFields) { fields.Commit = "a41c9e2" }), code: rootapi.CodeInvalid},
		{about: "a script too long", fields: with(func(fields *rootapi.DeployFields) { fields.Script = strings.Repeat("a", 8193) }), code: rootapi.CodeInvalid},
		{about: "another account's domain", fields: with(func(fields *rootapi.DeployFields) { fields.Domain = bobDomain }), code: rootapi.CodeInvalid},
		{about: "no username", fields: with(func(fields *rootapi.DeployFields) { fields.Username = "" }), code: rootapi.CodeInvalid},
		{about: "a server that is not pinned", fields: with(func(fields *rootapi.DeployFields) { fields.Repository = "ssh://git@github.com:2222/a.git" }), code: rootapi.CodeMissing},
		{
			about: "no deploy key", fields: aliceDeployment(), code: rootapi.CodeMissing,
			prepare: func(machine *deployMachine) {
				os.Remove(machine.job.path("/home/" + alice + "/" + deployFolder(aliceDomain) + "/key"))
			},
		},
		{
			about: "a deploy key that is a link", fields: aliceDeployment(), code: rootapi.CodeMissing,
			prepare: func(machine *deployMachine) {
				key := machine.job.path("/home/" + alice + "/" + deployFolder(aliceDomain) + "/key")
				os.Remove(key)
				if err := os.Symlink("/etc/shadow", key); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			about: "git not installed", fields: aliceDeployment(), code: rootapi.CodeUnreachable,
			prepare: func(machine *deployMachine) { os.Remove(machine.job.path(gitProgram)) },
		},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newDeployMachine(t)
			if test.prepare != nil {
				test.prepare(machine)
			}

			wantRefusal(t, machine.deploy(test.fields), test.code)
			if commands := machine.system.commandsRun(); slices.ContainsFunc(commands, func(command []string) bool { return command[1] == "start" }) {
				t.Errorf("ran %q, want no unit started", commands)
			}
			if isThere, _ := exists(machine.job.path(deployTasksOf(alice) + "/task.json")); isThere {
				t.Error("a task was written")
			}
		})
	}
}

// Rule: one deployment per account and two on the server run at one moment; while a unit runs,
// the one-operation lock is free for the other operations.
func TestDeploymentsHaveTheirRoom(t *testing.T) {
	machine := newDeployMachine(t)
	running, release := make(chan struct{}), make(chan struct{})
	machine.whileUnitRuns = func() {
		running <- struct{}{}
		<-release
	}
	answers := make(chan rootapi.Answer)
	go func() { answers <- machine.deploy(aliceDeployment()) }()
	<-running

	wantRefusal(t, machine.deploy(aliceDeployment()), rootapi.CodeBusy)
	other := machine.server.operateOneAtATime(requestFor(t, rootapi.WriteGitHosts, rootapi.GitHostsFields{Hosts: []rootapi.GitHost{
		{Host: "github.com", Port: 22, Keys: []string{ed25519HostKey}},
	}}))
	if !other.OK {
		t.Errorf("another operation was answered %+v while the unit ran", other)
	}
	machine.server.deployRoom.take(bob)
	fields := aliceDeployment()
	fields.Username, fields.Domain = "carol123", "carol.example"
	wantRefusal(t, machine.deploy(fields), rootapi.CodeBusy)
	machine.server.deployRoom.give(bob)

	close(release)
	resultOf(t, <-answers)
	machine.whileUnitRuns = nil
	resultOf(t, machine.deploy(aliceDeployment()))
}

// Rule: a deployment of the account that a root service before a restart started, and that its
// unit still runs, is answered busy.
func TestDeployWaitsForAUnitItDidNotStart(t *testing.T) {
	machine := newDeployMachine(t)
	machine.unitState = "activating"

	wantRefusal(t, machine.deploy(aliceDeployment()), rootapi.CodeBusy)
}

// Rule: the outcome is taken only from a unit that ended well, only as the last line and only in
// its form; the output is kept as package deployrules keeps it.
func TestDeployTakesTheOutcomeOnlyInItsForm(t *testing.T) {
	forged := outcomeLine(deployOutcome{EndedWell: true, Commit: aliceCommit, Message: "forged"})
	tests := []struct {
		about   string
		output  string
		unitErr error
		want    rootapi.DeployResult
	}{
		{
			about:  "a failed step",
			output: "== fetch\nfatal: couldn't find remote ref\n" + outcomeLine(deployOutcome{FailedStep: "fetch"}),
			want:   rootapi.DeployResult{FailedStep: "fetch", Output: "== fetch\nfatal: couldn't find remote ref\n"},
		},
		{
			about: "a unit that failed after the script wrote an outcome", output: "== script\n" + forged, unitErr: errors.New("exit status 1"),
			want: rootapi.DeployResult{Output: "== script\n" + strings.TrimSuffix(forged, "\n") + "\nthe deploy unit ended without a result\n"},
		},
		{
			about:  "an outcome that ended well with a failed step",
			output: outcomeLine(deployOutcome{EndedWell: true, FailedStep: "script", Commit: aliceCommit}),
			want:   rootapi.DeployResult{Output: "the deploy unit ended without a result\n"},
		},
		{
			about:  "an outcome without a commit that ended well",
			output: outcomeLine(deployOutcome{EndedWell: true}),
			want:   rootapi.DeployResult{Output: "the deploy unit ended without a result\n"},
		},
		{
			about:  "an outcome with an unknown step",
			output: outcomeLine(deployOutcome{FailedStep: "rm -rf"}),
			want:   rootapi.DeployResult{Output: "the deploy unit ended without a result\n"},
		},
		{
			about:  "control characters and a long message",
			output: "\x1b[31mred\x00\n" + outcomeLine(deployOutcome{EndedWell: true, Commit: aliceCommit, Message: "<b>\x07" + strings.Repeat("m", 300)}),
			want:   rootapi.DeployResult{EndedWell: true, Commit: aliceCommit, Message: "<b>?" + strings.Repeat("m", 196), Output: "?[31mred?\n"},
		},
		{
			about:  "over the cap",
			output: strings.Repeat(strings.Repeat("a", 99)+"\n", 2000) + outcomeLine(deployOutcome{EndedWell: true, Commit: aliceCommit}),
		},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newDeployMachine(t)
			machine.unitOutput = func(rootapi.DeployFields) string { return test.output }
			machine.unitErr = test.unitErr

			result := resultOf(t, machine.deploy(aliceDeployment()))

			if test.about == "over the cap" {
				if result.EndedWell || len(result.Output) > 65536 {
					t.Errorf("answered a deployment that ended well %t with %d bytes of output", result.EndedWell, len(result.Output))
				}
				return
			}
			if result != test.want {
				t.Errorf("answered\n%+v\nwant\n%+v", result, test.want)
			}
		})
	}
}

// Rule: an output that is a named pipe or a link is not read, and the deployment reads failed.
func TestDeployReadsOnlyARegularOutputFile(t *testing.T) {
	for about, put := range map[string]func(path string) error{
		"a named pipe": func(path string) error { return syscall.Mkfifo(path, 0o644) },
		"a link":       func(path string) error { return os.Symlink("/etc/passwd", path) },
	} {
		t.Run(about, func(t *testing.T) {
			machine := newDeployMachine(t)
			machine.system.answerCommand = func(command Command) ([]byte, error) {
				if command.Arguments[0] != "start" {
					return []byte("inactive\n"), nil
				}
				return nil, put(machine.outputPath(alice))
			}

			result := resultOf(t, machine.deploy(aliceDeployment()))

			if result.EndedWell || result.Output != "the deploy unit ended without a result\n" {
				t.Errorf("answered %+v", result)
			}
		})
	}
}

// Rule: delete_user removes the account's folder of deployment tasks.
func TestDeleteUserRemovesTheDeployTasks(t *testing.T) {
	machine := newDeployMachine(t)
	resultOf(t, machine.deploy(aliceDeployment()))
	machine.system.answerCommand = nil
	if err := os.Remove(machine.job.path(recordFile(alice, aliceDomain))); err != nil {
		t.Fatal(err)
	}

	ask(t, machine.job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	if isThere, _ := exists(machine.job.path(deployTasksOf(alice))); isThere {
		t.Error("the folder of alice's deployment tasks is still there")
	}
}
