package accountwork

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

// runRestore runs one restore in the copy with a stand-in for the database client.
func runRestore(t *testing.T, home string, task rootapi.RestoreWork, importCommand func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd) []rootapi.Line {
	t.Helper()
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	input, feed := io.Pipe()
	var output bytes.Buffer
	work := &restoreWork{home: root, task: task, lines: &sharedLines{lines: rootapi.NewLines(input, &output)}, importCommand: importCommand}
	work.run(input, 10*time.Millisecond)
	feed.Close()
	return answered(t, &output)
}

// A restore through the copy's own entry point: the files of the backup replace those of their
// names and the ones added since stay; each dump goes to the client of its database on its
// input, and one whose client fails is named with the client's last line.
func TestARestoreOfTheHome(t *testing.T) {
	home := newHome(t)
	put(t, home+"/domains/example.org/public_html/index.html", "<p>hi</p>")
	dumps := func(work *backupWork) {
		work.dumpCommand = func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
			return exec.CommandContext(ctx, "/bin/sh", "-c", "echo 'CREATE TABLE "+database.Name+" (a int);'")
		}
	}
	databases := []rootapi.BackupDatabase{{Name: "alice_shop", User: "alice_admin"}, {Name: "alice_blog", User: "alice_blog"}}
	parts := []string{backupfile.PartDomainsDirectory, backupfile.PartDatabases}
	backup := backupResultOf(t, runBackup(t, home, rootapi.CreateBackupFields{Username: "alice", Parts: parts, Domains: []string{"example.org"}, Databases: databases}, time.Hour, dumps))
	put(t, home+"/domains/example.org/public_html/index.html", "changed")
	put(t, home+"/domains/example.org/public_html/new.html", "added since")

	imported := t.TempDir() + "/imported"
	importCommand := func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
		if database.Name == "alice_blog" {
			return exec.CommandContext(ctx, "/bin/sh", "-c", "cat >/dev/null; echo first >&2; echo 'ERROR 1045 (28000): Access denied' >&2; exit 1")
		}
		return exec.CommandContext(ctx, "/bin/sh", "-c", "printf '%s ' '"+database.User+"' >"+imported+"; cat >>"+imported)
	}
	task := rootapi.RestoreWork{File: backup.File, Parts: parts, Domains: []string{"example.org"}, Mailboxes: map[string][]string{}, Databases: databases}
	lines := runRestore(t, home, task, importCommand)
	var written rootapi.RestoredFiles
	if err := json.Unmarshal(mustBeDone(t, lines).Result, &written); err != nil {
		t.Fatal(err)
	}
	if written.Files != 1 || written.Ending != rootapi.EndedWhole {
		t.Errorf("the restore wrote %+v", written)
	}
	if got := contentOf(t, home+"/domains/example.org/public_html/index.html"); got != "<p>hi</p>" {
		t.Errorf("index.html holds %q after the restore", got)
	}
	if got := contentOf(t, home+"/domains/example.org/public_html/new.html"); got != "added since" {
		t.Errorf("a file added since the backup holds %q", got)
	}
	if got := contentOf(t, imported); got != "alice_admin CREATE TABLE alice_shop (a int);\n" {
		t.Errorf("the client of alice_shop got %q", got)
	}
	want := []rootapi.DatabaseImport{{Database: "alice_shop"}, {Database: "alice_blog", Problem: "ERROR 1045 (28000): Access denied"}}
	if !slices.Equal(written.Databases, want) {
		t.Errorf("the imports ended %+v, want %+v", written.Databases, want)
	}
}

// Rule: a file that is no backup, and one that is not there, are refused before anything is
// written.
func TestARestoreOfAFileThatIsNoBackup(t *testing.T) {
	home := newHome(t)
	put(t, home+"/backups/backup-Dec-12-2026-1.tar.gz", "not gzip at all")
	task := rootapi.RestoreWork{File: "backup-Dec-12-2026-1.tar.gz", Parts: []string{backupfile.PartDomainsDirectory}, Mailboxes: map[string][]string{}}
	mustBeRefused(t, runRestore(t, home, task, nil), rootapi.CodeNotBackup)
	task.File = "backup-Dec-12-2026-2.tar.gz"
	mustBeRefused(t, runRestore(t, home, task, nil), rootapi.CodeMissing)
}
