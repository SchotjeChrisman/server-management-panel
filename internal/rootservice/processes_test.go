package rootservice

import (
	"bufio"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// The processes of these tests live in a stand-in /proc under the job's file root.

const (
	aliceUid = uidOfFakeAccounts
	// rootServicePid stands in for the root service's own pid.
	rootServicePid = 4242
)

type fakeProcess struct {
	id, parent, ticks, start, residentPages int64
	uid                                     uint32
	state                                   string
	commandLine                             string
}

func writeProcess(t *testing.T, job *job, process fakeProcess) {
	t.Helper()
	state := process.state
	if state == "" {
		state = "S"
	}
	folder := job.processFolder(process.id)
	writeFile(t, folder+"/status", fmt.Sprintf("Name:\tx\nUid:\t%d\t%d\t%d\t%d\n", process.uid, process.uid, process.uid, process.uid))
	writeFile(t, folder+"/stat", fmt.Sprintf("%d (x) %s %d 2 2 0 -1 0 0 0 0 0 %d 0 0 0 20 0 1 0 %d 1000 %d 0 0 0 0\n",
		process.id, state, process.parent, process.ticks, process.start, process.residentPages))
	writeFile(t, folder+"/cmdline", process.commandLine)
	writeFile(t, folder+"/io", "rchar: 5\nwrite_bytes: 4096\n")
}

// processJob is alice1 (uid 1001) and bob12 (uid 1002) as the panel made them.
func processJob(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	system.accounts = map[string]Account{alice: {Uid: aliceUid, Gid: aliceUid, Home: "/home/" + alice}, bob: {Uid: bobUid, Gid: bobUid, Home: "/home/" + bob}}
	system.namesOfUid = map[uint32]string{aliceUid: alice, bobUid: bob, rootUid: "root", 1003: "Not A Name"}
	job := newJob(t, system)
	job.ownPid = rootServicePid
	if err := os.MkdirAll(job.path(procFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	return job, system
}

func TestReadProcessesListsTheBusiestAndLeavesOutTheRootServicesWork(t *testing.T) {
	job, _ := processJob(t)
	writeFile(t, job.path(procFolder+"/self/stat"), "not a process\n")
	writeProcess(t, job, fakeProcess{id: 10, uid: rootUid, parent: 1, ticks: 5, start: 100, residentPages: 2, commandLine: "/usr/sbin/sshd\x00-D\x00"})
	writeProcess(t, job, fakeProcess{id: 11, uid: aliceUid, parent: 1, ticks: 50, start: 200, residentPages: 3, commandLine: "php\x00run\x01\xff.php\x00\x00"})
	writeProcess(t, job, fakeProcess{id: 12, uid: rootUid, parent: 2, ticks: 90, start: 1})
	writeProcess(t, job, fakeProcess{id: 13, uid: aliceUid, parent: rootServicePid, ticks: 70, start: 300, commandLine: "rsync"})
	writeProcess(t, job, fakeProcess{id: 14, uid: bobUid, parent: 1, ticks: 99, start: 400, state: "Z", commandLine: "gone"})
	writeProcess(t, job, fakeProcess{id: 15, uid: 1003, parent: 1, ticks: 1, start: 500, commandLine: strings.Repeat("a", 300)})

	entries, count, err := job.readProcesses(time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	pageBytes := int64(os.Getpagesize())
	want := []rootapi.ProcessEntry{
		{ID: 11, Start: 200, Uid: aliceUid, User: alice, IsPanelAccount: true, Ticks: 50, ResidentBytes: 3 * pageBytes, WrittenBytes: 4096, Command: "php run??.php"},
		{ID: 10, Start: 100, Uid: rootUid, User: "root", Ticks: 5, ResidentBytes: 2 * pageBytes, WrittenBytes: 4096, Command: "/usr/sbin/sshd -D"},
		{ID: 15, Start: 500, Uid: 1003, Ticks: 1, WrittenBytes: 4096, Command: strings.Repeat("a", rootapi.MaxCommandBytes)},
	}
	if !slices.Equal(entries, want) {
		t.Errorf("listed\n%+v\nwant\n%+v", entries, want)
	}
	wantCount := rootapi.ProcessCount{Counted: 4, PerUid: []rootapi.UidCount{{Uid: rootUid, Processes: 2}, {Uid: aliceUid, Processes: 1}, {Uid: 1003, Processes: 1}}}
	if count.Counted != wantCount.Counted || count.IsCountCut || !slices.Equal(count.PerUid, wantCount.PerUid) {
		t.Errorf("counted %+v, want %+v", count, wantCount)
	}
}

func TestReadProcessesListsTheBusiest5000OfAFlood(t *testing.T) {
	job, _ := processJob(t)
	for number := range 5500 {
		writeProcess(t, job, fakeProcess{id: int64(100 + number), uid: bobUid, parent: 1, start: 1, commandLine: "flood"})
	}
	for number := range 500 {
		writeProcess(t, job, fakeProcess{id: int64(90000 + number), uid: aliceUid, parent: 1, ticks: 10, start: 1, commandLine: "busy"})
	}

	entries, count, err := job.readProcesses(time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	if len(entries) != monitorrules.MaxListedProcesses {
		t.Fatalf("listed %d processes, want %d", len(entries), monitorrules.MaxListedProcesses)
	}
	for _, entry := range entries[:500] {
		if entry.Uid != aliceUid {
			t.Fatalf("the busy processes are not listed first: %+v", entry)
		}
	}
	wantPerUid := []rootapi.UidCount{{Uid: bobUid, Processes: 5500}, {Uid: aliceUid, Processes: 500}}
	if count.Counted != 6000 || !slices.Equal(count.PerUid, wantPerUid) {
		t.Errorf("counted %+v, want 6000 with %+v", count, wantPerUid)
	}
}

func TestReadProcessesSaysWhenTheDeadlineCutTheCount(t *testing.T) {
	job, _ := processJob(t)
	writeProcess(t, job, fakeProcess{id: 10, uid: aliceUid, parent: 1, start: 1, commandLine: "php"})

	entries, count, err := job.readProcesses(time.Now().Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 || !count.IsCountCut || count.Counted != 0 {
		t.Errorf("listed %+v and counted %+v, want a cut count of nothing", entries, count)
	}
}

func TestProcessCountKeepsTheUidsWithTheMostProcesses(t *testing.T) {
	var counted []countedProcess
	for uid := range uint32(rootapi.MaxCountedUids + 1) {
		counted = append(counted, countedProcess{uid: uid})
	}
	counted = append(counted, countedProcess{uid: rootapi.MaxCountedUids})
	count := processCountOf(counted, false)
	if len(count.PerUid) != rootapi.MaxCountedUids || count.PerUid[0] != (rootapi.UidCount{Uid: rootapi.MaxCountedUids, Processes: 2}) {
		t.Errorf("kept %d uids, the first %+v", len(count.PerUid), count.PerUid[0])
	}
}

// processServer serves on a socket in front of a stand-in /proc.
func processServer(t *testing.T) (*Server, rootapi.Client, *job) {
	t.Helper()
	server, client := bandwidthServer(t)
	job := server.newJob()
	if err := os.MkdirAll(job.path(procFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	return server, client, job
}

// Rule: a line of the conversation stays under what one line may be, however the commands are
// escaped.
func TestReadProcessesAnswersInLinesThatFit(t *testing.T) {
	_, client, job := processServer(t)
	for number := range 600 {
		writeProcess(t, job, fakeProcess{id: int64(100 + number), uid: aliceUid, parent: 1, ticks: int64(number), start: 1, commandLine: strings.Repeat(`"`, 300)})
	}

	processes, err := client.ReadProcesses(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(processes.Entries) != 600 || processes.Entries[0].Ticks != 599 || processes.Counted != 600 {
		t.Errorf("read %d entries, the first %+v, counted %d", len(processes.Entries), processes.Entries[0], processes.Counted)
	}
	part, err := json.Marshal(rootapi.Line{Processes: linesOfEntries(processes.Entries, rootapi.MaxEntriesPerLine, rootapi.MaxListBytes)[0]})
	if err != nil || len(part) > rootapi.MaxLineBytes {
		t.Errorf("a line takes %d bytes, %v", len(part), err)
	}
}

func TestReadProcessesIsRefusedBusyBesideAnother(t *testing.T) {
	server, client, _ := processServer(t)
	release, err := server.takePlaceBeside(rootapi.ReadProcesses)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := client.ReadProcesses(context.Background()); !isRefusedWith(err, rootapi.CodeBusy) {
		t.Errorf("a second read: %v, want busy", err)
	}
}

func TestStopProcessHasTheCopyStopTheAccountsProcess(t *testing.T) {
	job, system := processJob(t)
	writeProcess(t, job, fakeProcess{id: 11, uid: aliceUid, parent: 1, start: 200, commandLine: "php"})
	system.workResult = []byte(`{"is_gone":false}`)

	ask(t, job, rootapi.StopProcess, rootapi.StopProcessFields{Username: alice, ID: 11, Start: 200})

	tasks := system.tasksGiven()
	if len(tasks) != 1 || tasks[0].Operation != rootapi.StopProcess || tasks[0].Uid != aliceUid || tasks[0].ProcessID != 11 || tasks[0].ProcessStart != 200 {
		t.Errorf("gave %+v, want alice's stop of 11 started at 200", tasks)
	}
}

// Rule: stop_process reaches only a running process of the account itself, with the start asked
// for and not the root service's own work; anything else gives the copy nothing to do.
func TestStopProcessRefusesWhatIsNotTheAccountsProcess(t *testing.T) {
	job, system := processJob(t)
	writeProcess(t, job, fakeProcess{id: 11, uid: aliceUid, parent: 1, start: 200, commandLine: "php"})
	writeProcess(t, job, fakeProcess{id: 12, uid: bobUid, parent: 1, start: 200, commandLine: "php"})
	writeProcess(t, job, fakeProcess{id: 13, uid: rootUid, parent: 1, start: 200, commandLine: "sshd"})
	writeProcess(t, job, fakeProcess{id: 14, uid: aliceUid, parent: rootServicePid, start: 200, commandLine: "rsync"})
	writeProcess(t, job, fakeProcess{id: 15, uid: aliceUid, parent: 1, start: 200, state: "Z", commandLine: "php"})
	tests := []struct {
		name   string
		fields rootapi.StopProcessFields
		code   string
	}{
		{"another account's process", rootapi.StopProcessFields{Username: alice, ID: 12, Start: 200}, rootapi.CodeMissing},
		{"root's process", rootapi.StopProcessFields{Username: alice, ID: 13, Start: 200}, rootapi.CodeMissing},
		{"another start", rootapi.StopProcessFields{Username: alice, ID: 11, Start: 201}, rootapi.CodeMissing},
		{"the root service's work", rootapi.StopProcessFields{Username: alice, ID: 14, Start: 200}, rootapi.CodeMissing},
		{"an ended process", rootapi.StopProcessFields{Username: alice, ID: 15, Start: 200}, rootapi.CodeMissing},
		{"no such pid", rootapi.StopProcessFields{Username: alice, ID: 99, Start: 200}, rootapi.CodeMissing},
		{"pid 1", rootapi.StopProcessFields{Username: alice, ID: 1, Start: 200}, rootapi.CodeInvalid},
		{"a negative start", rootapi.StopProcessFields{Username: alice, ID: 11, Start: -1}, rootapi.CodeInvalid},
		{"an account the panel did not make", rootapi.StopProcessFields{Username: "carol1", ID: 11, Start: 200}, rootapi.CodeInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			wantCode(t, job, rootapi.StopProcess, test.fields, test.code)
		})
	}
	if tasks := system.tasksGiven(); len(tasks) != 0 {
		t.Errorf("gave the copy %+v", tasks)
	}
}

func TestStopProcessAnswersWhatTheCopyFound(t *testing.T) {
	job, system := processJob(t)
	writeProcess(t, job, fakeProcess{id: 11, uid: aliceUid, parent: 1, start: 200, commandLine: "php"})
	fields := rootapi.StopProcessFields{Username: alice, ID: 11, Start: 200}

	system.workResult = []byte(`{"is_gone":true}`)
	wantCode(t, job, rootapi.StopProcess, fields, rootapi.CodeMissing)

	system.doWork = func(AccountTask) (jsontext.Value, error) { return nil, errors.New("operation not permitted") }
	if reason := wantCode(t, job, rootapi.StopProcess, fields, rootapi.CodeFailed); reason != "This process could not be stopped." {
		t.Errorf("answered %q", reason)
	}
}

// startOwnChild starts a program as a child of the tests and returns it with its start.
func startOwnChild(t *testing.T, program string, arguments ...string) (*exec.Cmd, int64) {
	t.Helper()
	child := exec.Command(program, arguments...)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { child.Process.Kill(); child.Wait() })
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", child.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	parsed, isStat := logparse.ParseProcessStat(string(stat))
	if !isStat {
		t.Fatalf("could not read %q", stat)
	}
	return child, parsed.Start
}

func signalOf(t *testing.T, child *exec.Cmd) syscall.Signal {
	t.Helper()
	child.Wait()
	status, isUnix := child.ProcessState.Sys().(syscall.WaitStatus)
	if !isUnix || !status.Signaled() {
		t.Fatalf("the child ended with %v", child.ProcessState)
	}
	return status.Signal()
}

func TestStopOwnProcessEndsTheProcessWithTerm(t *testing.T) {
	child, start := startOwnChild(t, "sleep", "60")
	stopped, err := stopOwnProcess(procFolder, int64(child.Process.Pid), start, stopWait)
	if err != nil || stopped.IsGone {
		t.Fatalf("answered %+v, %v", stopped, err)
	}
	if signal := signalOf(t, child); signal != syscall.SIGTERM {
		t.Errorf("ended by %v, want SIGTERM", signal)
	}
}

func TestStopOwnProcessKillsAProcessThatIgnoresTerm(t *testing.T) {
	child, start := startOwnChild(t, "sh", "-c", `trap "" TERM; while :; do sleep 0.1; done`)
	// Give the shell the moment to set its trap.
	time.Sleep(200 * time.Millisecond)
	stopped, err := stopOwnProcess(procFolder, int64(child.Process.Pid), start, 400*time.Millisecond)
	if err != nil || stopped.IsGone {
		t.Fatalf("answered %+v, %v", stopped, err)
	}
	if signal := signalOf(t, child); signal != syscall.SIGKILL {
		t.Errorf("ended by %v, want SIGKILL", signal)
	}
}

func TestStopOwnProcessLeavesAProcessWithAnotherStart(t *testing.T) {
	child, start := startOwnChild(t, "sleep", "60")
	stopped, err := stopOwnProcess(procFolder, int64(child.Process.Pid), start+1, stopWait)
	if err != nil || !stopped.IsGone {
		t.Fatalf("answered %+v, %v, want gone", stopped, err)
	}
	if err := child.Process.Signal(syscall.Signal(0)); err != nil {
		t.Errorf("the process with the other start was stopped: %v", err)
	}
}

// Rule: the two reads answered as a conversation take no fields, and answer invalid for any.
func TestListingReadsRefuseFields(t *testing.T) {
	for _, operation := range []rootapi.Operation{rootapi.ReadProcesses, rootapi.ReadMailQueue} {
		system := &fakeSystem{callerUid: webUid}
		server, _ := newTestServer(t, system)
		client, serverSide := connect(t)
		request, _ := json.Marshal(rootapi.Request{Operation: operation, Fields: jsontext.Value(`{"x":1}`)})
		go client.Write(append(request, '\n'))
		go server.handle(serverSide)

		line, err := bufio.NewReader(client).ReadString('\n')
		var answer rootapi.Answer
		if err != nil || json.Unmarshal([]byte(line), &answer) != nil || answer.OK || answer.Error != rootapi.CodeInvalid {
			t.Errorf("%s: sent %q, %v; want invalid", operation, line, err)
		}
		if commands := system.commandsRun(); len(commands) != 0 {
			t.Errorf("%s: ran %q", operation, commands)
		}
	}
}
