package accountwork

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

// create_backup in the copy: the account's backup written as the account into its own folder of
// backups. The root service has checked the request, sealed what only root has and opened the
// doors of the database users; the copy measures the home when asked to, writes the archive under
// a temporary name and gives it the first free backup name of the day only when it is whole.

// progressEvery is how often the copy says how far it came, from a timer, so that one slow
// statement of a dump is no silence to the root service.
const progressEvery = 10 * time.Second

// backupWork is one backup as the copy writes it. The progress fields are read by the timer
// while the work goes on.
type backupWork struct {
	home   *os.Root
	fields rootapi.CreateBackupFields
	lines  *sharedLines
	// freeBlocks, dumpCommand and now reach the machine; the tests give stand-ins.
	freeBlocks  func(folder *os.File) (available, total uint64, err error)
	dumpCommand func(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd
	now         func() time.Time

	archive  atomic.Pointer[backupfile.Writer]
	written  atomic.Int64
	database atomic.Pointer[string]
}

// createBackup reads the manifest and the sealed part that follow the task, then does the work and
// answers. The timer's progress lines run beside it until the answer.
func createBackup(input io.Reader, home *os.Root, fields rootapi.CreateBackupFields, lines *rootapi.Lines) error {
	work := &backupWork{
		home: home, fields: fields, lines: &sharedLines{lines: lines},
		freeBlocks: freeBlocksOf, dumpCommand: mariadbDump, now: time.Now,
	}
	return work.run(input, progressEvery)
}

func (work *backupWork) run(input io.Reader, every time.Duration) error {
	manifest, err := receiveWhole(work.lines.lines, backupfile.MaxManifestBytes)
	if err != nil {
		return errors.Join(err, refuse(work.lines.lines, rootapi.CodeFailed))
	}
	sealed, err := receiveWhole(work.lines.lines, backupfile.MaxSealedBytes)
	if err != nil {
		return errors.Join(err, refuse(work.lines.lines, rootapi.CodeFailed))
	}
	ctx := untilInputCloses(input)
	stopTimer := sayProgressEvery(work.lines, every, work.progress)
	result, err := work.write(ctx, manifest, sealed)
	stopTimer()
	if err != nil {
		return work.lines.write(rootapi.Answer{Error: backupCodeOf(err)})
	}
	return work.lines.write(answerWith(result))
}

// receiveWhole reads data lines up to the end line into memory, at most maxBytes of them.
func receiveWhole(lines *rootapi.Lines, maxBytes int) ([]byte, error) {
	var whole []byte
	for {
		var line rootapi.Line
		if err := lines.Read(&line); err != nil {
			return nil, err
		}
		if line.IsEnd() {
			return whole, nil
		}
		if !line.IsPiece() || len(whole)+len(line.Data) > maxBytes {
			return nil, errors.New("a line that is no piece, or more than the cap")
		}
		whole = append(whole, line.Data...)
	}
}

// sayProgressEvery writes a progress line at every tick until the returned function is called,
// which returns once no line is being written any more.
func sayProgressEvery(lines *sharedLines, every time.Duration, progress func() *rootapi.BackupProgress) (stop func()) {
	done := make(chan struct{})
	var stopped sync.WaitGroup
	stopped.Go(func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				// A root service that is gone closes the input too, which ends the work.
				lines.write(rootapi.Line{Progress: progress()})
			}
		}
	})
	return func() {
		close(done)
		stopped.Wait()
	}
}

func (work *backupWork) progress() *rootapi.BackupProgress {
	progress := &rootapi.BackupProgress{Bytes: work.written.Load()}
	if archive := work.archive.Load(); archive != nil {
		progress.Entries = archive.Entries()
	}
	if database := work.database.Load(); database != nil {
		progress.Database = *database
	}
	return progress
}

// write measures when asked to, writes the backup and gives it its name. A backup for a run of
// the server goes to the root service as data lines instead, which writes the file itself.
// Either way the dumps lie in the folder of backups while they are written.
func (work *backupWork) write(ctx context.Context, manifest, sealed []byte) (rootapi.BackupResult, error) {
	if work.fields.MaxHomeBytes > 0 {
		if err := measureHome(ctx, work.home, work.fields.MaxHomeBytes); err != nil {
			return rootapi.BackupResult{}, err
		}
	}
	if err := makeBackupsFolder(work.home); err != nil {
		return rootapi.BackupResult{}, err
	}
	folder, err := work.home.Open(backuprules.Folder)
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	defer folder.Close()
	isBelowFloor := func() (bool, error) {
		available, total, err := work.freeBlocks(folder)
		return backuprules.IsBelowFloor(available, total), err
	}
	if work.fields.Destination == rootapi.DestinationRun {
		return work.sendToRoot(ctx, isBelowFloor, manifest, sealed)
	}
	file, temporary, err := createTemporary(work.home, backuprules.Folder)
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	result, err := work.writeArchive(ctx, backuprules.NewFloorWriter(file, isBelowFloor), isBelowFloor, manifest, sealed)
	err = errors.Join(err, file.Close())
	if err == nil {
		result.File, err = work.nameBackup(temporary)
	}
	removeErr := work.home.Remove(temporary)
	if err != nil {
		return rootapi.BackupResult{}, errors.Join(err, removeErr)
	}
	info, err := work.home.Lstat(path.Join(backuprules.Folder, result.File))
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	result.Size = info.Size()
	return result, nil
}

// sendToRoot sends the whole archive as data lines; the root service names the file and counts
// its size.
func (work *backupWork) sendToRoot(ctx context.Context, isBelowFloor func() (bool, error), manifest, sealed []byte) (rootapi.BackupResult, error) {
	pieces := bufio.NewWriterSize(pieceWriter{lines: work.lines}, rootapi.MaxPieceBytes)
	result, err := work.writeArchive(ctx, pieces, isBelowFloor, manifest, sealed)
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	return result, pieces.Flush()
}

// pieceWriter sends what is written as data lines of at most rootapi.MaxPieceBytes each.
type pieceWriter struct {
	lines *sharedLines
}

func (writer pieceWriter) Write(written []byte) (int, error) {
	for start := 0; start < len(written); start += rootapi.MaxPieceBytes {
		piece := written[start:min(start+rootapi.MaxPieceBytes, len(written))]
		if err := writer.lines.write(rootapi.Line{Data: piece}); err != nil {
			return start, err
		}
	}
	return len(written), nil
}

// writeArchive writes the whole archive: the home, each dump and the sealed part.
// isBelowFloor is asked for the dumps, which lie in the folder of backups while they are written.
func (work *backupWork) writeArchive(ctx context.Context, to io.Writer, isBelowFloor func() (bool, error), manifest, sealed []byte) (rootapi.BackupResult, error) {
	counted := &countingWriter{to: to, count: &work.written}
	archive, err := backupfile.NewWriter(counted, manifest, work.now())
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	work.archive.Store(archive)
	if err := archive.WriteHome(ctx, backupfile.HomeSource(work.home), work.fields.Parts); err != nil {
		return rootapi.BackupResult{}, err
	}
	var notDumped []rootapi.NotDumped
	for _, database := range work.fields.Databases {
		work.database.Store(&database.Name)
		reason, err := work.writeDump(ctx, archive, database, isBelowFloor)
		if err != nil {
			return rootapi.BackupResult{}, err
		}
		if reason != "" {
			notDumped = append(notDumped, rootapi.NotDumped{Database: database.Name, Reason: reason})
		}
	}
	work.database.Store(nil)
	if len(sealed) > 0 {
		if err := archive.WriteSealed(sealed); err != nil {
			return rootapi.BackupResult{}, err
		}
	}
	if err := archive.Close(); err != nil {
		return rootapi.BackupResult{}, err
	}
	return resultOf(archive.Result(), notDumped), nil
}

// nameBackup links the whole file to the first free backup name of the day.
func (work *backupWork) nameBackup(temporary string) (string, error) {
	day := work.now()
	return linkToFreeName(work.home, temporary, func(number int) string { return backuprules.BackupName(day, number) })
}

// linkToFreeName links a whole file in the folder of backups to the first free name of the day,
// numbered from 1. A link never takes a name that is there, so a file the account put there
// meanwhile stays. A day whose 99 names are taken answers exists.
func linkToFreeName(home *os.Root, temporary string, nameOf func(number int) string) (string, error) {
	for number := 1; number <= backuprules.MaxBackupsOfADay; number++ {
		name := nameOf(number)
		err := home.Link(temporary, path.Join(backuprules.Folder, name))
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return name, err
	}
	return "", codeError(rootapi.CodeExists)
}

// makeBackupsFolder makes the folder of backups the first time; one that is there must be a
// folder and keeps its mode.
func makeBackupsFolder(home *os.Root) error {
	err := home.Mkdir(backuprules.Folder, backuprules.FolderMode)
	if errors.Is(err, fs.ErrExist) {
		info, err := home.Lstat(backuprules.Folder)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return codeError(rootapi.CodeNotFolder)
		}
		return nil
	}
	if err != nil {
		return err
	}
	// Mkdir takes the umask off the mode.
	return home.Chmod(backuprules.Folder, backuprules.FolderMode)
}

func resultOf(written backupfile.WriteResult, notDumped []rootapi.NotDumped) rootapi.BackupResult {
	return rootapi.BackupResult{
		Files: written.Files, Folders: written.Folders, Links: written.Links,
		BadNames: tallyOf(written.BadNames), SpecialFiles: tallyOf(written.SpecialFiles),
		Unreadable: tallyOf(written.Unreadable), Changed: tallyOf(written.Changed),
		NotDumped: notDumped,
	}
}

func tallyOf(tally backupfile.Tally) rootapi.Tally {
	return rootapi.Tally{Count: tally.Count, Names: tally.Names}
}

// backupCodeOf is the code a backup that failed answers with.
func backupCodeOf(err error) string {
	if errors.Is(err, backupfile.ErrTooManyEntries) {
		return rootapi.CodeTooMany
	}
	return codeOf(err)
}

// freeBlocksOf asks the filesystem the folder lies on how many blocks it has free for an account
// and how many in all.
func freeBlocksOf(folder *os.File) (available, total uint64, err error) {
	var facts syscall.Statfs_t
	if err := syscall.Fstatfs(int(folder.Fd()), &facts); err != nil {
		return 0, 0, err
	}
	return facts.Bavail, facts.Blocks, nil
}

// sharedLines lets the timer and the work write lines without mixing two of them up.
type sharedLines struct {
	lock  sync.Mutex
	lines *rootapi.Lines
}

func (shared *sharedLines) write(value any) error {
	shared.lock.Lock()
	defer shared.lock.Unlock()
	return shared.lines.Write(value)
}

// countingWriter counts what passes through it, for the progress lines.
type countingWriter struct {
	to    io.Writer
	count *atomic.Int64
}

func (counting *countingWriter) Write(written []byte) (int, error) {
	count, err := counting.to.Write(written)
	counting.count.Add(int64(count))
	return count, err
}
