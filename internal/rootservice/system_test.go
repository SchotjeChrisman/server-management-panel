package rootservice

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	missingName  = "nosuchname"
	missingGroup = "nosuchgroup"
)

func currentUserAndGroup(t *testing.T) (username, groupName string) {
	t.Helper()
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	group, err := user.LookupGroupId(current.Gid)
	if err != nil {
		t.Fatal(err)
	}
	return current.Username, group.Name
}

func TestHostUserExists(t *testing.T) {
	username, _ := currentUserAndGroup(t)
	tests := []struct {
		name string
		want bool
	}{
		{username, true},
		{"root", true},
		{missingName, false},
	}
	for _, test := range tests {
		exists, err := Host{}.UserExists(test.name)
		if err != nil || exists != test.want {
			t.Errorf("UserExists(%q) = %v, %v; want %v", test.name, exists, err, test.want)
		}
	}
}

func TestHostGroupExists(t *testing.T) {
	_, groupName := currentUserAndGroup(t)
	tests := []struct {
		name string
		want bool
	}{
		{groupName, true},
		{"root", true},
		{missingGroup, false},
	}
	for _, test := range tests {
		exists, err := Host{}.GroupExists(test.name)
		if err != nil || exists != test.want {
			t.Errorf("GroupExists(%q) = %v, %v; want %v", test.name, exists, err, test.want)
		}
	}
}

func TestHostUserInGroup(t *testing.T) {
	username, groupName := currentUserAndGroup(t)

	if isMember, err := (Host{}).UserInGroup(username, groupName); err != nil || !isMember {
		t.Errorf("UserInGroup(%q, %q) = %v, %v; want true", username, groupName, isMember, err)
	}
	// Nobody is put into the group "daemon" on Ubuntu, so the user running the tests is not in it.
	if isMember, err := (Host{}).UserInGroup(username, "daemon"); err != nil || isMember {
		t.Errorf("UserInGroup(%q, daemon) = %v, %v; want false", username, isMember, err)
	}
	if _, err := (Host{}).UserInGroup(username, missingGroup); err == nil {
		t.Error("UserInGroup with a missing group: got no error, want one")
	}
	if _, err := (Host{}).UserInGroup(missingName, groupName); err == nil {
		t.Error("UserInGroup with a missing user: got no error, want one")
	}
}

func TestHostPathExists(t *testing.T) {
	folder := t.TempDir()
	danglingLink := filepath.Join(folder, "link")
	if err := os.Symlink(filepath.Join(folder, "missing"), danglingLink); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		path string
		want bool
	}{
		{folder, true},
		{danglingLink, true},
		{filepath.Join(folder, "missing"), false},
	}
	for _, test := range tests {
		exists, err := Host{}.PathExists(test.path)
		if err != nil || exists != test.want {
			t.Errorf("PathExists(%q) = %v, %v; want %v", test.path, exists, err, test.want)
		}
	}
	if _, err := (Host{}).PathExists(filepath.Join(folder, "name\x00with-nul")); err == nil {
		t.Error("PathExists of a path that cannot be looked at: got no error, want one")
	}
}

func TestHostRunSucceeds(t *testing.T) {
	if _, err := (Host{}).Run(Command{Program: "/usr/bin/env"}); err != nil {
		t.Errorf("got error %v, want none", err)
	}
}

func TestHostRunFailsForAMissingProgram(t *testing.T) {
	if _, err := (Host{}).Run(Command{Program: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Error("got no error, want one")
	}
}

// The failing command prints its environment, which Run returns as its output.
func TestHostRunGivesACommandOnlyTheFixedEnvironment(t *testing.T) {
	t.Setenv("PANEL_SECRET", "must-not-leak")

	output, err := Host{}.Run(Command{Program: "/bin/sh", Arguments: []string{"-c", "/usr/bin/env; exit 3"}})
	if status, hasEnded := exitStatus(err); !hasEnded || status != 3 {
		t.Fatalf("got error %v, want the exit status 3", err)
	}
	text := string(output)
	for _, want := range []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"} {
		if !strings.Contains(text, want) {
			t.Errorf("output %q does not have %q", text, want)
		}
	}
	for _, unwanted := range []string{"PANEL_SECRET", "HOME="} {
		if strings.Contains(text, unwanted) {
			t.Errorf("output %q has %q", text, unwanted)
		}
	}
}

func TestHostRunHandsTheInputToTheProgram(t *testing.T) {
	output, err := Host{}.Run(Command{Program: "/usr/bin/cat", Input: "a password\n"})
	if err != nil || string(output) != "a password\n" {
		t.Errorf("Run = %q, %v; want the input back", output, err)
	}
}

func TestHostRunProgramHandsTheInputToTheProgram(t *testing.T) {
	output, err := Host{}.RunProgram("/usr/bin/cat", []string{"-"}, "SELECT 1;\n")
	if err != nil || string(output) != "SELECT 1;\n" {
		t.Errorf("RunProgram = %q, %v; want the input back", output, err)
	}
}

// The program starts another that keeps the output open, as a daemon gone wrong would.
func TestHostRunKillsAProgramThatHangs(t *testing.T) {
	host := Host{ProgramTimeout: 200 * time.Millisecond}
	started := time.Now()

	_, err := host.Run(Command{Program: "/bin/sh", Arguments: []string{"-c", "sleep 60 & sleep 60"}})
	if err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("got error %v, want one that says the program was stopped", err)
	}
	if _, hasEnded := exitStatus(err); hasEnded {
		t.Errorf("error %v has an exit status, want none for a killed program", err)
	}
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("Run returned after %s, want it soon after the timeout", waited)
	}
}

// Rule: a command with a timeout of its own runs for that long, longer than the host's.
func TestHostRunGivesACommandItsOwnTimeout(t *testing.T) {
	host := Host{ProgramTimeout: 50 * time.Millisecond}
	if _, err := host.Run(Command{Program: "/bin/sh", Arguments: []string{"-c", "sleep 0.3"}, Timeout: 5 * time.Second}); err != nil {
		t.Errorf("got error %v, want the program to run to its end", err)
	}
	_, err := host.Run(Command{Program: "/bin/sh", Arguments: []string{"-c", "sleep 60"}, Timeout: 100 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "longer than 100ms") {
		t.Errorf("got error %v, want one that names the command's own timeout", err)
	}
}

func TestHostAccount(t *testing.T) {
	username, _ := currentUserAndGroup(t)

	account, err := Host{}.Account(username)
	home, _ := os.UserHomeDir()
	want := Account{Uid: uint32(os.Getuid()), Gid: uint32(os.Getgid()), Home: home}
	if err != nil || account != want {
		t.Errorf("Account(%q) = %+v, %v; want %+v", username, account, err, want)
	}
	if _, err := (Host{}).Account(missingName); err == nil {
		t.Error("Account of a missing user: got no error, want one")
	}
}

func TestHostSetGroup(t *testing.T) {
	_, groupName := currentUserAndGroup(t)
	folder := t.TempDir()
	link := filepath.Join(folder, "link")
	if err := os.Symlink(filepath.Join(folder, "missing"), link); err != nil {
		t.Fatal(err)
	}

	if err := (Host{}).SetGroup(folder, groupName); err != nil {
		t.Errorf("SetGroup of a folder: got error %v, want none", err)
	}
	// A link that leads nowhere can only be given to a group when it is not followed.
	if err := (Host{}).SetGroup(link, groupName); err != nil {
		t.Errorf("SetGroup of a link: got error %v, want none", err)
	}
	if err := (Host{}).SetGroup(folder, missingGroup); err == nil {
		t.Error("SetGroup with a missing group: got no error, want one")
	}
}

// An argument is handed over as it is: no shell is there to read meaning into it.
func TestHostRunDoesNotUseAShell(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "made-by-a-shell")

	command := Command{Program: "/usr/bin/env", Arguments: []string{"--", "/usr/bin/true", "; touch " + marker, "$(touch " + marker + ")"}}
	if _, err := (Host{}).Run(command); err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if _, err := os.Lstat(marker); err == nil {
		t.Error("an argument was run as a shell command")
	}
}

func TestHostPeerUid(t *testing.T) {
	_, serverSide := connect(t)
	defer serverSide.Close()

	uid, err := Host{}.PeerUid(serverSide)
	if err != nil || uid != uint32(os.Getuid()) {
		t.Errorf("PeerUid = %d, %v; want %d", uid, err, os.Getuid())
	}
}

func TestHostPeerUidFailsOnAClosedConnection(t *testing.T) {
	_, serverSide := connect(t)
	serverSide.Close()

	if _, err := (Host{}).PeerUid(serverSide); err == nil {
		t.Error("got no error, want one")
	}
}
