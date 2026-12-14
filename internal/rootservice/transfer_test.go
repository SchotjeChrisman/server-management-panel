package rootservice

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

const testRun = "20261212-030000"

var startTransferCommand = []string{"/usr/bin/systemctl", "start", "server-panel-transfer.service"}

// transferMachine is a server on a machine with transfers installed and the key of storage 2.
// Its systemctl stands in for the transfer unit: it keeps the batch it finds, writes unitOutput
// into the output file and fails with unitErr.
type transferMachine struct {
	t      *testing.T
	server *Server
	system *fakeSystem
	job    *job
	// unitOutput is what the stand-in unit writes; unitErr what its start fails with;
	// whileUnitRuns runs while it "runs".
	unitOutput    string
	unitErr       error
	whileUnitRuns func()
	// unitState is what systemctl is-active says of the transfer unit.
	unitState string
	// batches are the batches the unit was started with.
	batches []string
}

func newTransferMachine(t *testing.T) *transferMachine {
	t.Helper()
	system := twoAccounts()
	server, _ := newTestServer(t, system)
	job := server.newJob()
	withTransfers(t, job)
	writeFile(t, job.path(storageKeyFile(2)), "private")
	writeFile(t, job.path(runFile(testRun, alice)), "the backup")
	machine := &transferMachine{t: t, server: server, system: system, job: job, unitState: "inactive", unitOutput: "sftp> ls backups\n"}
	system.answerCommand = machine.answerCommand
	return machine
}

func (machine *transferMachine) answerCommand(command Command) ([]byte, error) {
	if command.Arguments[0] == "is-active" {
		return []byte(machine.unitState + "\n"), errors.New("exit status 3")
	}
	if command.Timeout != 21660*time.Second {
		machine.t.Errorf("the transfer unit was given %s, want 21660 seconds", command.Timeout)
	}
	machine.batches = append(machine.batches, readFile(machine.t, machine.job.path(transferFolder+"/batch")))
	if machine.whileUnitRuns != nil {
		machine.whileUnitRuns()
	}
	writeFile(machine.t, machine.job.path(transferFolder+"/output"), machine.unitOutput)
	return nil, machine.unitErr
}

func (machine *transferMachine) transfer(operation rootapi.Operation, fields any) rootapi.Answer {
	machine.t.Helper()
	return machine.server.operateTransfer(requestFor(machine.t, operation, fields), transferOperations[operation])
}

func (machine *transferMachine) wantOK(answer rootapi.Answer) {
	machine.t.Helper()
	if !answer.OK {
		machine.t.Fatalf("answered %+v, want ok", answer)
	}
}

func (machine *transferMachine) unitStarts() int {
	return len(slices.DeleteFunc(machine.system.commandsRun(), func(command []string) bool { return !slices.Equal(command, startTransferCommand) }))
}

func storageBox() rootapi.StorageFields {
	return rootapi.StorageFields{Storage: 2, Host: "u123456.storage.example", Port: 23, User: "u123456", Folder: "/srv/backups", Keys: []string{ed25519HostKey, rsaHostKey}}
}

func aliceSend() rootapi.SendBackupFields {
	return rootapi.SendBackupFields{StorageFields: storageBox(), Run: testRun, Username: alice}
}

// Rule: a check writes the storage's ssh_config and known_hosts and a batch that makes each
// level of the folder with -mkdir and lists it, each root's with the group panel-backup and
// mode 0640; it starts the transfer unit with 21660 seconds and answers ok when it ended well.
func TestCheckStorage(t *testing.T) {
	machine := newTransferMachine(t)

	machine.wantOK(machine.transfer(rootapi.CheckStorage, storageBox()))

	checkGolden(t, "storage-ssh-config", []byte(readFile(t, machine.job.path(transferFolder+"/ssh_config"))))
	checkGolden(t, "storage-known-hosts", []byte(readFile(t, machine.job.path(transferFolder+"/known_hosts"))))
	if want := []string{"-mkdir /srv\n-mkdir /srv/backups\nls /srv/backups\n"}; !slices.Equal(machine.batches, want) {
		t.Errorf("the unit got the batches %q, want %q", machine.batches, want)
	}
	for _, name := range []string{"ssh_config", "known_hosts", "batch"} {
		file := transferFolder + "/" + name
		if info, err := os.Stat(machine.job.path(file)); err != nil || info.Mode().Perm() != 0o640 {
			t.Errorf("%s: %v, %v; want mode 0640", file, info, err)
		}
		if !slices.Contains(machine.system.groupsSet, machine.job.path(file+".new")+" panel-backup") {
			t.Errorf("groups set %q, want %s given to panel-backup", machine.system.groupsSet, file)
		}
	}
	if machine.unitStarts() != 1 {
		t.Errorf("ran %q, want the unit started once", machine.system.commandsRun())
	}
}

// Rule: a send makes the folder, puts the run's file under a .part name and renames it, and
// removes the file here once the send ended well; one that failed leaves it here.
func TestSendBackup(t *testing.T) {
	machine := newTransferMachine(t)

	machine.wantOK(machine.transfer(rootapi.SendBackup, aliceSend()))

	if len(machine.batches) != 1 {
		t.Fatalf("the unit got the batches %q", machine.batches)
	}
	checkGolden(t, "send-batch", []byte(machine.batches[0]))
	if isThere, _ := exists(machine.job.path(runFile(testRun, alice))); isThere {
		t.Error("the run's file is still here after a send that ended well")
	}

	machine = newTransferMachine(t)
	machine.unitErr = exitedWith(1)
	wantRefusal(t, machine.transfer(rootapi.SendBackup, aliceSend()), rootapi.CodeFailed)
	if isThere, _ := exists(machine.job.path(runFile(testRun, alice))); !isThere {
		t.Error("the run's file is gone after a send that failed")
	}
}

// Rule: a removal names each file with -rm, so one that is gone already passes; on a server
// without transfers it answers ok and starts nothing.
func TestRemoveStored(t *testing.T) {
	machine := newTransferMachine(t)
	files := []rootapi.StoredFile{{Run: testRun, Username: alice}, {Run: "20261211-030000", Username: bob}}

	machine.wantOK(machine.transfer(rootapi.RemoveStored, rootapi.RemoveStoredFields{StorageFields: storageBox(), Files: files}))

	want := "-rm /srv/backups/20261212-030000-alice1.tar.gz\n-rm /srv/backups/20261211-030000-bob12.tar.gz\n"
	if !slices.Equal(machine.batches, []string{want}) {
		t.Errorf("the unit got the batches %q, want %q", machine.batches, want)
	}

	machine = newTransferMachine(t)
	os.Remove(machine.job.path(transferUnitFile))
	machine.wantOK(machine.transfer(rootapi.RemoveStored, rootapi.RemoveStoredFields{StorageFields: storageBox(), Files: files}))
	if machine.unitStarts() != 0 {
		t.Errorf("ran %q on a server without transfers", machine.system.commandsRun())
	}
}

// Rule: a transfer whose unit failed answers failed with the last lines of sftp's output, each
// line bounded as every output line is.
func TestFailedTransferAnswersTheLastLines(t *testing.T) {
	machine := newTransferMachine(t)
	machine.unitErr = exitedWith(1)
	var output strings.Builder
	for number := range 50 {
		fmt.Fprintf(&output, "line %d\x1b[31m\n", number+1)
	}
	machine.unitOutput = output.String()

	answer := machine.transfer(rootapi.CheckStorage, storageBox())

	wantRefusal(t, answer, rootapi.CodeFailed)
	if len(answer.Output) != 40 || answer.Output[38] != "line 50 [31m" || !strings.HasPrefix(answer.Output[39], "the transfer failed") {
		t.Errorf("answered the output %q", answer.Output)
	}
}

// Rule: an output that is a named pipe or a link is not read.
func TestTransferReadsOnlyARegularOutputFile(t *testing.T) {
	for about, put := range map[string]func(path string) error{
		"a named pipe": func(path string) error { return syscall.Mkfifo(path, 0o644) },
		"a link":       func(path string) error { return os.Symlink("/etc/shadow", path) },
	} {
		t.Run(about, func(t *testing.T) {
			machine := newTransferMachine(t)
			machine.system.answerCommand = func(command Command) ([]byte, error) {
				if command.Arguments[0] == "is-active" {
					return []byte("inactive\n"), nil
				}
				return nil, errors.Join(put(machine.job.path(transferFolder+"/output")), exitedWith(1))
			}

			answer := machine.transfer(rootapi.CheckStorage, storageBox())

			wantRefusal(t, answer, rootapi.CodeFailed)
			if !slices.ContainsFunc(answer.Output, func(line string) bool { return strings.HasPrefix(line, "the output of the transfer was not read") }) {
				t.Errorf("answered the output %q", answer.Output)
			}
		})
	}
}

// Rule: every transfer checks the storage's fields by their rules, that transfers are installed
// and that the storage has its key, and a send that the run's file is a regular file; it starts
// no unit for a request that breaks one.
func TestTransferRefusals(t *testing.T) {
	withStorage := func(change func(fields *rootapi.StorageFields)) rootapi.StorageFields {
		fields := storageBox()
		change(&fields)
		return fields
	}
	withSend := func(change func(fields *rootapi.SendBackupFields)) rootapi.SendBackupFields {
		fields := aliceSend()
		change(&fields)
		return fields
	}
	tests := []struct {
		about     string
		operation rootapi.Operation
		fields    any
		prepare   func(machine *transferMachine)
		code      string
	}{
		{about: "This server", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.Storage = 1 }), code: rootapi.CodeInvalid},
		{about: "an address as host", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.Host = "192.0.2.10" }), code: rootapi.CodeInvalid},
		{about: "a host with a line break", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.Host = "a.example\nProxyCommand x" }), code: rootapi.CodeInvalid},
		{about: "port 0", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.Port = 0 }), code: rootapi.CodeInvalid},
		{about: "a user with a space", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.User = "u1 x" }), code: rootapi.CodeInvalid},
		{about: "a user that begins with -", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.User = "-oProxyCommand" }), code: rootapi.CodeInvalid},
		{about: "a folder with ..", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.Folder = "../etc" }), code: rootapi.CodeInvalid},
		{about: "a folder with a line break", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.Folder = "a\nrm x" }), code: rootapi.CodeInvalid},
		{about: "no host key", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.Keys = nil }), code: rootapi.CodeInvalid},
		{about: "a host in front of a key", operation: rootapi.CheckStorage, fields: withStorage(func(fields *rootapi.StorageFields) { fields.Keys = []string{"evil.example " + ed25519HostKey} }), code: rootapi.CodeInvalid},
		{
			about: "no key of the storage", operation: rootapi.CheckStorage, fields: storageBox(), code: rootapi.CodeMissing,
			prepare: func(machine *transferMachine) { os.Remove(machine.job.path(storageKeyFile(2))) },
		},
		{
			about: "transfers not installed", operation: rootapi.CheckStorage, fields: storageBox(), code: rootapi.CodeUnreachable,
			prepare: func(machine *transferMachine) { os.Remove(machine.job.path(sftpProgram)) },
		},
		{about: "a run of another form", operation: rootapi.SendBackup, fields: withSend(func(fields *rootapi.SendBackupFields) { fields.Run = "../keys" }), code: rootapi.CodeInvalid},
		{about: "no username", operation: rootapi.SendBackup, fields: withSend(func(fields *rootapi.SendBackupFields) { fields.Username = "" }), code: rootapi.CodeInvalid},
		{about: "a run without the account's file", operation: rootapi.SendBackup, fields: withSend(func(fields *rootapi.SendBackupFields) { fields.Username = bob }), code: rootapi.CodeMissing},
		{
			about: "a run's file that is a link", operation: rootapi.SendBackup, fields: aliceSend(), code: rootapi.CodeMissing,
			prepare: func(machine *transferMachine) {
				file := machine.job.path(runFile(testRun, alice))
				os.Remove(file)
				if err := os.Symlink("/etc/shadow", file); err != nil {
					t.Fatal(err)
				}
			},
		},
		{about: "no file to remove", operation: rootapi.RemoveStored, fields: rootapi.RemoveStoredFields{StorageFields: storageBox()}, code: rootapi.CodeInvalid},
		{
			about: "501 files to remove", operation: rootapi.RemoveStored, code: rootapi.CodeInvalid,
			fields: rootapi.RemoveStoredFields{StorageFields: storageBox(), Files: slices.Repeat([]rootapi.StoredFile{{Run: testRun, Username: alice}}, 501)},
		},
		{
			about: "a file to remove of another form", operation: rootapi.RemoveStored, code: rootapi.CodeInvalid,
			fields: rootapi.RemoveStoredFields{StorageFields: storageBox(), Files: []rootapi.StoredFile{{Run: testRun, Username: "../x"}}},
		},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newTransferMachine(t)
			if test.prepare != nil {
				test.prepare(machine)
			}

			wantRefusal(t, machine.transfer(test.operation, test.fields), test.code)
			if machine.unitStarts() != 0 {
				t.Errorf("ran %q, want no unit started", machine.system.commandsRun())
			}
		})
	}
}

// Rule: one transfer runs at a time and a second is answered busy; while the unit runs, the
// one-operation lock is free for the other operations.
func TestTransfersHaveOneLock(t *testing.T) {
	machine := newTransferMachine(t)
	running, release := make(chan struct{}), make(chan struct{})
	machine.whileUnitRuns = func() {
		running <- struct{}{}
		<-release
	}
	answers := make(chan rootapi.Answer)
	go func() { answers <- machine.transfer(rootapi.CheckStorage, storageBox()) }()
	<-running

	wantRefusal(t, machine.transfer(rootapi.SendBackup, aliceSend()), rootapi.CodeBusy)
	other := machine.server.operateOneAtATime(requestFor(t, rootapi.RemoveStorageKey, rootapi.StorageNumberFields{Storage: 3}))
	if !other.OK {
		t.Errorf("another operation was answered %+v while the unit ran", other)
	}

	close(release)
	machine.wantOK(<-answers)
	machine.whileUnitRuns = nil
	machine.wantOK(machine.transfer(rootapi.CheckStorage, storageBox()))
}

// Rule: a transfer while the unit still runs one that a root service before a restart started is
// answered busy, and the request folder is left as it was.
func TestTransferWaitsForAUnitItDidNotStart(t *testing.T) {
	machine := newTransferMachine(t)
	machine.unitState = "activating"
	filesBefore := filesOf(t, machine.job)

	wantRefusal(t, machine.transfer(rootapi.CheckStorage, storageBox()), rootapi.CodeBusy)
	if files := filesOf(t, machine.job); !maps.Equal(files, filesBefore) {
		t.Errorf("the files are\n%v\nwant\n%v", files, filesBefore)
	}
	if machine.unitStarts() != 0 {
		t.Errorf("ran %q, want no unit started", machine.system.commandsRun())
	}
}
