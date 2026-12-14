package accountwork

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"sync/atomic"
	"time"

	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

// export_database and import_database in the copy, each signed in to MariaDB as one of the
// database's own users through the door the root service opened. An export is the dump through
// gzip into the folder of backups, under a temporary name until it is whole; an import hands a
// file of the home to the database client, unpacked first when its name ends in .sql.gz. A dump
// or an import that stops is no failure of the job: its result says the program's last line.

// databaseJob is one export or import as the copy does it. The counter is read by the timer
// while the work goes on.
type databaseJob struct {
	home   *os.Root
	fields rootapi.DatabaseJobFields
	lines  *sharedLines
	// freeBlocks, dumpCommand, importCommand and now reach the machine; the tests give stand-ins.
	freeBlocks    func(folder *os.File) (available, total uint64, err error)
	dumpCommand   func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd
	importCommand func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd
	now           func() time.Time

	// moved counts the bytes the export wrote or the import read.
	moved atomic.Int64
}

func newDatabaseJob(home *os.Root, fields rootapi.DatabaseJobFields, lines *rootapi.Lines) *databaseJob {
	return &databaseJob{
		home: home, fields: fields, lines: &sharedLines{lines: lines},
		freeBlocks: freeBlocksOf, dumpCommand: mariadbDump, importCommand: mariadbImport, now: time.Now,
	}
}

func exportDatabase(input io.Reader, home *os.Root, fields rootapi.DatabaseJobFields, lines *rootapi.Lines) error {
	job := newDatabaseJob(home, fields, lines)
	return job.run(input, progressEvery, job.export)
}

func importDatabase(input io.Reader, home *os.Root, fields rootapi.DatabaseJobFields, lines *rootapi.Lines) error {
	job := newDatabaseJob(home, fields, lines)
	return job.run(input, progressEvery, job.importFile)
}

// run does the work and answers. The timer's progress lines run beside it until the answer.
func (job *databaseJob) run(input io.Reader, every time.Duration, work func(ctx context.Context) (rootapi.DatabaseJobResult, error)) error {
	ctx := untilInputCloses(input)
	stopTimer := sayProgressEvery(job.lines, every, job.progress)
	result, err := work(ctx)
	stopTimer()
	if err != nil {
		return job.lines.write(rootapi.Answer{Error: codeOf(err)})
	}
	return job.lines.write(answerWith(result))
}

func (job *databaseJob) progress() *rootapi.BackupProgress {
	return &rootapi.BackupProgress{Bytes: job.moved.Load(), Database: job.fields.Database}
}

func (job *databaseJob) database() rootapi.BackupDatabase {
	return rootapi.BackupDatabase{Name: job.fields.Database, User: job.fields.User}
}

// export writes the dump under a temporary name in the folder of backups, below the free-space
// floor never, and gives it the first free export name of the day once it is whole.
func (job *databaseJob) export(ctx context.Context) (result rootapi.DatabaseJobResult, err error) {
	if err := makeBackupsFolder(job.home); err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	folder, err := job.home.Open(backuprules.Folder)
	if err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	defer folder.Close()
	isBelowFloor := func() (bool, error) {
		available, total, err := job.freeBlocks(folder)
		return backuprules.IsBelowFloor(available, total), err
	}
	file, temporary, err := createTemporary(job.home, backuprules.Folder)
	if err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	defer func() { err = errors.Join(err, job.home.Remove(temporary)) }()
	counted := &countingWriter{to: backuprules.NewFloorWriter(file, isBelowFloor), count: &job.moved}
	reason, err := dumpInto(ctx, file, counted, job.dumpCommand(ctx, job.database()))
	if err != nil || reason != "" {
		return rootapi.DatabaseJobResult{Problem: reason}, err
	}
	day := job.now()
	name, err := linkToFreeName(job.home, temporary, func(number int) string {
		return backuprules.ExportName(job.fields.Database, day, number)
	})
	if err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	info, err := job.home.Lstat(path.Join(backuprules.Folder, name))
	if err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	return rootapi.DatabaseJobResult{File: name, Size: info.Size()}, nil
}

// importFile hands the file to the database client. A file that is not there or no regular file
// is refused before the client starts. Once it is open a first progress line says so: the root
// service waits for it before it tells panel-web that the import started, so that a refusal of
// the file reaches the form.
func (job *databaseJob) importFile(ctx context.Context) (rootapi.DatabaseJobResult, error) {
	file, err := openRegularFile(job.home, job.fields.Path)
	if err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	defer file.Close()
	if err := job.lines.write(rootapi.Line{Progress: job.progress()}); err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	var sql io.Reader = &countingReader{from: file, count: &job.moved}
	if backuprules.IsCompressedSQL(job.fields.Path) {
		unpacked, err := gzip.NewReader(sql)
		if err != nil {
			return rootapi.DatabaseJobResult{Problem: err.Error()}, nil
		}
		sql = unpacked
	}
	err = runImport(job.importCommand(ctx, job.database()), sql)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return rootapi.DatabaseJobResult{}, ctxErr
	}
	if err != nil {
		return rootapi.DatabaseJobResult{Problem: err.Error()}, nil
	}
	return rootapi.DatabaseJobResult{}, nil
}
