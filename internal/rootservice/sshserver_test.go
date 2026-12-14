package rootservice

import (
	"encoding/json/v2"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// The keys below were made with ssh-keygen and their fingerprints printed by ssh-keygen -l
// (carerules' tests).
const (
	ed25519Base64      = "AAAAC3NzaC1lZDI1NTE5AAAAIBOOgMQE8R5i3aKzCqL13rfJCWwJuXS0w/wLSwA3udIC"
	ed25519Fingerprint = "SHA256:lWm9zZzsjSahhzoq895R0sYMUDWlAkbDPOBhb1VFdJ0"
	rsa2048Base64      = "AAAAB3NzaC1yc2EAAAADAQABAAABAQC5g2v6IUeyP2Z1Zza2Jbu4ftpcQUIBU+v9wLZ6wmTMYJPy9rmAva/ZC3y2busIYRDLUmQKWo+30dM91KneFjh78wks2NwTo1isEuGXfVA7Y8uaUmhmoH2G9W/+Aw5+4CxGEYFEojbHDlngsf9o14OA1l0mOWHZ1sL9Mjtjt7QQz/rBH9DGJ2DKoaPaaWkbH753f9rl2WzEGqCeiLiwPNkClp16YaSx1q8NyZMY6J7xLvLNSKZNMEw8FX81FlbQHmFQ1ByIoXVB2yX66hQdo7w+qofygSEhee/WMaQWc9Ml8u53lAqtoYLn5OfYf2EIEuxqiOUUGwQL0C6mUZ/67GFr"
	rsa2048Fingerprint = "SHA256:6NL0bnRkydW8QundxuAjw8cPgvv3RgRh3xvL4cbK3M0"
	rsa1024Base64      = "AAAAB3NzaC1yc2EAAAADAQABAAAAgQDGrqO+fg4SIOk/bQS4AfjN67hOfVUTjGloKJeHejoujLmfTu09mTlFyeHYDSZunubUcuwKLOHSdLQO4bizH1a9KQV82QuZ8kNvk23vKTBfBIdvc7Joop3qong8StTKvJaJEri3Oo4gVVf7LVcOn9o3y793j6OCz51RE/ALduq6SQ=="
)

var (
	ed25519Key = rootapi.SSHKey{Type: "ssh-ed25519", Key: ed25519Base64}
	rsa2048Key = rootapi.SSHKey{Type: "ssh-rsa", Key: rsa2048Base64}
)

// sshMachine is a machine with an SSH server. Its sshd -T prints serverSettings and sshd -t fails
// with testErr; systemctl show prints socket for the socket unit; journalctl prints journal.
type sshMachine struct {
	t              *testing.T
	system         *fakeSystem
	job            *job
	serverSettings string
	socket         string
	journal        string
	testErr        error
	keygenOutput   func(path string) string
}

func newSSHMachine(t *testing.T) *sshMachine {
	t.Helper()
	system := twoAccounts()
	machine := &sshMachine{
		t: t, system: system, job: newJob(t, system),
		serverSettings: "port 22\npasswordauthentication yes\npermitrootlogin without-password\n",
		socket:         "LoadState=loaded\nListen=0.0.0.0:22 (Stream)\n",
	}
	writeFile(t, machine.job.path(sshdProgram), "")
	for _, folder := range []string{sshServerFolder, accountKeysFolder} {
		if err := os.MkdirAll(machine.job.path(folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, machine.job.path(passwdFile), "root:x:0:0:root:/root:/bin/bash\nalice1:x:1001:1001::/home/alice1:/usr/sbin/nologin\nbob12:x:1002:1002::/home/bob12:/bin/bash\n")
	writeFile(t, machine.job.path(shadowFile), "root:*:20000:0:99999:7:::\nalice1:!:20000:0:99999:7:::\nbob12:!:20000:0:99999:7::1:\n")
	machine.keygenOutput = keygenLinesOf
	system.answerCommand = machine.answer
	return machine
}

func (machine *sshMachine) answer(command Command) ([]byte, error) {
	switch {
	case command.Program == sshdProgram && command.Arguments[0] == "-T":
		return []byte(machine.serverSettings), nil
	case command.Program == sshdProgram:
		return []byte("/etc/ssh/sshd_config.d/00-server-panel.conf line 2: Bad configuration option\n"), machine.testErr
	case command.Program == journalctlProgram:
		return []byte(machine.journal), nil
	case command.Program == sshKeygenProgram:
		return []byte(machine.keygenOutput(command.Arguments[2])), nil
	case command.Program == systemctlProgram && command.Arguments[0] == "show":
		return []byte(machine.socket), nil
	}
	return nil, nil
}

// keygenLinesOf is what ssh-keygen -l prints of a key file the root service wrote.
func keygenLinesOf(path string) string {
	content, _ := os.ReadFile(path)
	fingerprints := map[string]string{ed25519Base64: "256 " + ed25519Fingerprint + " no comment (ED25519)", rsa2048Base64: "2048 " + rsa2048Fingerprint + " no comment (RSA)"}
	var lines strings.Builder
	for line := range strings.Lines(string(content)) {
		_, encoded, _ := strings.Cut(strings.TrimSpace(line), " ")
		lines.WriteString(fingerprints[encoded] + "\n")
	}
	return lines.String()
}

func (machine *sshMachine) readSSH() rootapi.SSHServer {
	machine.t.Helper()
	var server rootapi.SSHServer
	if err := json.Unmarshal(ask(machine.t, machine.job, rootapi.ReadSSH, rootapi.NoFields{}), &server); err != nil {
		machine.t.Fatal(err)
	}
	return server
}

func TestTheSSHServerFileAgainstItsGoldenFiles(t *testing.T) {
	tests := map[string]string{
		"sshd-password-logins-unset.conf": rootapi.PasswordLoginsUnset,
		"sshd-password-logins-on.conf":    rootapi.PasswordLoginsOn,
		"sshd-password-logins-off.conf":   rootapi.PasswordLoginsOff,
	}
	for golden, word := range tests {
		t.Run(golden, func(t *testing.T) {
			machine := newSSHMachine(t)

			ask(t, machine.job, rootapi.WriteSSHServer, rootapi.SSHServerFields{PasswordLogins: word})

			checkGolden(t, golden, []byte(readFile(t, machine.job.path(sshServerFile))))
			wantCommands := [][]string{{"/usr/sbin/sshd", "-t"}, {"/usr/bin/systemctl", "try-reload-or-restart", "ssh.service"}}
			if commands := machine.system.commandsRun(); !reflect.DeepEqual(commands, wantCommands) {
				t.Errorf("ran %q, want %q", commands, wantCommands)
			}
			if entries, _ := os.ReadDir(machine.job.path(sshServerFolder)); len(entries) != 1 {
				t.Errorf("the folder holds %v, want the panel's file alone", entries)
			}
		})
	}
}

func TestWriteSSHServerPutsTheOldFileBackWhenTheTestFails(t *testing.T) {
	machine := newSSHMachine(t)
	ask(t, machine.job, rootapi.WriteSSHServer, rootapi.SSHServerFields{PasswordLogins: rootapi.PasswordLoginsOn})
	before := filesOf(t, machine.job)
	machine.testErr = exitedWith(255)
	machine.system.commands = nil

	reason := wantCode(t, machine.job, rootapi.WriteSSHServer, rootapi.SSHServerFields{PasswordLogins: rootapi.PasswordLoginsOff}, rootapi.CodeFailed)

	if after := filesOf(t, machine.job); !reflect.DeepEqual(after, before) {
		t.Errorf("the files changed:\nbefore: %q\nafter:  %q", before, after)
	}
	if commands := machine.system.commandsRun(); !reflect.DeepEqual(commands, [][]string{{"/usr/sbin/sshd", "-t"}}) {
		t.Errorf("ran %q, want the test alone and no reload", commands)
	}
	if !strings.Contains(reason, "did not accept") {
		t.Errorf("refused with %q, want the test's refusal", reason)
	}
}

func TestWriteSSHServerRefusals(t *testing.T) {
	machine := newSSHMachine(t)
	filesBefore := filesOf(t, machine.job)
	for _, word := range []string{"yes", "no", "On", "off\n"} {
		wantCode(t, machine.job, rootapi.WriteSSHServer, rootapi.SSHServerFields{PasswordLogins: word}, rootapi.CodeInvalid)
	}
	checkNothingWasDone(t, machine.job, filesBefore)

	if err := os.Remove(machine.job.path(sshdProgram)); err != nil {
		t.Fatal(err)
	}
	filesBefore = filesOf(t, machine.job)
	wantCode(t, machine.job, rootapi.WriteSSHServer, rootapi.SSHServerFields{}, rootapi.CodeUnreachable)
	wantCode(t, machine.job, rootapi.ReadSSH, rootapi.NoFields{}, rootapi.CodeUnreachable)
	wantCode(t, machine.job, rootapi.WriteRootKeys, rootapi.RootKeysFields{Keys: []rootapi.SSHKey{}}, rootapi.CodeUnreachable)
	checkNothingWasDone(t, machine.job, filesBefore)
}

func TestReadSSHTakesThePortsOfTheServerAndOfItsSocket(t *testing.T) {
	tests := []struct {
		about     string
		settings  string
		socket    string
		wantPorts []int
	}{
		{"the socket on another port than the server", "port 2222\npasswordauthentication no\n",
			"LoadState=loaded\nListen=0.0.0.0:22 (Stream)\nListen=[::]:2200 (Stream)\nListen=/run/sshd.sock (Datagram)\n", []int{22, 2200, 2222}},
		{"the same port twice", "port 22\nport 22\npasswordauthentication no\n", "LoadState=loaded\nListen=[::]:22 (Stream)\n", []int{22}},
		{"without the socket unit", "port 22\nport 2222\npasswordauthentication no\n", "LoadState=not-found\n", []int{22, 2222}},
		{"a socket unit that is not loaded", "port 22\npasswordauthentication no\n", "LoadState=masked\nListen=0.0.0.0:2200 (Stream)\n", []int{22}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newSSHMachine(t)
			machine.serverSettings, machine.socket = test.settings, test.socket

			server := machine.readSSH()

			if !slices.Equal(server.Ports, test.wantPorts) || server.PasswordAuthentication != "no" {
				t.Errorf("read the ports %v and password %q, want %v and no", server.Ports, server.PasswordAuthentication, test.wantPorts)
			}
		})
	}
}

func TestReadSSHListsTheKeysOfRootsOwnFiles(t *testing.T) {
	machine := newSSHMachine(t)
	writeFile(t, machine.job.path(rootKeyFiles[0]), `# root's keys
command="/usr/bin/backup",no-pty ssh-ed25519 `+ed25519Base64+" backup@elsewhere \x1b[31mred\x1b[0m and a comment longer than sixty-four bytes in all\n"+
		"ssh-rsa "+rsa2048Base64+"\n"+
		"ssh-rsa "+rsa1024Base64+" too short\n"+
		"ssh-ed25519 not-base64 nothing\n")
	if err := os.Symlink("/etc/shadow", machine.job.path(rootKeyFiles[1])); err != nil {
		t.Fatal(err)
	}

	server := machine.readSSH()

	want := []rootapi.RootKey{
		{SSHKey: ed25519Key, Fingerprint: ed25519Fingerprint, Comment: "backup@elsewhere ?[31mred?[0m and a comment longer than sixty-fo", File: rootKeyFiles[0]},
		{SSHKey: rsa2048Key, Fingerprint: rsa2048Fingerprint, Comment: "", File: rootKeyFiles[0]},
	}
	if !reflect.DeepEqual(server.RootKeys, want) {
		t.Errorf("listed %+v, want %+v", server.RootKeys, want)
	}
}

func TestReadSSHKeepsTheNewestUseOfEachKey(t *testing.T) {
	machine := newSSHMachine(t)
	accepted := " host sshd-session[3034]: Accepted publickey for "
	machine.journal = "1796956946.135619" + accepted + "root from 127.0.0.1 port 40858 ssh2: ED25519 " + ed25519Fingerprint + "\n" +
		"1796957000.5" + accepted + "root from 127.0.0.1 port 40860 ssh2: ED25519 " + ed25519Fingerprint + "\n" +
		"1796950000" + accepted + "alice1 from 10.0.0.2 port 1 ssh2: RSA " + rsa2048Fingerprint + "\n" +
		"1796950001" + accepted + "Not_A_User from 10.0.0.2 port 1 ssh2: RSA " + rsa2048Fingerprint + "\n"

	server := machine.readSSH()

	want := []rootapi.KeyUse{
		{Login: alice, Fingerprint: rsa2048Fingerprint, MomentUnix: 1796950000},
		{Login: "root", Fingerprint: ed25519Fingerprint, MomentUnix: 1796957000},
	}
	if !reflect.DeepEqual(server.KeyUses, want) {
		t.Errorf("read %+v, want %+v", server.KeyUses, want)
	}
	wantJournal := []string{
		"/usr/bin/journalctl", "--unit=ssh.service", "--since=-30days", "--output=short-unix", "--no-pager", "--quiet",
		"--grep=^Accepted publickey for ",
	}
	if commands := machine.system.commandsRun(); !slices.ContainsFunc(commands, func(command []string) bool { return slices.Equal(command, wantJournal) }) {
		t.Errorf("ran %q, want %q", commands, wantJournal)
	}
}
