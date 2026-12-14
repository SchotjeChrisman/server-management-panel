package accountwork

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json/v2"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

const shopDump = "CREATE TABLE t (a int);\n"

// runDatabaseJob runs one export or import in the copy with stand-ins for the machine: the disk
// has half its blocks free, the dump prints shopDump and the client writes what it reads into
// imported.
func runDatabaseJob(t *testing.T, home string, fields rootapi.DatabaseJobFields, isExport bool, adjust func(job *databaseJob)) []rootapi.Line {
	t.Helper()
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	input, feed := io.Pipe()
	var output bytes.Buffer
	job := newDatabaseJob(root, fields, rootapi.NewLines(input, &output))
	job.freeBlocks = func(*os.File) (uint64, uint64, error) { return 50, 100, nil }
	job.dumpCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
		return exec.CommandContext(ctx, "/bin/sh", "-c", "printf '%s' '"+shopDump+"'")
	}
	job.now = func() time.Time { return backupDay }
	if adjust != nil {
		adjust(job)
	}
	work := job.importFile
	if isExport {
		work = job.export
	}
	job.run(input, 20*time.Millisecond, work)
	feed.Close()
	return answered(t, &output)
}

func databaseJobResultOf(t *testing.T, lines []rootapi.Line) rootapi.DatabaseJobResult {
	t.Helper()
	var result rootapi.DatabaseJobResult
	if err := json.Unmarshal(mustBeDone(t, lines).Result, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

var shopFields = rootapi.DatabaseJobFields{Username: "alice", Database: "alice_shop", User: "alice_admin"}

func unzippedContentOf(t *testing.T, path string) string {
	t.Helper()
	unzipped, err := gzip.NewReader(bytes.NewReader([]byte(contentOf(t, path))))
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(unzipped)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// An export: the dump signed in as the user, through gzip into the folder of backups (made 0700)
// under the day's first free export name, mode 0600, with its size; the next export of the day
// takes the next number. The progress lines name the database. No temporary file is left.
func TestAnExportOfADatabase(t *testing.T) {
	home := newHome(t)
	var signedInAs string
	slowDump := func(job *databaseJob) {
		job.dumpCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			signedInAs = database.User
			return exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 0.1; printf '%s' '"+shopDump+"'")
		}
	}
	lines := runDatabaseJob(t, home, shopFields, true, slowDump)
	result := databaseJobResultOf(t, lines)
	want := backuprules.ExportName("alice_shop", backupDay, 1)
	if result.File != want || result.Problem != "" || signedInAs != "alice_admin" {
		t.Fatalf("the result is %+v signed in as %q, want %s by alice_admin", result, signedInAs, want)
	}
	path := home + "/backups/" + want
	if info, err := os.Stat(path); err != nil || info.Size() != result.Size || info.Mode().Perm() != backuprules.FileMode {
		t.Errorf("the export is %v, %v; want %d bytes, mode 0600", info, err, result.Size)
	}
	if mode := modeOf(t, home+"/backups").Perm(); mode != backuprules.FolderMode {
		t.Errorf("the folder of backups has mode %o", mode)
	}
	if got := unzippedContentOf(t, path); got != shopDump {
		t.Errorf("the export holds %q", got)
	}
	if !slices.ContainsFunc(lines, func(line rootapi.Line) bool { return line.Progress != nil && line.Progress.Database == "alice_shop" }) {
		t.Errorf("no progress line names the database: %+v", lines)
	}
	second := databaseJobResultOf(t, runDatabaseJob(t, home, shopFields, true, nil))
	if second.File != backuprules.ExportName("alice_shop", backupDay, 2) {
		t.Errorf("the second export of the day is %s", second.File)
	}
	if left := temporaryFilesIn(t, home+"/backups"); len(left) != 0 {
		t.Errorf("left %q", left)
	}
}

// Rule: a dump that fails leaves no file and says its last line; below the free-space floor
// nothing is kept and the job is refused.
func TestAnExportThatDoesNotEndWellKeepsNothing(t *testing.T) {
	home := newHome(t)
	failingDump := func(job *databaseJob) {
		job.dumpCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			return exec.CommandContext(ctx, "/bin/sh", "-c", "echo first >&2; echo 'mariadb-dump: Got error: 1045' >&2; exit 2")
		}
	}
	result := databaseJobResultOf(t, runDatabaseJob(t, home, shopFields, true, failingDump))
	if result != (rootapi.DatabaseJobResult{Problem: "mariadb-dump: Got error: 1045"}) {
		t.Errorf("a failed dump answered %+v", result)
	}
	belowFloor := func(job *databaseJob) {
		job.freeBlocks = func(*os.File) (uint64, uint64, error) { return 9, 100, nil }
	}
	mustBeRefused(t, runDatabaseJob(t, home, shopFields, true, belowFloor), rootapi.CodeLowSpace)
	if entries, _ := os.ReadDir(home + "/backups"); len(entries) != 0 {
		t.Errorf("the folder of backups holds %v", entries)
	}
}

// An import: a .sql file goes to the client as it is and a .sql.gz file unpacked, signed in as
// the user; a client that stops says its last line, and so does a compressed file that is no
// gzip. A file that is not there, or no regular file, is refused before the client starts; one that
// opened is said at once by a progress line.
func TestAnImportOfAFile(t *testing.T) {
	home := newHome(t)
	put(t, home+"/dump.sql", shopDump)
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	writer.Write([]byte(shopDump))
	writer.Close()
	put(t, home+"/backups/alice_shop-Dec-12-2026-1.sql.gz", compressed.String())
	put(t, home+"/broken.sql.gz", "no gzip")
	imported := t.TempDir() + "/imported"
	client := func(job *databaseJob) {
		job.importCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			return exec.CommandContext(ctx, "/bin/sh", "-c", "printf '%s ' '"+database.User+"' >"+imported+"; cat >>"+imported)
		}
	}
	for _, path := range []string{"dump.sql", "backups/alice_shop-Dec-12-2026-1.sql.gz"} {
		fields := shopFields
		fields.Path = path
		lines := runDatabaseJob(t, home, fields, false, client)
		if lines[0].Progress == nil {
			t.Errorf("%s: the first line is %+v, want the progress line that says the file opened", path, lines[0])
		}
		if result := databaseJobResultOf(t, lines); result != (rootapi.DatabaseJobResult{}) {
			t.Errorf("%s: %+v", path, result)
		}
		if got := contentOf(t, imported); got != "alice_admin "+shopDump {
			t.Errorf("%s: the client got %q", path, got)
		}
	}

	stopping := func(job *databaseJob) {
		job.importCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			return exec.CommandContext(ctx, "/bin/sh", "-c", "cat >/dev/null; echo 'ERROR 1227 (42000) at line 1: Access denied' >&2; exit 1")
		}
	}
	fields := shopFields
	fields.Path = "dump.sql"
	if result := databaseJobResultOf(t, runDatabaseJob(t, home, fields, false, stopping)); result.Problem != "ERROR 1227 (42000) at line 1: Access denied" {
		t.Errorf("a client that stopped answered %+v", result)
	}
	fields.Path = "broken.sql.gz"
	if result := databaseJobResultOf(t, runDatabaseJob(t, home, fields, false, client)); result.Problem == "" {
		t.Error("a compressed file that is no gzip was imported")
	}

	if err := syscall.Mkfifo(home+"/pipe.sql", 0o600); err != nil {
		t.Fatal(err)
	}
	never := func(job *databaseJob) {
		job.importCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			t.Error("the client was started")
			return exec.CommandContext(ctx, "/bin/true")
		}
	}
	for path, code := range map[string]string{"gone.sql": rootapi.CodeMissing, "pipe.sql": rootapi.CodeNotFile} {
		fields.Path = path
		mustBeRefused(t, runDatabaseJob(t, home, fields, false, never), code)
	}
}
