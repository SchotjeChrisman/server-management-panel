package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"serverpanel/internal/rootapi"
)

// fakeSystem stands in for the machine: it knows some users, groups and paths and notes every
// command, every group it was asked to set and every task for the account-work copy.
type fakeSystem struct {
	callerUid  uint32
	peerUidErr error
	groupsOf   map[string][]string // per user, the groups it is a member of
	accounts   map[string]Account  // per user that is not as create_user makes one
	namesOfUid map[uint32]string   // the users UserNameOf knows
	groups     []string
	paths      []string
	lookupErr  error
	// commandErrs are what the first commands fail with, one each (nil: that one succeeds);
	// every later command fails with commandErr.
	commandErrs   []error
	commandErr    error
	commandOutput string
	whileRunning  func() // called while a command "runs"
	// answerCommand answers every command in place of the fields above, when it is set.
	answerCommand func(Command) ([]byte, error)
	// doWork does the account work; without it the work succeeds with workResult.
	doWork     func(AccountTask) (jsontext.Value, error)
	workResult jsontext.Value
	// startHome starts the copy of a home operation; without it the copy is this test program
	// running the real account work as whoever runs the tests (homework_test.go).
	startHome func(Account) (*HomeCopy, error)

	lock      sync.Mutex // the server calls from its own goroutines
	commands  [][]string
	inputs    []string // what each command got on its standard input
	groupsSet []string // "<path> <group>" per call of SetGroup
	ownersSet []string // "<path> <user>" per call of SetOwner
	tasks     []AccountTask
}

// exitedWith is the error of a command that ran and ended with this exit status.
type exitedWith int

func (status exitedWith) Error() string {
	return fmt.Sprintf("exit status %d", int(status))
}

func (status exitedWith) ExitCode() int {
	return int(status)
}

// uidOfFakeAccounts is the uid of every user the fake system knows without being told its account.
const uidOfFakeAccounts = 1001

func (system *fakeSystem) PeerUid(*net.UnixConn) (uint32, error) {
	return system.callerUid, system.peerUidErr
}

func (system *fakeSystem) UserExists(name string) (bool, error) {
	_, exists := system.groupsOf[name]
	return exists, system.lookupErr
}

func (system *fakeSystem) GroupExists(name string) (bool, error) {
	return slices.Contains(system.groups, name), system.lookupErr
}

func (system *fakeSystem) UserInGroup(username, groupName string) (bool, error) {
	return slices.Contains(system.groupsOf[username], groupName), system.lookupErr
}

func (system *fakeSystem) PathExists(path string) (bool, error) {
	return slices.Contains(system.paths, path), system.lookupErr
}

func (system *fakeSystem) Account(name string) (Account, error) {
	if account, isTold := system.accounts[name]; isTold {
		return account, system.lookupErr
	}
	return Account{Uid: uidOfFakeAccounts, Gid: uidOfFakeAccounts, Home: "/home/" + name}, system.lookupErr
}

func (system *fakeSystem) UserNameOf(uid uint32) (string, bool, error) {
	name, isKnown := system.namesOfUid[uid]
	return name, isKnown, system.lookupErr
}

func (system *fakeSystem) SetGroup(path, groupName string) error {
	system.lock.Lock()
	defer system.lock.Unlock()
	system.groupsSet = append(system.groupsSet, path+" "+groupName)
	return nil
}

func (system *fakeSystem) SetOwner(path, username string) error {
	system.lock.Lock()
	defer system.lock.Unlock()
	system.ownersSet = append(system.ownersSet, path+" "+username)
	return nil
}

func (system *fakeSystem) Run(command Command) ([]byte, error) {
	system.lock.Lock()
	system.commands = append(system.commands, append([]string{command.Program}, command.Arguments...))
	system.inputs = append(system.inputs, command.Input)
	call := len(system.commands) - 1
	system.lock.Unlock()
	if system.whileRunning != nil {
		system.whileRunning()
	}
	if system.answerCommand != nil {
		return system.answerCommand(command)
	}
	if call < len(system.commandErrs) {
		return []byte(system.commandOutput), system.commandErrs[call]
	}
	return []byte(system.commandOutput), system.commandErr
}

func (system *fakeSystem) RunProgram(program string, arguments []string, input string) ([]byte, error) {
	return system.Run(Command{Program: program, Arguments: arguments, Input: input})
}

func (system *fakeSystem) AccountWork(account Account, task AccountTask) (jsontext.Value, error) {
	system.lock.Lock()
	system.tasks = append(system.tasks, task)
	system.lock.Unlock()
	if system.doWork != nil {
		return system.doWork(task)
	}
	return system.workResult, nil
}

func (system *fakeSystem) StartHomeWork(account Account) (*HomeCopy, error) {
	if system.startHome != nil {
		return system.startHome(account)
	}
	return startRealHomeCopy()
}

func (system *fakeSystem) commandsRun() [][]string {
	system.lock.Lock()
	defer system.lock.Unlock()
	return slices.Clone(system.commands)
}

func (system *fakeSystem) tasksGiven() []AccountTask {
	system.lock.Lock()
	defer system.lock.Unlock()
	return slices.Clone(system.tasks)
}

// requestFor makes the request of an operation with its fields, as the client sends it.
func requestFor(t *testing.T, operation rootapi.Operation, fields any) rootapi.Request {
	t.Helper()
	rawFields, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return rootapi.Request{Operation: operation, Fields: rawFields}
}

func userRequest(t *testing.T, operation rootapi.Operation, username string) rootapi.Request {
	t.Helper()
	return requestFor(t, operation, rootapi.UserFields{Username: username})
}

var (
	useraddAlice = []string{
		"/usr/sbin/useradd", "--create-home", "--home-dir", "/home/alice1", "--shell", "/usr/sbin/nologin",
		"--user-group", "--groups", "panel-accounts", "--", "alice1",
	}
	userdelAlice = []string{"/usr/sbin/userdel", "--remove", "--", "alice1"}
)

func TestOperate(t *testing.T) {
	errBroken := errors.New("broken")
	tests := []struct {
		about       string
		system      *fakeSystem
		operation   rootapi.Operation
		username    string
		wantOK      bool
		wantCommand []string // nil: no command may run
	}{
		{
			about:       "create a user the system does not have",
			system:      &fakeSystem{},
			operation:   rootapi.CreateUser,
			username:    "alice1",
			wantOK:      true,
			wantCommand: useraddAlice,
		},
		{
			about:     "create with a name that breaks the rule",
			system:    &fakeSystem{},
			operation: rootapi.CreateUser,
			username:  "Alice1",
		},
		{
			about:     "create with a name that would end the argument list early",
			system:    &fakeSystem{},
			operation: rootapi.CreateUser,
			username:  "--help",
		},
		{
			about:     "create with a reserved name",
			system:    &fakeSystem{},
			operation: rootapi.CreateUser,
			username:  "mysql",
		},
		{
			about:     "create without a name",
			system:    &fakeSystem{},
			operation: rootapi.CreateUser,
		},
		{
			about:     "create a user that exists",
			system:    &fakeSystem{groupsOf: map[string][]string{"alice1": {"panel-accounts"}}},
			operation: rootapi.CreateUser,
			username:  "alice1",
		},
		{
			about:     "create a user whose name a group has",
			system:    &fakeSystem{groups: []string{"alice1"}},
			operation: rootapi.CreateUser,
			username:  "alice1",
		},
		{
			about:     "create a user whose home folder exists",
			system:    &fakeSystem{paths: []string{"/home/alice1"}},
			operation: rootapi.CreateUser,
			username:  "alice1",
		},
		{
			about:     "create while the system cannot be asked",
			system:    &fakeSystem{lookupErr: errBroken},
			operation: rootapi.CreateUser,
			username:  "alice1",
		},
		{
			about:       "create while useradd fails",
			system:      &fakeSystem{commandErr: errBroken},
			operation:   rootapi.CreateUser,
			username:    "alice1",
			wantCommand: useraddAlice,
		},
		{
			about:       "delete a user the panel made",
			system:      &fakeSystem{groupsOf: map[string][]string{"alice1": {"alice1", "panel-accounts"}}},
			operation:   rootapi.DeleteUser,
			username:    "alice1",
			wantOK:      true,
			wantCommand: userdelAlice,
		},
		{
			about:     "delete a user the system does not have",
			system:    &fakeSystem{},
			operation: rootapi.DeleteUser,
			username:  "alice1",
			wantOK:    true,
		},
		{
			about:     "delete a user the panel did not make",
			system:    &fakeSystem{groupsOf: map[string][]string{"alice1": {"alice1", "sudo"}}},
			operation: rootapi.DeleteUser,
			username:  "alice1",
		},
		{
			about:     "delete with a name that breaks the rule",
			system:    &fakeSystem{groupsOf: map[string][]string{"al": {"panel-accounts"}}},
			operation: rootapi.DeleteUser,
			username:  "al",
		},
		{
			about:     "delete with a reserved name, even for a member of the panel's group",
			system:    &fakeSystem{groupsOf: map[string][]string{"root": {"panel-accounts"}}},
			operation: rootapi.DeleteUser,
			username:  "root",
		},
		{
			about:     "delete while the system cannot be asked",
			system:    &fakeSystem{groupsOf: map[string][]string{"alice1": {"panel-accounts"}}, lookupErr: errBroken},
			operation: rootapi.DeleteUser,
			username:  "alice1",
		},
		{
			about:       "delete while userdel fails",
			system:      &fakeSystem{groupsOf: map[string][]string{"alice1": {"panel-accounts"}}, commandErr: errBroken},
			operation:   rootapi.DeleteUser,
			username:    "alice1",
			wantCommand: userdelAlice,
		},
		{
			about:     "an operation that is not on the list",
			system:    &fakeSystem{},
			operation: "lock_user",
			username:  "alice1",
		},
		{
			about:    "no operation",
			system:   &fakeSystem{},
			username: "alice1",
		},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			_, err := operate(newJob(t, test.system), userRequest(t, test.operation, test.username))
			if test.wantOK && err != nil {
				t.Errorf("got error %v, want none", err)
			}
			if !test.wantOK && err == nil {
				t.Error("got no error, want one")
			}
			commands := test.system.commandsRun()
			if test.wantCommand == nil && len(commands) != 0 {
				t.Errorf("ran %q, want no command", commands)
			}
			if test.wantCommand != nil && (len(commands) != 1 || !slices.Equal(commands[0], test.wantCommand)) {
				t.Errorf("ran %q, want only %q", commands, test.wantCommand)
			}
		})
	}
}

func aliceInThePanelsGroup() *fakeSystem {
	return &fakeSystem{groupsOf: map[string][]string{alice: {alice, rootapi.AccountsGroup}}}
}

// userdel refuses a user that still runs a process, and a program the account's PHP started
// does not end by itself. So the account's processes are ended first, by the copy that runs as
// the account.
func TestDeleteUserEndsTheProcessesOfTheAccountFirst(t *testing.T) {
	system := aliceInThePanelsGroup()
	system.whileRunning = func() {
		if len(system.tasksGiven()) != 1 {
			t.Error("userdel ran before the account's processes were ended")
		}
	}
	job := newJob(t, system)

	ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	wantTask := AccountTask{Uid: uidOfFakeAccounts, Home: job.path("/home/" + alice), Operation: rootapi.DeleteUser}
	if tasks := system.tasksGiven(); len(tasks) != 1 || !reflect.DeepEqual(tasks[0], wantTask) {
		t.Errorf("gave the account work %+v, want only %+v", tasks, wantTask)
	}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], userdelAlice) {
		t.Errorf("ran %q, want only %q", commands, userdelAlice)
	}
}

func TestDeleteUserDoesNotRemoveAUserWhoseProcessesCouldNotBeEnded(t *testing.T) {
	system := aliceInThePanelsGroup()
	system.doWork = func(AccountTask) (jsontext.Value, error) { return nil, errors.New("operation not permitted") }

	err := refused(t, newJob(t, system), rootapi.DeleteUser, rootapi.UserFields{Username: alice})
	if err.Error() != "end the processes of the account: operation not permitted" {
		t.Errorf("got error %q", err)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no command", commands)
	}
}

// Milestone 1's rule stands: a member of the panel's group is removed. Only what is a whole
// account of the panel is handed to the copy that runs as it.
func TestDeleteUserHandsNoSystemServiceToTheAccountWork(t *testing.T) {
	system := aliceInThePanelsGroup()
	system.accounts = map[string]Account{alice: {Uid: 0, Gid: 0, Home: "/root"}}

	ask(t, newJob(t, system), rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	if tasks := system.tasksGiven(); len(tasks) != 0 {
		t.Errorf("gave the account work %+v, want none", tasks)
	}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], userdelAlice) {
		t.Errorf("ran %q, want only %q", commands, userdelAlice)
	}
}

func TestDeleteUserRefusesWhileTheUserHasADomain(t *testing.T) {
	tests := []struct {
		about  string
		system *fakeSystem
	}{
		{"a user the system has", aliceInThePanelsGroup()},
		{"a user the system no longer has", &fakeSystem{}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job := newJob(t, test.system)
			writeFile(t, job.path(recordFile(alice, aliceDomain)), "")

			err := refused(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})
			if err.Error() != "that system user still has a domain" {
				t.Errorf("got error %q, want the refusal for the domain", err)
			}
			if commands := test.system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q, want no command", commands)
			}
			if tasks := test.system.tasksGiven(); len(tasks) != 0 {
				t.Errorf("gave the account work %+v, want none", tasks)
			}
		})
	}
}

func TestDeleteUserRunsUserdelAgainWhileTheUserIsBusy(t *testing.T) {
	tests := []struct {
		about       string
		commandErrs []error
		commandErr  error
		wantRuns    int
		wantOK      bool
	}{
		{"busy once, then removed", []error{exitedWith(8)}, nil, 2, true},
		{"busy five times, then removed", []error{exitedWith(8), exitedWith(8), exitedWith(8), exitedWith(8), exitedWith(8)}, nil, 6, true},
		{"busy every time", nil, exitedWith(8), 6, false},
		{"another failure is not repeated", nil, exitedWith(6), 1, false},
		{"busy, then another failure", []error{exitedWith(8)}, exitedWith(12), 2, false},
		{"a userdel that never ended is not repeated", nil, errors.New("userdel: stopped, it ran longer than 1m0s"), 1, false},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			system := aliceInThePanelsGroup()
			system.commandErrs, system.commandErr = test.commandErrs, test.commandErr
			system.commandOutput = "userdel: user alice1 is currently used by process 418\n"
			job := newJob(t, system)

			_, err := operate(job, userRequest(t, rootapi.DeleteUser, alice))
			if (err == nil) != test.wantOK {
				t.Errorf("got error %v, want ok: %v", err, test.wantOK)
			}
			commands := system.commandsRun()
			if len(commands) != test.wantRuns {
				t.Errorf("ran %d commands, want %d", len(commands), test.wantRuns)
			}
			for _, command := range commands {
				if !slices.Equal(command, userdelAlice) {
					t.Errorf("ran %q, want only %q", command, userdelAlice)
				}
			}
			if tasks := system.tasksGiven(); len(tasks) != 1 {
				t.Errorf("ended the account's processes %d times, want once", len(tasks))
			}
		})
	}
}

func TestDeleteUserWaitsBeforeItRunsUserdelAgain(t *testing.T) {
	system := aliceInThePanelsGroup()
	system.commandErrs = []error{exitedWith(8), exitedWith(8)}
	job := newJob(t, system)
	job.userdelPause = 30 * time.Millisecond
	started := time.Now()

	ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	if waited := time.Since(started); waited < 2*job.userdelPause {
		t.Errorf("three runs of userdel took %s, want two pauses of %s between them", waited, job.userdelPause)
	}
}

func TestAFailedProgramLeavesItsLastLinesInTheOutput(t *testing.T) {
	system := &fakeSystem{commandErr: exitedWith(1)}
	lines := make([]string, 0, 60)
	for number := range 60 {
		lines = append(lines, fmt.Sprintf("line %d \x1b[31m%s", number, strings.Repeat("é", 300)))
	}
	system.commandOutput = strings.Join(lines, "\n") + "\n\n"
	job := newJob(t, system)

	refused(t, job, rootapi.CreateUser, rootapi.UserFields{Username: alice})

	if len(job.output) != maxOutputLines {
		t.Fatalf("the output has %d lines, want the last %d", len(job.output), maxOutputLines)
	}
	if !strings.HasPrefix(job.output[0], "line 20 ") || !strings.HasPrefix(job.output[maxOutputLines-1], "line 59 ") {
		t.Errorf("the output runs from %q to %q, want lines 20 to 59", job.output[0][:10], job.output[maxOutputLines-1][:10])
	}
	for _, line := range job.output {
		if len(line) > maxOutputLineBytes || !utf8.ValidString(line) || strings.ContainsFunc(line, unicode.IsControl) {
			t.Errorf("output line %q is longer than %d bytes, cut inside a character or has a control character", line, maxOutputLineBytes)
		}
	}
}
