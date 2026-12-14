package rootservice

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// This file holds read_processes, which reads every process of the server, and stop_process, which
// has the account-work copy stop one process of its account. A process is an account's by its real
// uid, the one the kernel compares when a signal is sent. Command lines are text the accounts
// wrote: they are cut and made printable, and nothing is decided on them.

const (
	procFolder = "/proc"
	// processCountLimit is how long the count over all of /proc may take: about 30 microseconds a
	// process, so 100000 processes take about 3 seconds.
	processCountLimit = 10 * time.Second
	// maxCommandLineRead is how much of a command line is read; only its first bytes are shown.
	maxCommandLineRead = 4096
	// processUserCharacters is the rule of the Processes page for a user's name: 1 to 32 of these.
	processUserCharacters   = "abcdefghijklmnopqrstuvwxyz0123456789_-"
	maxProcessUserNameBytes = 32
)

var errProcessGone = errors.New("This process is no longer running.")

// countedProcess is what the count reads of one process: its pid, real uid and stat.
type countedProcess struct {
	id   int64
	uid  uint32
	stat logparse.ProcessStat
}

// serveReadProcesses answers read_processes as a conversation.
func (server *Server) serveReadProcesses(conn *net.UnixConn, request rootapi.Request) rootapi.Answer {
	read := func(job *job) ([]rootapi.ProcessEntry, any, error) {
		entries, count, err := job.readProcesses(time.Now().Add(processCountLimit))
		return entries, count, err
	}
	return serveListingRead(server, conn, request, read, func(part []rootapi.ProcessEntry) rootapi.Line {
		return rootapi.Line{Processes: part}
	})
}

// readProcesses counts every process of /proc per real uid until the deadline, then lists the
// MaxListedProcesses with the most ticks: /proc lists by pid, so a cut by place would drop the
// newest, which a flood of processes is made of.
func (job *job) readProcesses(deadline time.Time) ([]rootapi.ProcessEntry, rootapi.ProcessCount, error) {
	counted, isCountCut, err := job.countProcesses(deadline)
	if err != nil {
		return nil, rootapi.ProcessCount{}, err
	}
	slices.SortStableFunc(counted, func(one, other countedProcess) int { return cmp.Compare(other.stat.Ticks, one.stat.Ticks) })
	users := processUsers{job: job, known: map[uint32]processUser{}}
	entries := []rootapi.ProcessEntry{}
	for _, process := range counted {
		if len(entries) == monitorrules.MaxListedProcesses {
			break
		}
		if entry, isListed := job.processEntry(process, &users); isListed {
			entries = append(entries, entry)
		}
	}
	return entries, processCountOf(counted, isCountCut), nil
}

// countProcesses reads status and stat of every process. One that ends while it is read is left
// out, and so is one whose parent is the root service: that is the root service's work for an
// account.
func (job *job) countProcesses(deadline time.Time) (counted []countedProcess, isCountCut bool, err error) {
	names, err := os.ReadDir(job.path(procFolder))
	if err != nil {
		return nil, false, err
	}
	for _, name := range names {
		id, isProcess := processIDOf(name.Name())
		if !isProcess {
			continue
		}
		if time.Now().After(deadline) {
			return counted, true, nil
		}
		uid, stat, isRunning := job.readProcessIdentity(id)
		if isRunning && stat.Parent != job.ownPid {
			counted = append(counted, countedProcess{id: id, uid: uid, stat: stat})
		}
	}
	return counted, false, nil
}

// processIDOf reads an entry of /proc whose name is the digits of a pid.
func processIDOf(name string) (int64, bool) {
	if name == "" || strings.Trim(name, "0123456789") != "" {
		return 0, false
	}
	id, err := strconv.ParseInt(name, 10, 64)
	return id, err == nil
}

// readProcessIdentity reads the real uid and the stat of a process that still runs.
func (job *job) readProcessIdentity(id int64) (uint32, logparse.ProcessStat, bool) {
	folder := job.processFolder(id)
	status, statusErr := os.ReadFile(folder + "/status")
	statText, statErr := os.ReadFile(folder + "/stat")
	if statusErr != nil || statErr != nil {
		return 0, logparse.ProcessStat{}, false
	}
	uid, isUid := logparse.ParseRealUid(string(status))
	stat, isStat := logparse.ParseProcessStat(string(statText))
	return uid, stat, isUid && isStat && !stat.HasEnded
}

func (job *job) processFolder(id int64) string {
	return job.path(procFolder + "/" + strconv.FormatInt(id, 10))
}

// processEntry reads the command line and the written bytes of a counted process. A process
// without a command line is a kernel thread, which is counted and not listed.
func (job *job) processEntry(process countedProcess, users *processUsers) (rootapi.ProcessEntry, bool) {
	folder := job.processFolder(process.id)
	commandLine, err := readHead(folder+"/cmdline", maxCommandLineRead)
	command := strings.TrimRight(strings.ReplaceAll(commandLine, "\x00", " "), " ")
	if err != nil || command == "" {
		return rootapi.ProcessEntry{}, false
	}
	io, _ := os.ReadFile(folder + "/io")
	written, _ := logparse.ParseWrittenBytes(string(io))
	user := users.of(process.uid)
	return rootapi.ProcessEntry{
		ID: process.id, Start: process.stat.Start, Uid: process.uid, User: user.name, IsPanelAccount: user.isPanelAccount,
		Ticks: process.stat.Ticks, ResidentBytes: process.stat.ResidentPages * int64(os.Getpagesize()), WrittenBytes: written,
		Command: printableASCII(command, rootapi.MaxCommandBytes),
	}, true
}

// processUser is the system user of a uid as the Processes page shows it.
type processUser struct {
	name           string
	isPanelAccount bool
}

// processUsers looks each uid up once per read.
type processUsers struct {
	job   *job
	known map[uint32]processUser
}

// of returns the user's name when it follows the page's rule, and whether it is a panel account
// with that very uid. A uid that cannot be looked up shows as its number.
func (users *processUsers) of(uid uint32) processUser {
	if user, isKnown := users.known[uid]; isKnown {
		return user
	}
	var user processUser
	name, isKnown, err := users.job.system.UserNameOf(uid)
	if err == nil && isKnown && isProcessUserName(name) {
		user.name = name
		account, err := users.job.panelAccount(name)
		user.isPanelAccount = err == nil && account.Uid == uid
	}
	users.known[uid] = user
	return user
}

func isProcessUserName(name string) bool {
	return name != "" && len(name) <= maxProcessUserNameBytes && !strings.ContainsFunc(name, func(character rune) bool {
		return !strings.ContainsRune(processUserCharacters, character)
	})
}

// processCountOf counts the processes per uid, the most first, for at most MaxCountedUids uids.
func processCountOf(counted []countedProcess, isCountCut bool) rootapi.ProcessCount {
	perUid := map[uint32]int{}
	for _, process := range counted {
		perUid[process.uid]++
	}
	count := rootapi.ProcessCount{Counted: len(counted), IsCountCut: isCountCut, PerUid: []rootapi.UidCount{}}
	for uid, processes := range perUid {
		count.PerUid = append(count.PerUid, rootapi.UidCount{Uid: uid, Processes: processes})
	}
	slices.SortFunc(count.PerUid, func(one, other rootapi.UidCount) int {
		return cmp.Or(cmp.Compare(other.Processes, one.Processes), cmp.Compare(one.Uid, other.Uid))
	})
	count.PerUid = count.PerUid[:min(len(count.PerUid), rootapi.MaxCountedUids)]
	return count
}

// stopProcess has the account-work copy stop a process of the account: the process's real uid is
// the account's, its start the one asked for and its parent not the root service. The signal is
// sent as the account, so the kernel refuses it for any process that is not the account's.
func (job *job) stopProcess(fields rootapi.StopProcessFields) error {
	account, err := job.panelAccount(fields.Username)
	if err != nil {
		return err
	}
	process := monitorrules.Process{ID: fields.ID, Start: fields.Start}
	if err := process.Check(); err != nil {
		return err
	}
	if !job.isProcessOf(process, account.Uid) {
		return withCode(rootapi.CodeMissing, errProcessGone)
	}
	result, err := job.accountWork(account, AccountTask{Operation: rootapi.StopProcess, ProcessID: process.ID, ProcessStart: process.Start})
	if err != nil {
		job.say("%v", err)
		return withCode(rootapi.CodeFailed, errors.New("This process could not be stopped."))
	}
	var stopped processStop
	if err := json.Unmarshal(result, &stopped); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if stopped.IsGone {
		return withCode(rootapi.CodeMissing, errProcessGone)
	}
	job.say("stopped process %d of %s", process.ID, fields.Username)
	return nil
}

// isProcessOf says whether the process runs with the start asked for, as the uid, and not as the
// root service's own work.
func (job *job) isProcessOf(process monitorrules.Process, uid uint32) bool {
	foundUid, stat, isRunning := job.readProcessIdentity(process.ID)
	return isRunning && foundUid == uid && stat.Start == process.Start && stat.Parent != job.ownPid
}

// processStop is what the account-work copy answers of a stop.
type processStop struct {
	IsGone bool `json:"is_gone"`
}

const (
	// stopWait is how long the copy waits for a process to end after SIGTERM before it sends
	// SIGKILL, looking every stopPoll.
	stopWait = 5 * time.Second
	stopPoll = 200 * time.Millisecond
)

// stopOwnProcess is the copy's part of stop_process, done as the account: it takes the process,
// looks once more that it is the one with the start asked for, sends SIGTERM, and SIGKILL when the
// process is still there after wait. A process that is gone answers so; a signal the kernel
// refuses is an error.
func stopOwnProcess(proc string, id, start int64, wait time.Duration) (processStop, error) {
	process, err := os.FindProcess(int(id))
	if err != nil || !isRunningWithStart(proc, id, start) {
		return processStop{IsGone: true}, nil
	}
	if err := process.Signal(syscall.SIGTERM); err != nil {
		return processStop{IsGone: errors.Is(err, os.ErrProcessDone)}, ignoreProcessDone(err)
	}
	for waited := time.Duration(0); waited < wait; waited += stopPoll {
		time.Sleep(stopPoll)
		if !isRunningWithStart(proc, id, start) {
			return processStop{}, nil
		}
	}
	return processStop{}, ignoreProcessDone(process.Signal(syscall.SIGKILL))
}

func ignoreProcessDone(err error) error {
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}

// isRunningWithStart says whether the pid is a process that has not ended and has the start.
func isRunningWithStart(proc string, id, start int64) bool {
	file, err := os.Open(proc + "/" + strconv.FormatInt(id, 10) + "/stat")
	if err != nil {
		return false
	}
	defer file.Close()
	text, err := io.ReadAll(io.LimitReader(file, logparse.MaxLineBytes))
	stat, isStat := logparse.ParseProcessStat(string(text))
	return err == nil && isStat && !stat.HasEnded && stat.Start == start
}
