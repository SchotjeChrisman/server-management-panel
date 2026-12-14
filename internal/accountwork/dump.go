package accountwork

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

// A database's dump, run by the copy as the account and signed in to MariaDB as one of that
// database's own users through the door the root service opened. It is written into a temporary
// file first, because an archive entry needs its size in front, and that file goes once its
// entry is written.

const (
	dumpProgram = "/usr/bin/mariadb-dump"
	// dumpTailBytes is how much of the end of what the dump says on its error output is kept,
	// for its last line.
	dumpTailBytes = 4096
	// dumpProgramWait is how long the copy still reads the pipes of a dump that ended.
	dumpProgramWait = time.Second
)

// programEnvironment is all a program the copy starts gets to see.
var programEnvironment = []string{"LANG=C", "PATH=/usr/bin:/bin"}

// mariadbDump is the dump of one database. The two names passed the rules of dbrules in the root
// service, so neither begins with "-".
func mariadbDump(ctx context.Context, database rootapi.BackupDatabase) *exec.Cmd {
	program := exec.CommandContext(ctx, dumpProgram,
		"--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user="+database.User,
		"--single-transaction", "--skip-lock-tables", "--routines", "--triggers", "--events", "--no-tablespaces",
		"--hex-blob", "--default-character-set=utf8mb4", database.Name)
	program.Env = programEnvironment
	program.WaitDelay = dumpProgramWait
	return program
}

// writeDump dumps the database into a temporary file and writes that as its entry. A dump that
// fails is no failure of the backup: its reason is returned, the dump's last line. Only what ends
// the backup, a full disk, the floor or the job being stopped, is an error.
func (work *backupWork) writeDump(ctx context.Context, archive *backupfile.Writer, database rootapi.BackupDatabase, isBelowFloor func() (bool, error)) (reason string, err error) {
	file, temporary, err := createTemporary(work.home, backuprules.Folder)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, work.home.Remove(temporary)) }()
	reason, err = dumpInto(ctx, file, backuprules.NewFloorWriter(file, isBelowFloor), work.dumpCommand(ctx, database))
	if err != nil || reason != "" {
		return reason, err
	}
	dump, err := work.home.Open(temporary)
	if err != nil {
		return "", err
	}
	defer dump.Close()
	return "", archive.WriteDatabase(ctx, database.Name, dump)
}

// dumpInto runs the dump with its output through gzip into to, which writes into file, and closes
// the file. A dump that fails answers its last line as the reason; what keeps the file from being
// written, or the job being stopped, is an error.
func dumpInto(ctx context.Context, file *os.File, to io.Writer, program *exec.Cmd) (reason string, err error) {
	// gzip keeps the first error of its writer, so its Close reports a full disk or the floor.
	compressed := gzip.NewWriter(to)
	tail := &tailBuffer{}
	program.Stdout = compressed
	program.Stderr = tail
	runErr := program.Run()
	writeErr := errors.Join(compressed.Close(), file.Close())
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if writeErr != nil {
		return "", writeErr
	}
	if runErr != nil {
		return reasonOf(tail.lastLine(), runErr), nil
	}
	return "", nil
}

func reasonOf(lastLine string, runErr error) string {
	if lastLine != "" {
		return lastLine
	}
	return runErr.Error()
}

// tailBuffer keeps the end of what a program writes.
type tailBuffer struct {
	kept []byte
}

func (tail *tailBuffer) Write(written []byte) (int, error) {
	tail.kept = append(tail.kept, written...)
	if len(tail.kept) > dumpTailBytes {
		tail.kept = tail.kept[len(tail.kept)-dumpTailBytes:]
	}
	return len(written), nil
}

// lastLine is the last line of what was kept that is not empty.
func (tail *tailBuffer) lastLine() string {
	lines := strings.Split(string(bytes.TrimSpace(tail.kept)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
