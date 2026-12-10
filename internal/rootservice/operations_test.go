package rootservice

import (
	"errors"
	"net"
	"slices"
	"sync"
	"testing"

	"serverpanel/internal/rootapi"
)

// fakeSystem stands in for the machine: it knows some users, groups and paths and notes every command.
type fakeSystem struct {
	callerUid    uint32
	peerUidErr   error
	groupsOf     map[string][]string // per user, the groups it is a member of
	groups       []string
	paths        []string
	lookupErr    error
	commandErr   error
	whileRunning func() // called while a command "runs"

	lock     sync.Mutex // the server calls from its own goroutines
	commands [][]string
}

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

func (system *fakeSystem) Run(program string, arguments ...string) error {
	system.lock.Lock()
	system.commands = append(system.commands, append([]string{program}, arguments...))
	system.lock.Unlock()
	if system.whileRunning != nil {
		system.whileRunning()
	}
	return system.commandErr
}

func (system *fakeSystem) commandsRun() [][]string {
	system.lock.Lock()
	defer system.lock.Unlock()
	return slices.Clone(system.commands)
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
		request     rootapi.Request
		wantOK      bool
		wantCommand []string // nil: no command may run
	}{
		{
			about:       "create a user the system does not have",
			system:      &fakeSystem{},
			request:     rootapi.Request{Operation: rootapi.CreateUser, Username: "alice1"},
			wantOK:      true,
			wantCommand: useraddAlice,
		},
		{
			about:   "create with a name that breaks the rule",
			system:  &fakeSystem{},
			request: rootapi.Request{Operation: rootapi.CreateUser, Username: "Alice1"},
		},
		{
			about:   "create with a name that would end the argument list early",
			system:  &fakeSystem{},
			request: rootapi.Request{Operation: rootapi.CreateUser, Username: "--help"},
		},
		{
			about:   "create with a reserved name",
			system:  &fakeSystem{},
			request: rootapi.Request{Operation: rootapi.CreateUser, Username: "mysql"},
		},
		{
			about:   "create without a name",
			system:  &fakeSystem{},
			request: rootapi.Request{Operation: rootapi.CreateUser},
		},
		{
			about:   "create a user that exists",
			system:  &fakeSystem{groupsOf: map[string][]string{"alice1": {"panel-accounts"}}},
			request: rootapi.Request{Operation: rootapi.CreateUser, Username: "alice1"},
		},
		{
			about:   "create a user whose name a group has",
			system:  &fakeSystem{groups: []string{"alice1"}},
			request: rootapi.Request{Operation: rootapi.CreateUser, Username: "alice1"},
		},
		{
			about:   "create a user whose home folder exists",
			system:  &fakeSystem{paths: []string{"/home/alice1"}},
			request: rootapi.Request{Operation: rootapi.CreateUser, Username: "alice1"},
		},
		{
			about:   "create while the system cannot be asked",
			system:  &fakeSystem{lookupErr: errBroken},
			request: rootapi.Request{Operation: rootapi.CreateUser, Username: "alice1"},
		},
		{
			about:       "create while useradd fails",
			system:      &fakeSystem{commandErr: errBroken},
			request:     rootapi.Request{Operation: rootapi.CreateUser, Username: "alice1"},
			wantCommand: useraddAlice,
		},
		{
			about:       "delete a user the panel made",
			system:      &fakeSystem{groupsOf: map[string][]string{"alice1": {"alice1", "panel-accounts"}}},
			request:     rootapi.Request{Operation: rootapi.DeleteUser, Username: "alice1"},
			wantOK:      true,
			wantCommand: userdelAlice,
		},
		{
			about:   "delete a user the system does not have",
			system:  &fakeSystem{},
			request: rootapi.Request{Operation: rootapi.DeleteUser, Username: "alice1"},
			wantOK:  true,
		},
		{
			about:   "delete a user the panel did not make",
			system:  &fakeSystem{groupsOf: map[string][]string{"alice1": {"alice1", "sudo"}}},
			request: rootapi.Request{Operation: rootapi.DeleteUser, Username: "alice1"},
		},
		{
			about:   "delete with a name that breaks the rule",
			system:  &fakeSystem{groupsOf: map[string][]string{"al": {"panel-accounts"}}},
			request: rootapi.Request{Operation: rootapi.DeleteUser, Username: "al"},
		},
		{
			about:   "delete with a reserved name, even for a member of the panel's group",
			system:  &fakeSystem{groupsOf: map[string][]string{"root": {"panel-accounts"}}},
			request: rootapi.Request{Operation: rootapi.DeleteUser, Username: "root"},
		},
		{
			about:   "delete while the system cannot be asked",
			system:  &fakeSystem{groupsOf: map[string][]string{"alice1": {"panel-accounts"}}, lookupErr: errBroken},
			request: rootapi.Request{Operation: rootapi.DeleteUser, Username: "alice1"},
		},
		{
			about:       "delete while userdel fails",
			system:      &fakeSystem{groupsOf: map[string][]string{"alice1": {"panel-accounts"}}, commandErr: errBroken},
			request:     rootapi.Request{Operation: rootapi.DeleteUser, Username: "alice1"},
			wantCommand: userdelAlice,
		},
		{
			about:   "an operation that is not on the list",
			system:  &fakeSystem{},
			request: rootapi.Request{Operation: "lock_user", Username: "alice1"},
		},
		{
			about:   "no operation",
			system:  &fakeSystem{},
			request: rootapi.Request{Username: "alice1"},
		},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			err := operate(test.system, test.request)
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
