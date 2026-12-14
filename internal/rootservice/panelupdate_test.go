package rootservice

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/releaserules"
	"serverpanel/internal/rootapi"
)

const (
	runningVersion = "0.10.0"
	runningBuilt   = 1765000000
	newVersion     = "0.11.0"
	updateEntry    = 42
)

// updateMachine is a root service on a temporary root with the update unit installed, a key of
// its own, and a stand-in systemctl whose update unit is inactive until a test says otherwise.
type updateMachine struct {
	server  *Server
	system  *fakeSystem
	logged  *lockedLog
	private ed25519.PrivateKey

	lock     sync.Mutex
	unitRuns bool
	// whileShowing runs when the unit's state is read, after it was read.
	whileShowing func()
	// answered is closed by a test once its client has read the answer.
	answered chan struct{}
	// startedAfterAnswer is whether the unit was started after the client read the answer.
	startedAfterAnswer bool
	unitStarts         int
}

func newUpdateMachine(t *testing.T) *updateMachine {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	machine := &updateMachine{private: private, logged: &lockedLog{}, answered: make(chan struct{})}
	machine.system = &fakeSystem{callerUid: webUid, answerCommand: machine.answerCommand}
	machine.server = NewServer(webUid, machine.system, log.New(machine.logged, "", 0))
	machine.server.requestTimeout = shortTimeout
	machine.server.fileRoot = newFileRoot(t)
	machine.server.updates = updateReach{
		own:       releaserules.Build{Version: runningVersion, Built: runningBuilt, Deploy: 1},
		key:       public,
		freeBytes: func(string) (uint64, error) { return 1 << 40, nil },
		bounds:    releaserules.ReleaseBounds,
	}
	for _, folder := range []string{updateFolder, fetchedFolder, programsFolder, panelStateFolder} {
		if err := os.MkdirAll(machine.path(folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, machine.path(updateUnitFile), "[Service]\n")
	return machine
}

func (machine *updateMachine) path(name string) string {
	return machine.server.fileRoot + name
}

func (machine *updateMachine) answerCommand(command Command) ([]byte, error) {
	arguments := strings.Join(command.Arguments, " ")
	switch arguments {
	case "show " + updateUnit + " --property=ActiveState":
		machine.lock.Lock()
		state := "inactive"
		if machine.unitRuns {
			state = "active"
		}
		whileShowing := machine.whileShowing
		machine.lock.Unlock()
		if whileShowing != nil {
			whileShowing()
		}
		return []byte("ActiveState=" + state + "\n"), nil
	case "start --no-block " + updateUnit:
		select {
		case <-machine.answered:
			machine.startedAfterAnswer = true
		case <-time.After(5 * time.Second):
		}
		machine.unitStarts++
		return nil, nil
	}
	return nil, errors.New("unexpected command " + arguments)
}

// release writes the three files of a release into panel-web's update folder.
func (machine *updateMachine) release(t *testing.T, version string, built int64, deploy int, entries []tarEntryOfRelease) {
	t.Helper()
	tarball := releaseTarball(t, version, entries)
	sum := sha256.Sum256(tarball)
	sums := releaserules.SumsText(sum[:], version, built, deploy)
	writeFile(t, machine.path(fetchedFolder+"/"+releaserules.TarballName(version)), string(tarball))
	writeFile(t, machine.path(fetchedFolder+"/"+releaserules.SumsName), string(sums))
	writeFile(t, machine.path(fetchedFolder+"/"+releaserules.SignatureName), string(ed25519.Sign(machine.private, sums)))
}

// tarEntryOfRelease is one entry of a release's tarball, its name under the top folder.
type tarEntryOfRelease struct {
	name    string
	content string
}

func programsOf(version string) []tarEntryOfRelease {
	return []tarEntryOfRelease{{"build/panel-web", "panel-web " + version}, {"build/panel-root", "panel-root " + version}, {"README.md", "read me"}}
}

func releaseTarball(t *testing.T, version string, entries []tarEntryOfRelease) []byte {
	t.Helper()
	var buffer bytes.Buffer
	zipped := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(zipped)
	top := releaserules.TopFolder(version)
	write := func(header *tar.Header, content string) {
		if err := archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	write(&tar.Header{Name: top + "/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	write(&tar.Header{Name: top + "/build/", Typeflag: tar.TypeDir, Mode: 0o755}, "")
	for _, entry := range entries {
		write(&tar.Header{Name: top + "/" + entry.name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(entry.content))}, entry.content)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// stage sends stage_panel_update over a connection the test holds, reads the answer and then
// says so to the stand-in systemctl.
func (machine *updateMachine) stage(t *testing.T, version string) rootapi.Answer {
	t.Helper()
	client, serverSide := connect(t)
	request, err := json.Marshal(rootapi.Request{Operation: rootapi.StagePanelUpdate, Fields: mustMarshal(t, rootapi.StagePanelUpdateFields{Version: version, Entry: updateEntry})})
	if err != nil {
		t.Fatal(err)
	}
	go client.Write(append(request, '\n'))
	handled := make(chan struct{})
	go func() {
		machine.server.handle(serverSide)
		close(handled)
	}()
	line, err := bufio.NewReader(client).ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	close(machine.answered)
	<-handled
	var answer rootapi.Answer
	if err := json.Unmarshal(line, &answer); err != nil {
		t.Fatal(err)
	}
	return answer
}

func (machine *updateMachine) result(t *testing.T) *rootapi.UpdateResult {
	t.Helper()
	result, err := readResult(machine.path(resultFile))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// checkNothingStaged fails the test when a refused stage left anything in staged or incoming, or
// started the unit.
func (machine *updateMachine) checkNothingStaged(t *testing.T) {
	t.Helper()
	for _, part := range []string{stagedPart, incomingPart} {
		names, err := os.ReadDir(machine.path(part))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if len(names) != 0 {
			t.Errorf("%s holds %d entries after a refusal", part, len(names))
		}
	}
	if machine.unitStarts != 0 {
		t.Error("the update unit was started")
	}
}

func TestStagePanelUpdateStagesARightRelease(t *testing.T) {
	machine := newUpdateMachine(t)
	machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
	answer := machine.stage(t, newVersion)
	if !answer.OK {
		t.Fatalf("refused: %+v", answer)
	}
	program, err := os.ReadFile(machine.path(stagedPart + "/" + releaserules.TopFolder(newVersion) + "/build/panel-web"))
	if err != nil || string(program) != "panel-web "+newVersion {
		t.Errorf("staged panel-web holds %q: %v", program, err)
	}
	result := machine.result(t)
	if result.State != rootapi.UpdateStaged || result.Entry != updateEntry || result.From != runningVersion || result.To != newVersion {
		t.Errorf("the result is %+v", result)
	}
	if machine.unitStarts != 1 || !machine.startedAfterAnswer {
		t.Errorf("the unit was started %d times, after the answer: %v", machine.unitStarts, machine.startedAfterAnswer)
	}
	if !strings.Contains(machine.logged.String(), `version "0.11.0"`) {
		t.Errorf("the log %q does not name the version", machine.logged.String())
	}
}

// Rule: what is installed is the copy the root service checked; panel-web cannot change it after.
func TestStagePanelUpdateInstallsTheCopyItChecked(t *testing.T) {
	machine := newUpdateMachine(t)
	machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
	if answer := machine.stage(t, newVersion); !answer.OK {
		t.Fatalf("refused: %+v", answer)
	}
	writeFile(t, machine.path(fetchedFolder+"/"+releaserules.TarballName(newVersion)), "swapped afterwards")
	copied, err := os.ReadFile(machine.path(incomingPart + "/" + releaserules.TarballName(newVersion)))
	if err != nil || string(copied) == "swapped afterwards" {
		t.Errorf("incoming holds the swapped file: %v", err)
	}
}

func TestStagePanelUpdateRefusals(t *testing.T) {
	cases := []struct {
		name    string
		prepare func(t *testing.T, machine *updateMachine)
		version string
		code    string
	}{
		{"a version that is none", nil, "0.11.1", rootapi.CodeInvalid},
		{"its own dev", func(t *testing.T, machine *updateMachine) {
			machine.server.updates.own.Version = releaserules.DevVersion
		}, newVersion, rootapi.CodeUnreachable},
		{"no release key", func(t *testing.T, machine *updateMachine) { machine.server.updates.key = nil }, newVersion, rootapi.CodeUnreachable},
		{"no unit file", func(t *testing.T, machine *updateMachine) { os.Remove(machine.path(updateUnitFile)) }, newVersion, rootapi.CodeUnreachable},
		{"the unit runs", func(t *testing.T, machine *updateMachine) { machine.unitRuns = true }, newVersion, rootapi.CodeBusy},
		{"a staged result of a moment ago", func(t *testing.T, machine *updateMachine) {
			writeUpdateFile(machine.path(resultFile), rootapi.UpdateResult{State: rootapi.UpdateStaged, Entry: 1, From: runningVersion, To: newVersion, Started: time.Now().Unix()})
		}, newVersion, rootapi.CodeBusy},
		{"too little room", func(t *testing.T, machine *updateMachine) {
			machine.server.updates.freeBytes = func(string) (uint64, error) { return 10, nil }
		}, newVersion, rootapi.CodeTooMany},
		{"its own version", func(t *testing.T, machine *updateMachine) {
			machine.release(t, runningVersion, runningBuilt+1, 1, programsOf(runningVersion))
		}, runningVersion, rootapi.CodeInvalid},
		{"an older numbered version", func(t *testing.T, machine *updateMachine) {
			machine.release(t, "0.9.0", runningBuilt+1, 1, programsOf("0.9.0"))
		}, "0.9.0", rootapi.CodeInvalid},
		{"built a second before its own build", func(t *testing.T, machine *updateMachine) {
			machine.release(t, newVersion, runningBuilt-1, 1, programsOf(newVersion))
		}, newVersion, rootapi.CodeInvalid},
		{"an older rolling build", func(t *testing.T, machine *updateMachine) {
			machine.release(t, "rolling-20261201000000-aaaaaaa", runningBuilt-1, 1, programsOf("rolling-20261201000000-aaaaaaa"))
		}, "rolling-20261201000000-aaaaaaa", rootapi.CodeInvalid},
		{"a deploy number above its own", func(t *testing.T, machine *updateMachine) {
			machine.release(t, newVersion, runningBuilt+1, 2, programsOf(newVersion))
		}, newVersion, rootapi.CodeInvalid},
		{"another key", func(t *testing.T, machine *updateMachine) {
			machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
			other, _, _ := ed25519.GenerateKey(rand.Reader)
			machine.server.updates.key = other
		}, newVersion, rootapi.CodeInvalid},
		{"a tarball with one byte changed", func(t *testing.T, machine *updateMachine) {
			machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
			path := machine.path(fetchedFolder + "/" + releaserules.TarballName(newVersion))
			content, _ := os.ReadFile(path)
			content[len(content)-1] ^= 1
			os.WriteFile(path, content, 0o600)
		}, newVersion, rootapi.CodeInvalid},
		{"no panel-root", func(t *testing.T, machine *updateMachine) {
			machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion)[:1])
		}, newVersion, rootapi.CodeInvalid},
		{"../x in the tarball", func(t *testing.T, machine *updateMachine) {
			machine.release(t, newVersion, runningBuilt+1, 1, append(programsOf(newVersion), tarEntryOfRelease{"../../x", "x"}))
		}, newVersion, rootapi.CodeInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			machine := newUpdateMachine(t)
			machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
			if c.prepare != nil {
				c.prepare(t, machine)
			}
			answer := machine.stage(t, c.version)
			if answer.OK || answer.Error != c.code {
				t.Fatalf("answered %+v, want %s", answer, c.code)
			}
			machine.checkNothingStaged(t)
		})
	}
}

// Rule: no file in panel-web's update folder can make the root service wait or follow a link, and
// the next operation is served at once.
func TestStagePanelUpdateRefusesALinkAFolderAndAFIFO(t *testing.T) {
	swaps := map[string]func(path string) error{
		"a link":   func(path string) error { return os.Symlink("/etc/shadow", path) },
		"a folder": func(path string) error { return os.Mkdir(path, 0o700) },
		"a FIFO":   func(path string) error { return syscall.Mkfifo(path, 0o600) },
	}
	for name, swap := range swaps {
		t.Run(name, func(t *testing.T) {
			machine := newUpdateMachine(t)
			machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
			tarball := machine.path(fetchedFolder + "/" + releaserules.TarballName(newVersion))
			os.Remove(tarball)
			if err := swap(tarball); err != nil {
				t.Fatal(err)
			}
			finished := make(chan rootapi.Answer)
			go func() { finished <- machine.stage(t, newVersion) }()
			select {
			case answer := <-finished:
				if answer.OK || answer.Error != rootapi.CodeInvalid {
					t.Errorf("answered %+v, want invalid", answer)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the stage waits on the file")
			}
			machine.checkNothingStaged(t)
			job := machine.server.newJob()
			if _, err := job.readPanelUpdate(rootapi.ReadPanelUpdateFields{Version: runningVersion}); err != nil {
				t.Errorf("the next operation: %v", err)
			}
		})
	}
}

// Rule: after not_put_back nothing is staged until the result file is removed by hand.
func TestStagePanelUpdateWaitsForTheResultOfNotPutBackToBeRemoved(t *testing.T) {
	machine := newUpdateMachine(t)
	machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
	writeUpdateFile(machine.path(resultFile), rootapi.UpdateResult{State: rootapi.UpdateNotPutBack, Entry: 1, From: runningVersion, To: newVersion, Started: 1, Ended: 2})
	answer := machine.stage(t, newVersion)
	if answer.Error != rootapi.CodeBusy || !slices.Contains(answer.Output, notPutBackSentence) {
		t.Fatalf("answered %+v", answer)
	}
	os.Remove(machine.path(resultFile))
	machine.answered = make(chan struct{})
	if answer := machine.stage(t, newVersion); !answer.OK {
		t.Errorf("after the removal: %+v", answer)
	}
}

// Rule: a result that says running while the unit does not run was cut off; the stage goes on.
func TestStagePanelUpdateTakesAStaleRunningResultAsCutOff(t *testing.T) {
	machine := newUpdateMachine(t)
	machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
	writeUpdateFile(machine.path(resultFile), rootapi.UpdateResult{State: rootapi.UpdateRunning, Entry: 7, From: runningVersion, To: newVersion, Started: 1})
	job := machine.server.newJob()
	current, err := job.freshUpdate()
	if err != nil || current.Result.State != rootapi.UpdateFailed || current.Result.Reason != rootapi.UpdateReasonCutOff {
		t.Fatalf("read %+v, %v", current.Result, err)
	}
	if answer := machine.stage(t, newVersion); !answer.OK {
		t.Errorf("the stage after a cut-off update: %+v", answer)
	}
}

func TestReadPanelUpdateTakesAStagedResultAsNotStartedAfterAMinute(t *testing.T) {
	machine := newUpdateMachine(t)
	writeUpdateFile(machine.path(resultFile), rootapi.UpdateResult{State: rootapi.UpdateStaged, Entry: 7, From: runningVersion, To: newVersion, Started: time.Now().Add(-61 * time.Second).Unix()})
	current, err := machine.server.newJob().freshUpdate()
	if err != nil || current.Result.State != rootapi.UpdateFailed || current.Result.Reason != reasonUnitNotStart {
		t.Fatalf("read %+v, %v", current.Result, err)
	}
}

// Rule: a unit that ends and writes done between the two reads leaves a done result.
func TestReadPanelUpdateKeepsADoneResultWrittenBetweenItsReads(t *testing.T) {
	machine := newUpdateMachine(t)
	writeUpdateFile(machine.path(resultFile), rootapi.UpdateResult{State: rootapi.UpdateRunning, Entry: 7, From: runningVersion, To: newVersion, Started: 1})
	machine.unitRuns = true
	machine.whileShowing = func() {
		machine.unitRuns = false
		writeUpdateFile(machine.path(resultFile), rootapi.UpdateResult{State: rootapi.UpdateDone, Entry: 7, From: runningVersion, To: newVersion, Started: 1, Ended: 2})
	}
	result, err := machine.server.newJob().readPanelUpdate(rootapi.ReadPanelUpdateFields{Version: newVersion})
	if err != nil {
		t.Fatal(err)
	}
	var current rootapi.PanelUpdate
	if err := json.Unmarshal(result, &current); err != nil {
		t.Fatal(err)
	}
	if current.Result.State != rootapi.UpdateDone || !current.UnitRuns {
		t.Errorf("read %+v (unit runs %v)", current.Result, current.UnitRuns)
	}
	alive, _, err := readUpdateFile[proofOfLife](machine.path(aliveFile))
	if err != nil || alive.Version != newVersion {
		t.Errorf("the proof of life is %+v: %v", alive, err)
	}
}

// Rule: with the answer's write failing, no unit is started, staged is empty and the result says
// the panel did not receive the answer.
func TestStagePanelUpdateWhoseAnswerIsNotWrittenTakesTheReleaseBack(t *testing.T) {
	machine := newUpdateMachine(t)
	machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
	client, serverSide := connect(t)
	request, _ := json.Marshal(rootapi.Request{Operation: rootapi.StagePanelUpdate, Fields: mustMarshal(t, rootapi.StagePanelUpdateFields{Version: newVersion, Entry: updateEntry})})
	if _, err := client.Write(append(request, '\n')); err != nil {
		t.Fatal(err)
	}
	client.Close()
	machine.server.handle(serverSide)
	if machine.unitStarts != 0 {
		t.Error("the unit was started")
	}
	if names, _ := os.ReadDir(machine.path(stagedPart)); len(names) != 0 {
		t.Errorf("staged holds %d entries", len(names))
	}
	if result := machine.result(t); result.State != rootapi.UpdateFailed || result.Reason != reasonNotAnswered {
		t.Errorf("the result is %+v", result)
	}
}

func TestAUnitThatDoesNotStartFailsTheResult(t *testing.T) {
	machine := newUpdateMachine(t)
	machine.release(t, newVersion, runningBuilt+1, 1, programsOf(newVersion))
	answerCommand := machine.system.answerCommand
	machine.system.answerCommand = func(command Command) ([]byte, error) {
		if slices.Contains(command.Arguments, "--no-block") {
			return nil, errors.New("Job failed")
		}
		return answerCommand(command)
	}
	if answer := machine.stage(t, newVersion); !answer.OK {
		t.Fatalf("refused: %+v", answer)
	}
	if result := machine.result(t); result.State != rootapi.UpdateFailed || result.Reason != reasonUnitNotStart {
		t.Errorf("the result is %+v", result)
	}
}

// Rule: from uid 0 the root service takes read_root_version alone; any other uid is refused before
// its request is read.
func TestRootIsTakenForReadRootVersionAlone(t *testing.T) {
	root := &fakeSystem{callerUid: rootUid}
	server, logged := newTestServer(t, root)
	line := answerLine(t, server, write(`{"operation":"read_root_version","fields":{}}`+"\n"))
	if !strings.HasPrefix(line, `{"ok":true`) {
		t.Errorf("read_root_version from root: %q", line)
	}
	if line := answerLine(t, server, write(createAlice+"\n")); line != notAllowedLine {
		t.Errorf("create_user from root: %q", line)
	}
	if len(root.commandsRun()) != 0 {
		t.Errorf("ran %q", root.commandsRun())
	}
	if !strings.Contains(logged.String(), `refused "create_user" from uid 0`) {
		t.Errorf("logged %q", logged.String())
	}
	other, _ := newTestServer(t, &fakeSystem{callerUid: webUid + 2})
	other.requestTimeout = time.Hour
	if line := answerLine(t, other, write("")); line != notAllowedLine {
		t.Errorf("a third uid: %q", line)
	}
}
