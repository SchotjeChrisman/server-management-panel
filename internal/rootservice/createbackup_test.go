package rootservice

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

const shortLongJobSilence = 600 * time.Millisecond

// newBackupMachine is a home machine with the folder of the key file and alice's domain.
func newBackupMachine(t *testing.T) *homeMachine {
	t.Helper()
	machine := newHomeMachine(t)
	machine.server.longJobSilence = shortLongJobSilence
	if err := os.MkdirAll(machine.server.fileRoot+"/etc/server-panel", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, machine.server.fileRoot+recordFile(alice, aliceDomain), "")
	return machine
}

func aliceBackupFields() rootapi.CreateBackupFields {
	return rootapi.CreateBackupFields{Username: alice, Destination: rootapi.DestinationHome, Parts: []string{backupfile.PartDomainsDirectory, backupfile.PartFTPAccounts}, Domains: []string{aliceDomain}}
}

func aliceManifest(t *testing.T) []byte {
	t.Helper()
	return mustMarshal(t, backupfile.Manifest{Version: backupfile.ManifestVersion, Username: alice, Parts: aliceBackupFields().Parts, Domains: []string{aliceDomain}})
}

// backUp runs a whole backup through the client as panel-web does.
func backUp(t *testing.T, machine *homeMachine, fields rootapi.CreateBackupFields) (rootapi.BackupResult, []string, error) {
	t.Helper()
	ctx := context.Background()
	job, err := machine.client.StartCreateBackup(ctx, fields)
	if err != nil {
		return rootapi.BackupResult{}, nil, err
	}
	return job.FinishBackup(ctx, aliceManifest(t), func(rootapi.BackupProgress) error { return nil })
}

// A backup with the real copy: a gzip tar in backups under the day's first name, mode 0600 in a
// folder of mode 0700, panel.json first, then the home's domains and the sealed part with the
// account's FTP hashes; the key file is made on the way. No temporary file is left.
func TestABackupIsWrittenByTheRealCopy(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = func(Account) (*HomeCopy, error) { return startRealHomeCopy() }
	home := machine.home(alice)
	writeFile(t, home+"/domains/"+aliceDomain+"/public_html/index.html", "<p>hello</p>\n")
	writeFile(t, machine.server.fileRoot+ftpAccountFile, aliceMainLine+aliceAnnaLine)

	result, output, err := backUp(t, machine, aliceBackupFields())
	if err != nil {
		t.Fatalf("the backup: %v; logged %s", err, machine.logged.String())
	}
	if want := "backup-" + time.Now().Format("Jan-2-2006") + "-1.tar.gz"; result.File != want || result.Files != 1 {
		t.Errorf("the result is %+v, want one file in %s", result, want)
	}
	if !slices.ContainsFunc(output, func(line string) bool { return strings.HasPrefix(line, "wrote backups/") }) {
		t.Errorf("the output %q does not say what was written", output)
	}
	folder, err := os.Stat(home + "/backups")
	if err != nil || folder.Mode().Perm() != 0o700 {
		t.Fatalf("the folder of backups: %v, %v", folder, err)
	}
	file, err := os.Open(home + "/backups/" + result.File)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if info, _ := file.Stat(); info.Mode().Perm() != 0o600 || info.Size() != result.Size {
		t.Errorf("the backup is %v, want mode 0600 and %d bytes", info, result.Size)
	}
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	var sealed []byte
	archive := tar.NewReader(unzipped)
	for {
		header, err := archive.Next()
		if err != nil {
			break
		}
		names = append(names, header.Name)
		if header.Name == "secrets.sealed" {
			sealed, _ = io.ReadAll(archive)
		}
	}
	if names[0] != "panel.json" || !slices.Contains(names, "domains/"+aliceDomain+"/public_html/index.html") || names[len(names)-1] != "secrets.sealed" {
		t.Errorf("the archive holds %q", names)
	}
	key, err := os.ReadFile(machine.server.fileRoot + backupKeyFile)
	if err != nil {
		t.Fatalf("the key file was not made: %v", err)
	}
	secrets, err := openSealed(key, alice, sealed)
	if err != nil || secrets.FTP["anna@example.org"] != ftpHash || secrets.FTP[alice] != ftpHash {
		t.Errorf("the sealed part holds %+v, %v; want the FTP hashes of alice", secrets, err)
	}
	if left := temporaryFilesIn(t, home+"/backups"); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

// longJobCopy is a stand-in copy that reads the task, then sends these lines, one every gap.
func longJobCopy(t *testing.T, gap string, lines ...string) func(Account) (*HomeCopy, error) {
	t.Helper()
	var script strings.Builder
	script.WriteString("read task; ")
	for _, line := range lines {
		fmt.Fprintf(&script, "sleep %s; printf '%%s\\n' '%s'; ", gap, line)
	}
	script.WriteString("cat >/dev/null")
	return standIn(script.String())
}

const progressLine = `{"progress":{"entries":5,"bytes":100}}`

// Rule: the copy's timer lines keep a long job alive past the silence, each passed on to
// panel-web; a copy that sends nothing for the silence is ended with stopped.
func TestTheSilenceEndsALongJobAndProgressKeepsItAlive(t *testing.T) {
	machine := newBackupMachine(t)
	answer := `{"ok":true,"result":{"file":"backup-Dec-12-2026-1.tar.gz","size":10}}`
	machine.system.startHome = longJobCopy(t, "0.3", progressLine, progressLine, progressLine, progressLine, answer)
	ctx := context.Background()
	job, err := machine.client.StartCreateBackup(ctx, aliceBackupFields())
	if err != nil {
		t.Fatal(err)
	}
	var seen int
	result, _, err := job.FinishBackup(ctx, aliceManifest(t), func(progress rootapi.BackupProgress) error {
		if progress.Entries == 5 && progress.Bytes == 100 {
			seen++
		}
		return nil
	})
	if err != nil || result.File != "backup-Dec-12-2026-1.tar.gz" || seen != 4 {
		t.Errorf("a copy with progress every 0.3 s for 1.5 s: %+v, %d progress lines, %v", result, seen, err)
	}

	machine.system.startHome = standIn("read task; cat >/dev/null")
	started := time.Now()
	_, _, err = backUp(t, machine, aliceBackupFields())
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) || refused.Reason != rootapi.CodeStopped || time.Since(started) < shortLongJobSilence {
		t.Errorf("a silent copy answered %v after %s, want stopped after the silence", err, time.Since(started))
	}
}

// Rule: the root service takes nothing on trust from the copy's long job: progress of a database
// it was not given, a result that is no backup name, a tally with more names than its count.
func TestALongJobTakesNothingOnTrustFromTheCopy(t *testing.T) {
	for _, line := range []string{
		`{"progress":{"entries":1,"bytes":1,"database":"alice_other"}}`,
		`{"progress":{"entries":-1,"bytes":1}}`,
		`{"ok":true,"result":{"file":"../evil.tar.gz"}}`,
		`{"ok":true,"result":{"file":"backup-Dec-12-2026-1.tar.gz","bad_names":{"count":0,"names":["x"]}}}`,
		`{"ok":true,"result":{"file":"backup-Dec-12-2026-1.tar.gz","not_dumped":[{"database":"alice_shop","reason":"x"}]}}`,
		`{"ok":true,"output":["root says"],"result":{"file":"backup-Dec-12-2026-1.tar.gz"}}`,
	} {
		machine := newBackupMachine(t)
		machine.system.startHome = longJobCopy(t, "0", line)
		_, _, err := backUp(t, machine, aliceBackupFields())
		var refused *rootapi.RefusedError
		if !errors.As(err, &refused) || refused.Reason != rootapi.CodeFailed {
			t.Errorf("the copy's %s: %v, want failed", line, err)
		}
	}
}

// Rule: one long job per account; another account's runs beside it.
func TestOneLongJobPerAccountAtTheRootService(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = standIn("read task; sleep 0.2; printf '%s\\n' '" + progressLine + "'; cat >/dev/null")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, err := machine.client.StartCreateBackup(ctx, aliceBackupFields())
	if err != nil {
		t.Fatal(err)
	}
	firstEnded := make(chan error, 1)
	go func() {
		_, _, err := first.FinishBackup(ctx, aliceManifest(t), func(rootapi.BackupProgress) error { return errors.New("enough") })
		firstEnded <- err
	}()
	_, err = machine.client.StartCreateBackup(context.Background(), aliceBackupFields())
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) || refused.Reason != rootapi.CodeBusy {
		t.Errorf("a second backup of alice answered %v, want busy", err)
	}
	<-firstEnded
	waitFor(t, "the first job to end", func() bool {
		machine.server.longJobRoom.lock.Lock()
		defer machine.server.longJobRoom.lock.Unlock()
		return machine.server.longJobRoom.total == 0
	})
}

// Rule: a key file that is gone while its mark is there ends the job before anything is written.
func TestABackupWithoutItsKeyFileIsRefused(t *testing.T) {
	machine := newBackupMachine(t)
	writeFile(t, machine.server.fileRoot+backupKeyMark, "")
	machine.system.startHome = func(Account) (*HomeCopy, error) {
		t.Error("the copy was started without a key")
		return nil, errors.New("no copy")
	}
	_, _, err := backUp(t, machine, aliceBackupFields())
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) || refused.Reason != rootapi.CodeKeyGone {
		t.Errorf("answered %v, want key_gone", err)
	}
}

// Rule: create_backup checks each field before it starts anything.
func TestCreateBackupRefusesFieldsThatBreakARule(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = func(Account) (*HomeCopy, error) {
		t.Error("the copy was started for a refused request")
		return nil, errors.New("no copy")
	}
	change := func(edit func(fields *rootapi.CreateBackupFields)) rootapi.CreateBackupFields {
		fields := aliceBackupFields()
		edit(&fields)
		return fields
	}
	for about, fields := range map[string]rootapi.CreateBackupFields{
		"no panel account":             change(func(fields *rootapi.CreateBackupFields) { fields.Username = "root" }),
		"no part":                      change(func(fields *rootapi.CreateBackupFields) { fields.Parts = nil }),
		"a part that is none":          change(func(fields *rootapi.CreateBackupFields) { fields.Parts = []string{"passwords"} }),
		"a part twice":                 change(func(fields *rootapi.CreateBackupFields) { fields.Parts = []string{"forwarders", "forwarders"} }),
		"a domain that is not alice's": change(func(fields *rootapi.CreateBackupFields) { fields.Domains = []string{"example.net"} }),
		"a domain twice":               change(func(fields *rootapi.CreateBackupFields) { fields.Domains = []string{aliceDomain, aliceDomain} }),
		"a pasted domain not given":    change(func(fields *rootapi.CreateBackupFields) { fields.Pasted = []string{"example.net"} }),
		"databases without the part": change(func(fields *rootapi.CreateBackupFields) {
			fields.Databases = []rootapi.BackupDatabase{{Name: alice + "_shop", User: alice + "_shop"}}
		}),
		"another account's database": change(func(fields *rootapi.CreateBackupFields) {
			fields.Parts = []string{backupfile.PartDatabases}
			fields.Databases = []rootapi.BackupDatabase{{Name: "bob_shop", User: alice + "_shop"}}
		}),
		"a database twice": change(func(fields *rootapi.CreateBackupFields) {
			fields.Parts = []string{backupfile.PartDatabases}
			fields.Databases = []rootapi.BackupDatabase{{Name: alice + "_shop", User: alice + "_shop"}, {Name: alice + "_shop", User: alice + "_a"}}
		}),
		"max_home_bytes below 0":  change(func(fields *rootapi.CreateBackupFields) { fields.MaxHomeBytes = -1 }),
		"max_home_bytes too high": change(func(fields *rootapi.CreateBackupFields) { fields.MaxHomeBytes = rootapi.MaxHomeBytes + 1 }),
		"no destination":          change(func(fields *rootapi.CreateBackupFields) { fields.Destination = "" }),
		"another destination":     change(func(fields *rootapi.CreateBackupFields) { fields.Destination = "storage" }),
		"a run into the home":     change(func(fields *rootapi.CreateBackupFields) { fields.Run = "20261212-030000" }),
		"a run without a name": change(func(fields *rootapi.CreateBackupFields) {
			fields.Destination = rootapi.DestinationRun
		}),
		"a run of another form": change(func(fields *rootapi.CreateBackupFields) {
			fields.Destination, fields.Run = rootapi.DestinationRun, "../20261212-030000"
		}),
	} {
		_, err := machine.client.StartCreateBackup(context.Background(), fields)
		var refused *rootapi.RefusedError
		if !errors.As(err, &refused) {
			t.Errorf("%s: %v, want a refusal", about, err)
		}
	}
	if isThere, _ := exists(machine.server.fileRoot + backupKeyFile); isThere {
		t.Error("a refused request made the key file")
	}
}

// Rule: on a server without MariaDB every database of the request is left out with its reason,
// and the copy is not given it.
func TestDatabasesWithoutMariaDBAreLeftOut(t *testing.T) {
	machine := newBackupMachine(t)
	taskFile := t.TempDir() + "/task"
	answer := `{"ok":true,"result":{"file":"backup-Dec-12-2026-1.tar.gz"}}`
	machine.system.startHome = standIn("read task; printf '%s' \"$task\" > " + taskFile + "; printf '%s\\n' '" + answer + "'; cat >/dev/null")
	fields := rootapi.CreateBackupFields{Username: alice, Destination: rootapi.DestinationHome, Parts: []string{backupfile.PartDatabases}, Databases: []rootapi.BackupDatabase{{Name: alice + "_shop", User: alice + "_shop"}}}
	result, _, err := backUp(t, machine, fields)
	if err != nil {
		t.Fatal(err)
	}
	if want := []rootapi.NotDumped{{Database: alice + "_shop", Reason: "The database server is not installed."}}; !slices.Equal(result.NotDumped, want) {
		t.Errorf("not dumped %+v, want %+v", result.NotDumped, want)
	}
	if task := readFile(t, taskFile); !strings.Contains(task, `"databases":[]`) {
		t.Errorf("the copy got %s, want no database", task)
	}
}

// Rule: a copy that stays after its input closed is killed with what it started, by process
// group, so a dump it ran ends with it.
func TestAKilledCopyTakesWhatItStartedWithIt(t *testing.T) {
	machine := newBackupMachine(t)
	pidFile := t.TempDir() + "/child"
	machine.system.startHome = standIn("read task; sleep 30 & echo $! > " + pidFile + "; trap '' HUP; exec sleep 30")
	_, _, err := backUp(t, machine, aliceBackupFields())
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) || refused.Reason != rootapi.CodeStopped {
		t.Fatalf("answered %v, want stopped", err)
	}
	child := strings.TrimSpace(readFile(t, pidFile))
	waitFor(t, "the copy's child to be killed", func() bool {
		stat, err := os.ReadFile("/proc/" + child + "/stat")
		// A killed child of nobody's waits as a zombie until init takes it.
		return err != nil || strings.Contains(string(stat), ") Z ")
	})
}
