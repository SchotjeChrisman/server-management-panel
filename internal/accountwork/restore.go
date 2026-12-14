package accountwork

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"sync/atomic"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// read_backup_manifest and restore_backup in the copy. A backup is whatever the account put into
// its folder of backups, so the copy reads it as the account, writes through the os.Root of the
// home, and backupfile checks every entry before it is used. The copy passes the sealed part up
// to the root service unopened.

const importProgram = "/usr/bin/mariadb"

// readBackupManifest is the copy's side of read_backup_manifest: the manifest is sent as read_file
// sends a file, with the backup file's mode in the header.
func readBackupManifest(home *os.Root, fields rootapi.BackupFileFields, lines *rootapi.Lines) error {
	file, err := openRegularFile(home, path.Join(backuprules.Folder, fields.File))
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	manifest, err := backupfile.ManifestOf(file)
	if err != nil {
		return refuse(lines, rootapi.CodeNotBackup)
	}
	header := rootapi.FileHeader{Size: int64(len(manifest)), Mode: filerules.ShowPermission(info.Mode())}
	if err := lines.Write(answerWith(header)); err != nil {
		return err
	}
	for start := 0; start < len(manifest); start += rootapi.MaxPieceBytes {
		if err := lines.Write(rootapi.Line{Data: manifest[start:min(start+rootapi.MaxPieceBytes, len(manifest))]}); err != nil {
			return err
		}
	}
	return lines.Write(rootapi.Answer{OK: true, End: true})
}

// restoreWork is one restore as the copy does it. The progress fields are read by the timer while
// the work goes on.
type restoreWork struct {
	home  *os.Root
	task  rootapi.RestoreWork
	lines *sharedLines
	// importCommand reaches the machine; the tests give a stand-in.
	importCommand func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd

	read     atomic.Int64
	database atomic.Pointer[string]
}

func restoreBackup(input io.Reader, home *os.Root, task rootapi.RestoreWork, lines *rootapi.Lines) error {
	work := &restoreWork{home: home, task: task, lines: &sharedLines{lines: lines}, importCommand: mariadbImport}
	return work.run(input, progressEvery)
}

// run restores and answers: the timer's progress lines while it works, then the sealed part as
// data lines, then the result.
func (work *restoreWork) run(input io.Reader, every time.Duration) error {
	file, err := openRegularFile(work.home, path.Join(backuprules.Folder, work.task.File))
	if err != nil {
		return work.lines.write(rootapi.Answer{Error: codeOf(err)})
	}
	defer file.Close()
	ctx := untilInputCloses(input)
	stopTimer := sayProgressEvery(work.lines, every, work.progress)
	restored, err := backupfile.Restore(ctx, &countingReader{from: file, count: &work.read}, work.home, work.choice())
	stopTimer()
	if errors.Is(err, backupfile.ErrNotBackup) {
		return work.lines.write(rootapi.Answer{Error: rootapi.CodeNotBackup})
	}
	if err != nil {
		return work.lines.write(rootapi.Answer{Error: codeOf(err)})
	}
	for start := 0; start < len(restored.Sealed); start += rootapi.MaxPieceBytes {
		piece := restored.Sealed[start:min(start+rootapi.MaxPieceBytes, len(restored.Sealed))]
		if err := work.lines.write(rootapi.Line{Data: piece}); err != nil {
			return err
		}
	}
	return work.lines.write(answerWith(restoredFilesOf(restored)))
}

func (work *restoreWork) choice() backupfile.Choice {
	users := map[string]rootapi.BackupDatabase{}
	var names []string
	for _, database := range work.task.Databases {
		users[database.Name] = database
		names = append(names, database.Name)
	}
	return backupfile.Choice{
		Parts: work.task.Parts, Domains: work.task.Domains, Mailboxes: work.task.Mailboxes, Databases: names,
		Import: func(ctx context.Context, database string, sql io.Reader) error {
			work.database.Store(&database)
			defer work.database.Store(nil)
			return work.importDump(ctx, users[database], sql)
		},
	}
}

// progress says how far the restore came: the bytes of the backup file read so far and the
// database being imported. backupfile counts its entries only for the result.
func (work *restoreWork) progress() *rootapi.BackupProgress {
	progress := &rootapi.BackupProgress{Bytes: work.read.Load()}
	if database := work.database.Load(); database != nil {
		progress.Database = *database
	}
	return progress
}

// importDump hands the SQL to the database client, signed in as the database's user through the
// door the root service opened. An import that stops says the client's last line.
func (work *restoreWork) importDump(ctx context.Context, database rootapi.BackupDatabase, sql io.Reader) error {
	return runImport(work.importCommand(ctx, database), sql)
}

// runImport runs the database client with the SQL on its input. One that stops answers its last
// line, or why its input could not be read.
func runImport(program *exec.Cmd, sql io.Reader) error {
	tail := &tailBuffer{}
	program.Stdin = sql
	program.Stderr = tail
	if err := program.Run(); err != nil {
		return errors.New(reasonOf(tail.lastLine(), err))
	}
	return nil
}

// mariadbImport is the import of one database. The two names passed the rules of dbrules in the
// root service, so neither begins with "-".
func mariadbImport(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
	program := exec.CommandContext(ctx, importProgram,
		"--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user="+database.User,
		"--batch", "--skip-column-names", "--binary-mode", "--local-infile=0", "--default-character-set=utf8mb4",
		"--connect-timeout=10", "--skip-print-query-on-error", database.Name)
	program.Env = programEnvironment
	program.WaitDelay = dumpProgramWait
	return program
}

var endings = map[backupfile.Ending]string{
	backupfile.EndedWhole:      rootapi.EndedWhole,
	backupfile.EndedAtEntryCap: rootapi.EndedAtEntryCap,
	backupfile.EndedAtByteCap:  rootapi.EndedAtByteCap,
	backupfile.EndedBroken:     rootapi.EndedBroken,
}

func restoredFilesOf(restored backupfile.RestoreResult) rootapi.RestoredFiles {
	files := rootapi.RestoredFiles{
		Files: restored.Files, Folders: restored.Folders, Links: restored.Links,
		WrongTypes: tallyOf(restored.WrongTypes), BadNames: tallyOf(restored.BadNames), Outside: tallyOf(restored.Outside),
		Clashes: tallyOf(restored.Clashes), Refused: tallyOf(restored.Refused),
		Ending: endings[restored.Ending], Databases: []rootapi.DatabaseImport{},
	}
	for _, imported := range restored.Databases {
		database := rootapi.DatabaseImport{Database: imported.Name}
		if imported.Err != nil {
			database.Problem = imported.Err.Error()
		}
		files.Databases = append(files.Databases, database)
	}
	return files
}

// countingReader counts what is read through it, for the progress lines.
type countingReader struct {
	from  io.Reader
	count *atomic.Int64
}

func (counting *countingReader) Read(buffer []byte) (int, error) {
	count, err := counting.from.Read(buffer)
	counting.count.Add(int64(count))
	return count, err
}
