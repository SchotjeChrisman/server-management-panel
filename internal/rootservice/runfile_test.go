package rootservice

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"serverpanel/internal/rootapi"
)

const aliceRun = "20261212-030000"

func aliceRunFields() rootapi.CreateBackupFields {
	fields := aliceBackupFields()
	fields.Destination, fields.Run = rootapi.DestinationRun, aliceRun
	return fields
}

// newRunMachine is a backup machine with the folder of the server's backups, as the install
// step makes it, and the real copy.
func newRunMachine(t *testing.T) *homeMachine {
	t.Helper()
	machine := newBackupMachine(t)
	machine.system.startHome = func(Account) (*HomeCopy, error) { return startRealHomeCopy() }
	if err := os.MkdirAll(machine.server.fileRoot+serverBackupsFolder, 0o750); err != nil {
		t.Fatal(err)
	}
	return machine
}

func (machine *homeMachine) runFolder() string {
	return machine.server.fileRoot + runsFolder + "/" + aliceRun
}

// Rule: a backup for a run is sent by the copy as data lines and written by the root service to
// runs/<run>/<username>.tar.gz with mode 0640 and the group panel-backup, the run's folder made
// with that group; the size is what the root service wrote, and nothing is written into the home
// but the folder of backups.
func TestABackupForARunIsWrittenToTheRunsFolder(t *testing.T) {
	machine := newRunMachine(t)
	writeFile(t, machine.home(alice)+"/domains/"+aliceDomain+"/public_html/index.html", "<p>hello</p>\n")

	result, output, err := backUp(t, machine, aliceRunFields())
	if err != nil {
		t.Fatalf("the backup: %v; logged %s", err, machine.logged.String())
	}
	file := machine.runFolder() + "/" + alice + ".tar.gz"
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("the run's file: %v", err)
	}
	if result.File != alice+".tar.gz" || result.Size != info.Size() || result.Files != 1 {
		t.Errorf("the result is %+v, want %s.tar.gz with %d bytes and one file", result, alice, info.Size())
	}
	if info.Mode().Perm() != runFileMode {
		t.Errorf("the run's file has mode %v, want %v", info.Mode().Perm(), runFileMode)
	}
	for _, want := range []string{runsFolder + " " + backupUser, runsFolder + "/" + aliceRun + " " + backupUser} {
		if !slices.Contains(machine.system.groupsSet, machine.server.fileRoot+want) {
			t.Errorf("groups set %q, want %q", machine.system.groupsSet, want)
		}
	}
	if !slices.ContainsFunc(machine.system.groupsSet, func(set string) bool { return filepath.Dir(set) == machine.runFolder() }) {
		t.Errorf("groups set %q, want the file's", machine.system.groupsSet)
	}
	if !slices.Contains(output, `wrote `+runsFolder+`/`+aliceRun+`/"`+alice+`.tar.gz", `+strconv.FormatInt(result.Size, 10)+` bytes: 1 files, `+strconv.Itoa(result.Folders)+` folders, 0 links`) {
		t.Errorf("the output %q does not say what was written", output)
	}
	if names := archiveNames(t, file); len(names) == 0 || names[0] != "panel.json" {
		t.Errorf("the run's file holds %q", names)
	}
	if left, _ := filepath.Glob(machine.runFolder() + "/.*"); len(left) != 0 {
		t.Errorf("left %q", left)
	}
	if entries, _ := os.ReadDir(machine.home(alice) + "/backups"); len(entries) != 0 {
		t.Errorf("the home's folder of backups holds %v", entries)
	}
}

// Rule: the root service asks for the free space of the run's folder before the first byte, and
// below the floor the job ends with low_space and leaves nothing in the run.
func TestARunBelowTheFloorKeepsNothing(t *testing.T) {
	machine := newRunMachine(t)
	var asked []string
	machine.server.freeBlocks = func(path string) (uint64, uint64, error) {
		asked = append(asked, path)
		return 9, 100, nil
	}
	_, _, err := backUp(t, machine, aliceRunFields())
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) || refused.Reason != rootapi.CodeLowSpace {
		t.Fatalf("answered %v, want low_space", err)
	}
	if !slices.Contains(asked, machine.runFolder()) {
		t.Errorf("asked about %q, want the run's folder", asked)
	}
	if entries, _ := os.ReadDir(machine.runFolder()); len(entries) != 0 {
		t.Errorf("the run holds %v", entries)
	}
}

// Rule: a server without the folder of the server's backups answers unreachable and starts no
// copy.
func TestARunWithoutTheInstallStepIsUnreachable(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = func(Account) (*HomeCopy, error) {
		t.Error("the copy was started")
		return nil, errors.New("no copy")
	}
	_, _, err := backUp(t, machine, aliceRunFields())
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) || refused.Reason != rootapi.CodeUnreachable {
		t.Fatalf("answered %v, want unreachable", err)
	}
}

// Rule: a backup into the home takes no data line from the copy.
func TestABackupIntoTheHomeTakesNoDataLine(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = scriptedCopy(t, `{"data":"AAAA"}`+"\n", `{"ok":true,"result":{"file":"backup-Dec-12-2026-1.tar.gz"}}`+"\n")
	_, _, err := backUp(t, machine, aliceBackupFields())
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) || refused.Reason != rootapi.CodeFailed {
		t.Fatalf("answered %v, want failed", err)
	}
}

// Rule: remove_run removes a run's folder with its files, is fine when it is not there, and
// takes only the form of a run.
func TestRemoveRun(t *testing.T) {
	machine := newRunMachine(t)
	writeFile(t, machine.runFolder()+"/"+alice+".tar.gz", "backup")
	if _, err := machine.client.RemoveRun(context.Background(), rootapi.RunFields{Run: aliceRun}); err != nil {
		t.Fatal(err)
	}
	if isThere, _ := exists(machine.runFolder()); isThere {
		t.Error("the run is still there")
	}
	if _, err := machine.client.RemoveRun(context.Background(), rootapi.RunFields{Run: aliceRun}); err != nil {
		t.Errorf("a run that is gone: %v", err)
	}
	for _, run := range []string{"", "..", "../runs", "20261212-030000/..", "20261312-030000"} {
		_, err := machine.client.RemoveRun(context.Background(), rootapi.RunFields{Run: run})
		var refused *rootapi.RefusedError
		if !errors.As(err, &refused) || refused.Reason != rootapi.CodeInvalid {
			t.Errorf("%q: %v, want invalid", run, err)
		}
	}
	if isThere, _ := exists(machine.server.fileRoot + runsFolder); !isThere {
		t.Error("the folder of the runs went")
	}
}

func archiveNames(t *testing.T, path string) []string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	archive := tar.NewReader(unzipped)
	for {
		header, err := archive.Next()
		if err != nil {
			return names
		}
		names = append(names, header.Name)
	}
}
