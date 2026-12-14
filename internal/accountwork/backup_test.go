package accountwork

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json/v2"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

var backupDay = time.Date(2026, 12, 12, 9, 0, 0, 0, time.Local)

const testManifest = `{"version":1,"username":"alice"}`

// backupInput is what the root service sends after the task: the manifest and an empty sealed
// part, each ended.
func backupInput(sealed ...rootapi.Line) []any {
	return slices.Concat([]any{piece(testManifest), rootapi.Line{End: true}}, toAny(sealed), []any{rootapi.Line{End: true}})
}

func toAny(lines []rootapi.Line) []any {
	all := make([]any, len(lines))
	for index, line := range lines {
		all[index] = line
	}
	return all
}

// runBackup runs one backup in the copy with these stand-ins for the machine: the disk has half
// its blocks free unless free says otherwise.
func runBackup(t *testing.T, home string, fields rootapi.CreateBackupFields, every time.Duration, adjust func(work *backupWork)) []rootapi.Line {
	t.Helper()
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	input, feed := io.Pipe()
	var output bytes.Buffer
	work := &backupWork{
		home: root, fields: fields, lines: &sharedLines{lines: rootapi.NewLines(input, &output)},
		freeBlocks: func(*os.File) (uint64, uint64, error) { return 50, 100, nil },
		dumpCommand: func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			return exec.CommandContext(ctx, "/bin/true")
		},
		now: func() time.Time { return backupDay },
	}
	if adjust != nil {
		adjust(work)
	}
	go func() {
		lines := rootapi.NewLines(nil, feed)
		for _, line := range backupInput() {
			if lines.Write(line) != nil {
				return
			}
		}
	}()
	work.run(input, every)
	feed.Close()
	return answered(t, &output)
}

func backupResultOf(t *testing.T, lines []rootapi.Line) rootapi.BackupResult {
	t.Helper()
	var result rootapi.BackupResult
	if err := json.Unmarshal(mustBeDone(t, lines).Result, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// entriesOf names the entries of a backup in the home's folder of backups, with each content.
func entriesOf(t *testing.T, file string) map[string]string {
	t.Helper()
	opened, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	unzipped, err := gzip.NewReader(opened)
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]string{}
	archive := tar.NewReader(unzipped)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			return entries
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		entries[header.Name] = string(content)
	}
}

// A backup through the copy's own entry point: the folder of backups made with mode 0700, the
// file with 0600 under the day's first free name, the domains without their mail, and no
// temporary file left. A second backup of the day takes the next number.
func TestABackupOfTheHome(t *testing.T) {
	home := newHome(t)
	put(t, home+"/domains/example.org/public_html/index.html", "<p>hi</p>")
	put(t, home+"/domains/example.org/mail/anna/new/1", "mail")
	fields := rootapi.CreateBackupFields{Username: "alice", Parts: []string{backupfile.PartDomainsDirectory}}

	result := backupResultOf(t, run(t, home, rootapi.CreateBackup, fields, backupInput()...))
	today := backuprules.BackupName(time.Now(), 1)
	if result.File != today || result.Files != 1 {
		t.Errorf("the result is %+v, want one file in %s", result, today)
	}
	if mode := modeOf(t, home+"/backups").Perm(); mode != backuprules.FolderMode {
		t.Errorf("the folder of backups has mode %o", mode)
	}
	if mode := modeOf(t, home+"/backups/"+today).Perm(); mode != backuprules.FileMode {
		t.Errorf("the backup has mode %o", mode)
	}
	entries := entriesOf(t, home+"/backups/"+today)
	if entries["panel.json"] != testManifest || entries["domains/example.org/public_html/index.html"] != "<p>hi</p>" {
		t.Errorf("the backup holds %q", entries)
	}
	if _, isThere := entries["domains/example.org/mail/anna/new/1"]; isThere {
		t.Error("the mail is in a backup without the POP accounts")
	}
	second := backupResultOf(t, run(t, home, rootapi.CreateBackup, fields, backupInput()...))
	if second.File != backuprules.BackupName(time.Now(), 2) {
		t.Errorf("the second backup of the day is %s", second.File)
	}
	if left := temporaryFilesIn(t, home+"/backups"); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

// Rule: a day whose 99 names are taken answers exists, and leaves no temporary file.
func TestTheHundredthBackupOfADayIsRefused(t *testing.T) {
	home := newHome(t)
	for number := 1; number <= backuprules.MaxBackupsOfADay; number++ {
		put(t, filepath.Join(home, "backups", backuprules.BackupName(backupDay, number)), "")
	}
	lines := runBackup(t, home, rootapi.CreateBackupFields{Username: "alice", Parts: []string{backupfile.PartFTPSettings}}, time.Hour, nil)
	mustBeRefused(t, lines, rootapi.CodeExists)
	if left := temporaryFilesIn(t, home+"/backups"); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

// Rule: below the free-space floor nothing is kept: before the first byte, and for a dump.
func TestTheFloorEndsABackup(t *testing.T) {
	home := newHome(t)
	put(t, home+"/domains/example.org/public_html/index.html", "<p>hi</p>")
	belowFloor := func(work *backupWork) {
		work.freeBlocks = func(*os.File) (uint64, uint64, error) { return 9, 100, nil }
	}
	lines := runBackup(t, home, rootapi.CreateBackupFields{Username: "alice", Parts: []string{backupfile.PartDomainsDirectory}}, time.Hour, belowFloor)
	mustBeRefused(t, lines, rootapi.CodeLowSpace)
	if entries, _ := os.ReadDir(home + "/backups"); len(entries) != 0 {
		t.Errorf("the folder of backups holds %v", entries)
	}

	calls := 0
	floorAtTheDump := func(work *backupWork) {
		work.freeBlocks = func(*os.File) (uint64, uint64, error) {
			calls++
			// The archive's own first check passes; the dump's file is the second.
			if calls > 1 {
				return 9, 100, nil
			}
			return 50, 100, nil
		}
		work.dumpCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			return exec.CommandContext(ctx, "/bin/sh", "-c", "echo 'CREATE TABLE t (a int);'")
		}
	}
	fields := rootapi.CreateBackupFields{Username: "alice", Parts: []string{backupfile.PartDatabases}, Databases: []rootapi.BackupDatabase{{Name: "alice_shop", User: "alice_shop"}}}
	mustBeRefused(t, runBackup(t, home, fields, time.Hour, floorAtTheDump), rootapi.CodeLowSpace)
	if entries, _ := os.ReadDir(home + "/backups"); len(entries) != 0 {
		t.Errorf("the folder of backups holds %v", entries)
	}
}

// Rule: a home at max_home_bytes or more is refused before anything is written, and one that
// cannot be measured too; 0 measures nothing.
func TestTheThresholdIsMeasuredFirst(t *testing.T) {
	home := newHome(t)
	put(t, home+"/site/big", string(make([]byte, 100)))
	fields := rootapi.CreateBackupFields{Username: "alice", Parts: []string{backupfile.PartFTPSettings}, MaxHomeBytes: 100}
	mustBeRefused(t, runBackup(t, home, fields, time.Hour, nil), rootapi.CodeOverThreshold)
	if isThere(home + "/backups") {
		t.Error("a home over the threshold got a folder of backups")
	}
	fields.MaxHomeBytes = 101
	mustBeDone(t, runBackup(t, home, fields, time.Hour, nil))

	if err := os.Mkdir(home+"/closed", 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(home+"/closed", 0o700) })
	fields.MaxHomeBytes = 1 << 30
	mustBeRefused(t, runBackup(t, home, fields, time.Hour, nil), rootapi.CodeUnmeasured)
}

// A dump goes in as databases/<name>.sql.gz; one that fails is named with its last line and the
// backup is whole. The timer's progress lines name the database being dumped.
func TestTheDumpsOfABackup(t *testing.T) {
	home := newHome(t)
	dumps := func(work *backupWork) {
		work.dumpCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			if database.Name == "alice_shop" {
				return exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 0.2; echo 'CREATE TABLE t (a int);'")
			}
			return exec.CommandContext(ctx, "/bin/sh", "-c", "echo first >&2; echo 'mariadb-dump: Got error: 1045' >&2; exit 2")
		}
	}
	fields := rootapi.CreateBackupFields{Username: "alice", Parts: []string{backupfile.PartDatabases}, Databases: []rootapi.BackupDatabase{
		{Name: "alice_shop", User: "alice_shop"}, {Name: "alice_blog", User: "alice_blog"},
	}}
	lines := runBackup(t, home, fields, 20*time.Millisecond, dumps)
	result := backupResultOf(t, lines)
	if want := []rootapi.NotDumped{{Database: "alice_blog", Reason: "mariadb-dump: Got error: 1045"}}; !slices.Equal(result.NotDumped, want) {
		t.Errorf("not dumped %+v, want %+v", result.NotDumped, want)
	}
	entries := entriesOf(t, home+"/backups/"+result.File)
	dump, isThere := entries["databases/alice_shop.sql.gz"]
	if !isThere {
		t.Fatalf("the backup holds %q", slices.Sorted(maps.Keys(entries)))
	}
	unzipped, err := gzip.NewReader(bytes.NewReader([]byte(dump)))
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := io.ReadAll(unzipped); string(text) != "CREATE TABLE t (a int);\n" {
		t.Errorf("the dump holds %q", text)
	}
	if !slices.ContainsFunc(lines, func(line rootapi.Line) bool { return line.Progress != nil && line.Progress.Database == "alice_shop" }) {
		t.Errorf("no progress line names the dump: %+v", lines)
	}
	if left := temporaryFilesIn(t, home+"/backups"); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}
