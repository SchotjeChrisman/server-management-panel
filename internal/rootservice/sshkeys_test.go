package rootservice

import (
	"os"
	"reflect"
	"slices"
	"testing"

	"serverpanel/internal/rootapi"
)

const (
	bothKeysFile = "ssh-ed25519 " + ed25519Base64 + "\nssh-rsa " + rsa2048Base64 + "\n"
	setGroupOf   = " "
)

func wantGroupSet(t *testing.T, system *fakeSystem, file, group string) {
	t.Helper()
	if !slices.Contains(system.groupsSet, file+setGroupOf+group) {
		t.Errorf("set the groups %q, want %s on %s", system.groupsSet, group, file)
	}
}

func fileMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestWriteRootKeysWritesTheParsedKeysAlone(t *testing.T) {
	machine := newSSHMachine(t)

	ask(t, machine.job, rootapi.WriteRootKeys, rootapi.RootKeysFields{Keys: []rootapi.SSHKey{ed25519Key, rsa2048Key}})

	path := machine.job.path(rootKeyFile)
	if content := readFile(t, path); content != bothKeysFile {
		t.Errorf("wrote\n%s\nwant\n%s", content, bothKeysFile)
	}
	if mode := fileMode(t, path); mode != 0o644 {
		t.Errorf("the mode is %o, want 644", mode)
	}
	wantGroupSet(t, machine.system, path+newFileSuffix, rootGroup)
	if commands := machine.system.commandsRun(); !reflect.DeepEqual(commands, [][]string{{"/usr/bin/ssh-keygen", "-l", "-f", path + newFileSuffix}}) {
		t.Errorf("ran %q, want ssh-keygen on the new file alone", commands)
	}

	ask(t, machine.job, rootapi.WriteRootKeys, rootapi.RootKeysFields{Keys: []rootapi.SSHKey{}})

	if isThere, _ := exists(path); isThere {
		t.Error("the key file is there after a write without keys")
	}
}

// Seen in stage 1: ssh-keygen -l skips a line it cannot read and still exits 0.
func TestAKeyFileThatSSHKeygenDoesNotReadWholeIsNotTaken(t *testing.T) {
	tests := map[string]func(path string) string{
		"a key left out": func(string) string { return "256 " + ed25519Fingerprint + " no comment (ED25519)\n" },
		"another fingerprint": func(string) string {
			return "256 " + rsa2048Fingerprint + " no comment (ED25519)\n2048 " + rsa2048Fingerprint + " no comment (RSA)\n"
		},
		"an RSA key of 1024 bits": func(string) string {
			return "256 " + ed25519Fingerprint + " no comment (ED25519)\n1024 " + rsa2048Fingerprint + " no comment (RSA)\n"
		},
		"a line more": func(path string) string { return keygenLinesOf(path) + "256 SHA256:x y (ED25519)\n" },
	}
	for about, output := range tests {
		t.Run(about, func(t *testing.T) {
			machine := newSSHMachine(t)
			ask(t, machine.job, rootapi.WriteRootKeys, rootapi.RootKeysFields{Keys: []rootapi.SSHKey{ed25519Key}})
			machine.keygenOutput = output
			before := filesOf(t, machine.job)

			wantCode(t, machine.job, rootapi.WriteRootKeys, rootapi.RootKeysFields{Keys: []rootapi.SSHKey{ed25519Key, rsa2048Key}}, rootapi.CodeFailed)

			if after := filesOf(t, machine.job); !reflect.DeepEqual(after, before) {
				t.Errorf("the files changed:\nbefore: %q\nafter:  %q", before, after)
			}
		})
	}
}

func TestTheKeyOperationsRefuseKeysThatBreakTheKeyRule(t *testing.T) {
	tests := map[string]rootapi.SSHKey{
		"an RSA key of 1024 bits":   {Type: "ssh-rsa", Key: rsa1024Base64},
		"options in the type":       {Type: `command="/bin/sh" ssh-ed25519`, Key: ed25519Base64},
		"a type outside the list":   {Type: "ssh-dss", Key: ed25519Base64},
		"another type's key":        {Type: "ssh-rsa", Key: ed25519Base64},
		"a line feed in the key":    {Type: "ssh-ed25519", Key: ed25519Base64 + "\nssh-ed25519 " + ed25519Base64},
		"a comment after the key":   {Type: "ssh-ed25519", Key: ed25519Base64 + " me@laptop"},
		"no base64":                 {Type: "ssh-ed25519", Key: "not base64!"},
		"the key of no type at all": {Type: "", Key: ed25519Base64},
	}
	for about, key := range tests {
		t.Run(about, func(t *testing.T) {
			machine := newSSHMachine(t)
			filesBefore := filesOf(t, machine.job)

			wantCode(t, machine.job, rootapi.WriteRootKeys, rootapi.RootKeysFields{Keys: []rootapi.SSHKey{key}}, rootapi.CodeInvalid)
			wantCode(t, machine.job, rootapi.WriteAccountSSH, rootapi.AccountSSHFields{Username: alice, ShellAccess: true, Keys: []rootapi.SSHKey{key}}, rootapi.CodeInvalid)

			checkNothingWasDone(t, machine.job, filesBefore)
			if commands := machine.system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q, want nothing", commands)
			}
		})
	}
	machine := newSSHMachine(t)
	wantCode(t, machine.job, rootapi.WriteRootKeys, rootapi.RootKeysFields{Keys: []rootapi.SSHKey{ed25519Key, ed25519Key}}, rootapi.CodeInvalid)
}

func TestWriteAccountSSHGivesTheShellAndTheKeyFile(t *testing.T) {
	machine := newSSHMachine(t)

	ask(t, machine.job, rootapi.WriteAccountSSH, rootapi.AccountSSHFields{Username: alice, ShellAccess: true, Keys: []rootapi.SSHKey{ed25519Key, rsa2048Key}})

	path := machine.job.path(accountKeyFile(alice))
	if content := readFile(t, path); content != bothKeysFile {
		t.Errorf("wrote\n%s\nwant\n%s", content, bothKeysFile)
	}
	if mode := fileMode(t, path); mode != 0o640 {
		t.Errorf("the mode is %o, want 640", mode)
	}
	wantGroupSet(t, machine.system, path+newFileSuffix, alice)
	wantShell := []string{"/usr/sbin/usermod", "--shell", "/bin/bash", "--", alice}
	if commands := machine.system.commandsRun(); !slices.Equal(commands[0], wantShell) {
		t.Errorf("ran %q, want %q first", commands, wantShell)
	}
}

func TestWriteAccountSSHRunsNothingForAShellThatIsRight(t *testing.T) {
	machine := newSSHMachine(t)

	ask(t, machine.job, rootapi.WriteAccountSSH, rootapi.AccountSSHFields{Username: alice, ShellAccess: false, Keys: []rootapi.SSHKey{}})
	ask(t, machine.job, rootapi.WriteAccountSSH, rootapi.AccountSSHFields{Username: bob, ShellAccess: true, Keys: []rootapi.SSHKey{}})

	if commands := machine.system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want nothing", commands)
	}
}

func TestWriteAccountSSHWithoutShellAccessTakesTheKeysAway(t *testing.T) {
	machine := newSSHMachine(t)
	ask(t, machine.job, rootapi.WriteAccountSSH, rootapi.AccountSSHFields{Username: bob, ShellAccess: true, Keys: []rootapi.SSHKey{ed25519Key}})
	machine.system.commands = nil

	ask(t, machine.job, rootapi.WriteAccountSSH, rootapi.AccountSSHFields{Username: bob, ShellAccess: false, Keys: []rootapi.SSHKey{}})

	if isThere, _ := exists(machine.job.path(accountKeyFile(bob))); isThere {
		t.Error("the key file is there, want it removed")
	}
	if commands := machine.system.commandsRun(); !reflect.DeepEqual(commands, [][]string{{"/usr/sbin/usermod", "--shell", noLoginShell, "--", bob}}) {
		t.Errorf("ran %q, want the shell taken away", commands)
	}
}

func TestWriteAccountSSHRefusals(t *testing.T) {
	tests := map[string]rootapi.AccountSSHFields{
		"keys without shell access":       {Username: alice, ShellAccess: false, Keys: []rootapi.SSHKey{ed25519Key}},
		"a user outside the panel":        {Username: "root", ShellAccess: true, Keys: []rootapi.SSHKey{}},
		"a user the system does not know": {Username: "carol1", ShellAccess: true, Keys: []rootapi.SSHKey{}},
		"no username":                     {Username: "", ShellAccess: true, Keys: []rootapi.SSHKey{}},
	}
	for about, fields := range tests {
		t.Run(about, func(t *testing.T) {
			machine := newSSHMachine(t)
			filesBefore := filesOf(t, machine.job)

			refused(t, machine.job, rootapi.WriteAccountSSH, fields)

			checkNothingWasDone(t, machine.job, filesBefore)
			if commands := machine.system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q, want nothing", commands)
			}
		})
	}
}

func TestWriteAccountSSHWithoutAnSSHServerSetsTheShellAlone(t *testing.T) {
	machine := newSSHMachine(t)
	if err := os.Remove(machine.job.path(sshdProgram)); err != nil {
		t.Fatal(err)
	}

	ask(t, machine.job, rootapi.WriteAccountSSH, rootapi.AccountSSHFields{Username: alice, ShellAccess: true, Keys: []rootapi.SSHKey{ed25519Key}})

	if isThere, _ := exists(machine.job.path(accountKeyFile(alice))); isThere {
		t.Error("wrote the key file without an SSH server")
	}
	if commands := machine.system.commandsRun(); len(commands) != 1 || commands[0][1] != "--shell" {
		t.Errorf("ran %q, want the shell set alone", commands)
	}
}

func TestLockSystemUser(t *testing.T) {
	tests := []struct {
		about    string
		username string
		locked   bool
		want     []string
	}{
		{"locks an open user", alice, true, []string{"/usr/sbin/usermod", "--expiredate", "1", "--", alice}},
		{"unlocks a locked user", bob, false, []string{"/usr/sbin/usermod", "--expiredate", "", "--", bob}},
		{"leaves a locked user", bob, true, nil},
		{"leaves an open user", alice, false, nil},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newSSHMachine(t)

			ask(t, machine.job, rootapi.LockSystemUser, rootapi.LockSystemUserFields{Username: test.username, Locked: test.locked})

			commands := machine.system.commandsRun()
			if test.want == nil && len(commands) != 0 || test.want != nil && !reflect.DeepEqual(commands, [][]string{test.want}) {
				t.Errorf("ran %q, want %q", commands, test.want)
			}
		})
	}
	machine := newSSHMachine(t)
	refused(t, machine.job, rootapi.LockSystemUser, rootapi.LockSystemUserFields{Username: "root", Locked: true})
	if commands := machine.system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q for root, want nothing", commands)
	}
}

// Rule: delete_user removes the account's key file, of a user the system has and of one it no
// longer has.
func TestDeleteUserRemovesTheAccountsKeyFile(t *testing.T) {
	for _, system := range []*fakeSystem{aliceInThePanelsGroup(), {}} {
		job := newJob(t, system)
		writeFile(t, job.path(accountKeyFile(alice)), "ssh-ed25519 "+ed25519Base64+"\n")

		ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

		if isThere, _ := exists(job.path(accountKeyFile(alice))); isThere {
			t.Error("the key file is there after the delete")
		}
	}
}
