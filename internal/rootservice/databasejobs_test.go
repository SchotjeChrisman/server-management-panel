package rootservice

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

func shopJobFields(path string) rootapi.DatabaseJobFields {
	return rootapi.DatabaseJobFields{Username: alice, Database: aliceShop, User: aliceShop, Path: path}
}

const shopExport = aliceShop + "-Dec-12-2026-1.sql.gz"

// hashLine is a line of the answer to mariadb.HashStatements.
func hashLine(user, host, plugin, hash string) string {
	return "hash\t" + hexOf(user) + "\t" + hexOf(host) + "\t" + hexOf(plugin) + "\t" + hexOf(hash) + "\n"
}

// withMariaDB plays MariaDB on the home machine: alice's shop with its user, which holds the grant
// when hasGrant says so, and the user's hash of the panel's form.
func withMariaDB(machine *homeMachine, hasGrant bool) {
	lines := []string{databaseLine(aliceShop), userLine(aliceShop, "localhost")}
	if hasGrant {
		lines = append(lines, grantLine(aliceShop, aliceShop, "localhost"))
	}
	picture := strings.Join(asInstalled(lines...), "")
	hashes := hashLine(aliceShop, "localhost", mariadb.NativePlugin, nativeHash)
	machine.system.paths = []string{databaseServerProgram, databaseDataFolder}
	machine.system.answerCommand = func(command Command) ([]byte, error) {
		switch command.Input {
		case pictureRun:
			return []byte(picture), nil
		case mariadb.HashStatements + "\n":
			return []byte(hashes), nil
		}
		return nil, nil
	}
}

// runDatabaseJob runs a whole export, or an import when the fields name a path, through the
// client as panel-web does.
func runDatabaseJob(t *testing.T, machine *homeMachine, fields rootapi.DatabaseJobFields) (rootapi.DatabaseJobResult, []string, error) {
	t.Helper()
	ctx := context.Background()
	start := machine.client.StartExportDatabase
	if fields.Path != "" {
		start = machine.client.StartImportDatabase
	}
	job, err := start(ctx, fields)
	if err != nil {
		return rootapi.DatabaseJobResult{}, nil, err
	}
	return job.FinishDatabaseJob(ctx, func(rootapi.BackupProgress) error { return nil })
}

// An export: the user's door is opened before the copy starts and closed after it ended, the
// copy gets the checked fields, its progress reaches panel-web and its result is answered with
// what the root service did.
func TestAnExportRunsThroughTheUsersDoor(t *testing.T) {
	machine := newBackupMachine(t)
	withMariaDB(machine, true)
	taskFile := t.TempDir() + "/task"
	progress := `{"progress":{"entries":0,"bytes":5,"database":"` + aliceShop + `"}}`
	answer := `{"ok":true,"result":{"file":"` + shopExport + `","size":10,"problem":""}}`
	machine.system.startHome = standIn("read task; printf '%s' \"$task\" > " + taskFile + "; printf '%s\\n' '" + progress + "' '" + answer + "'; cat >/dev/null")
	result, output, err := runDatabaseJob(t, machine, shopJobFields(""))
	if err != nil {
		t.Fatalf("the export: %v; logged %s", err, machine.logged.String())
	}
	if result != (rootapi.DatabaseJobResult{File: shopExport, Size: 10}) {
		t.Errorf("the result is %+v", result)
	}
	if task := readFile(t, taskFile); !strings.Contains(task, `"operation":"export_database"`) || !strings.Contains(task, `"user":"`+aliceShop+`"`) {
		t.Errorf("the copy got %s", task)
	}
	if !slices.Contains(output, "exported the database "+aliceShop+` to backups/"`+shopExport+`", 10 bytes`) {
		t.Errorf("the output is %q", output)
	}
	machine.system.lock.Lock()
	inputs := strings.Join(machine.system.inputs, "")
	machine.system.lock.Unlock()
	opened, closed := strings.Index(inputs, "OR unix_socket AS '"+alice+"'"), strings.LastIndex(inputs, "USING '"+nativeHash+"';")
	if opened < 0 || closed < opened {
		t.Errorf("the client read %q, want the door opened and then closed", inputs)
	}
}

// Rule: an import's problem, the client's last line, reaches panel-web as a page shows text from
// outside, and Activity's output does not hold it.
func TestAnImportThatStoppedSaysTheClientsLastLine(t *testing.T) {
	machine := newBackupMachine(t)
	withMariaDB(machine, true)
	machine.system.startHome = longJobCopy(t, "0", progressLine, `{"ok":true,"result":{"file":"","size":0,"problem":"ERROR 1227\u001b at line 1"}}`)
	result, output, err := runDatabaseJob(t, machine, shopJobFields("dump.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Problem != "ERROR 1227? at line 1" {
		t.Errorf("the problem is %q", result.Problem)
	}
	if want := `the import of "dump.sql" into the database ` + aliceShop + " stopped"; output[len(output)-1] != want {
		t.Errorf("the output is %q, want it to end with %q", output, want)
	}
}

// Rule: an import of a path that is no regular file of the home the account can open, a folder, a
// FIFO or a link out of the home, is refused as invalid in the root service's first answer, so
// panel-web hears no start and nothing is imported; the door opened for it is closed again.
func TestAnImportOfNoFileIsRefusedInTheFirstAnswer(t *testing.T) {
	machine := newBackupMachine(t)
	withMariaDB(machine, true)
	machine.system.startHome = func(Account) (*HomeCopy, error) { return startRealHomeCopy() }
	home := machine.home(alice)
	if err := os.Mkdir(home+"/folder.sql", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(home+"/pipe.sql", 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hostname", home+"/out.sql"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"folder.sql", "pipe.sql", "out.sql", "gone.sql"} {
		job, err := machine.client.StartImportDatabase(context.Background(), shopJobFields(path))
		if err == nil {
			job.FinishDatabaseJob(context.Background(), func(rootapi.BackupProgress) error { return nil })
		}
		if !isRefusedWith(err, rootapi.CodeInvalid) {
			t.Errorf("%s: %v, want invalid in the first answer", path, err)
		}
	}
	if statements := doorStatements(machine); !strings.HasSuffix(statements[len(statements)-1], "USING '"+nativeHash+"';") {
		t.Errorf("the last door statement is %q, want the door closed", statements[len(statements)-1])
	}
}

// doorStatements are the statements the client read that set a user's ways in, in their order.
func doorStatements(machine *homeMachine) []string {
	machine.system.lock.Lock()
	defer machine.system.lock.Unlock()
	var statements []string
	for _, input := range machine.system.inputs {
		for statement := range strings.SplitAfterSeq(input, ";") {
			if strings.Contains(statement, "IDENTIFIED VIA") {
				statements = append(statements, strings.TrimSpace(statement))
			}
		}
	}
	return statements
}

// Rule: whatever SQL the job ran, its end sets the door's user back to the hash read before the
// job, also when the user's hash then reads as another or as none, and when the job failed.
func TestTheDoorPutsBackTheHashFromBeforeTheJob(t *testing.T) {
	changedHash := "*" + strings.Repeat("A", 40)
	for _, each := range []struct{ hashAfter, end string }{
		{changedHash, `{"ok":true,"result":{"file":"","size":0,"problem":""}}`},
		{"", `{"ok":true,"result":{"file":"","size":0,"problem":""}}`},
		{changedHash, `{"error":"failed"}`},
	} {
		machine := newBackupMachine(t)
		withMariaDB(machine, true)
		answerAsMariaDB := machine.system.answerCommand
		var hashReads atomic.Int32
		machine.system.answerCommand = func(command Command) ([]byte, error) {
			if command.Input == mariadb.HashStatements+"\n" && hashReads.Add(1) > 1 {
				return []byte(hashLine(aliceShop, "localhost", mariadb.NativePlugin, each.hashAfter)), nil
			}
			return answerAsMariaDB(command)
		}
		machine.system.startHome = longJobCopy(t, "0", progressLine, each.end)
		runDatabaseJob(t, machine, shopJobFields("dump.sql"))

		statements := doorStatements(machine)
		if want := "ALTER USER '" + aliceShop + "'@'localhost' IDENTIFIED VIA mysql_native_password USING '" + nativeHash + "';"; statements[len(statements)-1] != want {
			t.Errorf("hash %q after the job, its end %s: the last door statement is %q, want %q", each.hashAfter, each.end, statements[len(statements)-1], want)
		}
	}
}

// Rule: when the root service is killed while a job's door is open, the root service started
// again closes it with the hash from before the job, not the one SQL through the door set: at
// panel-web's close_database_doors, and at the account's next job when that comes first. Till
// then the hash is kept in a file root's alone, which the close removes.
func TestARestartedRootServiceClosesTheDoorWithTheHashFromBeforeTheJob(t *testing.T) {
	shop := checkedDatabaseOf(t, aliceShop, aliceShop)
	before, _ := mariadb.ParseHash(nativeHash)
	setByTheFile := "*" + strings.Repeat("B", 40)
	nextJob := func(restarted *job) error {
		// The next job reads the hash the file set as its user's hash before the job.
		door := doorUser{database: shop.name, user: shop.user}
		door.hash, _ = mariadb.ParseHash(setByTheFile)
		if err := restarted.openDoors(alice, nil, []doorUser{door}); err != nil {
			return err
		}
		return restarted.closeDoorsOf(alice, []doorUser{door})
	}
	for about, closeAfterTheRestart := range map[string]func(restarted *job) error{
		"close_database_doors": func(restarted *job) error { return restarted.closeDatabaseDoors(rootapi.UserFields{Username: alice}) },
		"the next job":         nextJob,
	} {
		machine := newBackupMachine(t)
		withMariaDB(machine, true)
		answerAsMariaDB := machine.system.answerCommand
		var hasFileRun atomic.Bool
		machine.system.answerCommand = func(command Command) ([]byte, error) {
			if command.Input == mariadb.HashStatements+"\n" && hasFileRun.Load() {
				return []byte(hashLine(aliceShop, "localhost", mariadb.NativePlugin, setByTheFile)), nil
			}
			return answerAsMariaDB(command)
		}
		door := doorUser{database: shop.name, user: shop.user, hash: before}
		if err := machine.server.newJob().openDoors(alice, nil, []doorUser{door}); err != nil {
			t.Fatal(err)
		}
		hasFileRun.Store(true)
		kept, err := os.Stat(machine.server.fileRoot + keptHashesFile(alice))
		if err != nil || kept.Mode().Perm() != privateFileMode {
			t.Errorf("%s: the hashes from before the job are kept as %v, %v; want a file of mode 0600", about, kept, err)
		}

		restarted := NewServer(webUid, machine.system, machine.server.logger)
		restarted.fileRoot = machine.server.fileRoot
		if err := closeAfterTheRestart(restarted.newJob()); err != nil {
			t.Fatalf("%s: %v", about, err)
		}
		statements := doorStatements(machine)
		if want := "ALTER USER '" + aliceShop + "'@'localhost' IDENTIFIED VIA mysql_native_password USING '" + nativeHash + "';"; statements[len(statements)-1] != want {
			t.Errorf("%s after the restart: the last door statement is %q, want %q", about, statements[len(statements)-1], want)
		}
		if _, err := os.Stat(machine.server.fileRoot + keptHashesFile(alice)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the kept hashes are still there after the close: %v", about, err)
		}
	}
}

// Rule: export_database and import_database check each field before they start anything: the
// account, the database and its user as a backup's, no path for an export, and for an import a
// path of the home whose name ends in .sql or .sql.gz.
func TestDatabaseJobsRefuseFieldsThatBreakARule(t *testing.T) {
	machine := newBackupMachine(t)
	withMariaDB(machine, true)
	machine.system.startHome = func(Account) (*HomeCopy, error) {
		t.Error("the copy was started for a refused request")
		return nil, errors.New("no copy")
	}
	change := func(path string, edit func(fields *rootapi.DatabaseJobFields)) rootapi.DatabaseJobFields {
		fields := shopJobFields(path)
		edit(&fields)
		return fields
	}
	unchanged := func(*rootapi.DatabaseJobFields) {}
	for about, fields := range map[string]rootapi.DatabaseJobFields{
		"no panel account":              change("", func(fields *rootapi.DatabaseJobFields) { fields.Username = "root" }),
		"another account's database":    change("", func(fields *rootapi.DatabaseJobFields) { fields.Database = "bob12_shop" }),
		"another account's user":        change("", func(fields *rootapi.DatabaseJobFields) { fields.User = "bob12_shop" }),
		"a user that begins with -":     change("", func(fields *rootapi.DatabaseJobFields) { fields.User = "-" + aliceShop }),
		"an import out of the home":     change("../dump.sql", unchanged),
		"an import of an absolute path": change("/etc/dump.sql", unchanged),
		"an import of another ending":   change("dump.sql.zip", unchanged),
		"an import of a folder's name":  change("backups/", unchanged),
	} {
		if _, _, err := runDatabaseJob(t, machine, fields); !errors.As(err, new(*rootapi.RefusedError)) {
			t.Errorf("%s: %v, want a refusal", about, err)
		}
	}
	job, err := machine.client.StartImportDatabase(context.Background(), shopJobFields(""))
	if err == nil {
		job.FinishDatabaseJob(context.Background(), func(rootapi.BackupProgress) error { return nil })
		t.Error("an import without a path was taken")
	}
	withPath, err := machine.client.StartExportDatabase(context.Background(), shopJobFields("dump.sql"))
	if err == nil {
		withPath.FinishDatabaseJob(context.Background(), func(rootapi.BackupProgress) error { return nil })
		t.Error("an export with a path was taken")
	}
}

// Rule: an import's path that breaks milestone 5's path rule is answered as a field that broke a
// rule, invalid, with the rule's sentence in the output.
func TestAnImportPathThatBreaksTheRuleIsInvalid(t *testing.T) {
	machine := newBackupMachine(t)
	withMariaDB(machine, true)
	for _, path := range []string{"/home/dave/canary.sql", "../dump.sql"} {
		_, answer := machine.ask(t, rootapi.ImportDatabase, shopJobFields(path))
		if answer.Error != rootapi.CodeInvalid || !slices.Contains(answer.Output, "This is no folder or file the file manager can open.") {
			t.Errorf("%s: answered %+v, want invalid with the path rule's sentence", path, answer)
		}
	}
}

// Rule: a database that cannot be signed in to is refused before the copy starts: without
// MariaDB unreachable, through a user without the grant missing, with the reason of a backup.
func TestADatabaseJobNeedsAUserWithADoor(t *testing.T) {
	machine := newBackupMachine(t)
	machine.system.startHome = func(Account) (*HomeCopy, error) {
		t.Error("the copy was started")
		return nil, errors.New("no copy")
	}
	if _, _, err := runDatabaseJob(t, machine, shopJobFields("")); !isRefusedWith(err, rootapi.CodeUnreachable) {
		t.Errorf("without MariaDB: %v, want unreachable", err)
	}
	withMariaDB(machine, false)
	if _, _, err := runDatabaseJob(t, machine, shopJobFields("dump.sql")); !isRefusedWith(err, rootapi.CodeMissing) {
		t.Errorf("a user without the grant: %v, want missing", err)
	}
}

// Rule: the root service takes nothing on trust from the copy's database job: an export of
// another database, an export with neither a file nor a problem, a file with a problem, an import
// that names a file, progress of another database.
func TestADatabaseJobTakesNothingOnTrustFromTheCopy(t *testing.T) {
	for _, each := range []struct {
		path string
		line string
	}{
		{"", `{"ok":true,"result":{"file":"alice1_blog-Dec-12-2026-1.sql.gz","size":1,"problem":""}}`},
		{"", `{"ok":true,"result":{"file":"","size":0,"problem":""}}`},
		{"", `{"ok":true,"result":{"file":"` + shopExport + `","size":1,"problem":"x"}}`},
		{"", `{"ok":true,"result":{"file":"` + shopExport + `","size":1,"problem":"","surprise":1}}`},
		{"dump.sql", `{"ok":true,"result":{"file":"` + shopExport + `","size":1,"problem":""}}`},
		{"dump.sql", `{"progress":{"entries":0,"bytes":1,"database":"alice1_blog"}}`},
	} {
		machine := newBackupMachine(t)
		withMariaDB(machine, true)
		machine.system.startHome = longJobCopy(t, "0", each.line)
		if _, _, err := runDatabaseJob(t, machine, shopJobFields(each.path)); !isRefusedWith(err, rootapi.CodeFailed) {
			t.Errorf("the copy's %s for %q: %v, want failed", each.line, each.path, err)
		}
	}
}

// Rule: an export is one of the account's long jobs: refused while a backup of it runs.
func TestAnExportBesideABackupIsBusy(t *testing.T) {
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
	if _, _, err := runDatabaseJob(t, machine, shopJobFields("")); !isRefusedWith(err, rootapi.CodeBusy) {
		t.Errorf("an export beside a backup answered %v, want busy", err)
	}
	<-firstEnded
}
