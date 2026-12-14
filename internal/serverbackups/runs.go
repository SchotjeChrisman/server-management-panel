package serverbackups

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
)

// RunState is how a run of the server's backups went.
type RunState string

const (
	RunRunning  RunState = "running"
	RunComplete RunState = "complete"
	RunFailed   RunState = "failed"
	RunStopped  RunState = "stopped"
)

// Run is a run of the server's backups as its row holds it.
type Run struct {
	Number int64
	// Name is the run's start in UTC as YYYYMMDD-HHMMSS, the name of its folder.
	Name        string
	IsScheduled bool
	Started     time.Time
	// Ended is zero while the run runs.
	Ended     time.Time
	StartedBy string
	// Storage is the number of the storage the run sends its files to, StorageName its name.
	Storage     int64
	StorageName string
	State       RunState
	// Domains, Databases and Bytes are the sums of the files the run made.
	Domains, Databases int
	Bytes              int64
	// Entry is the number of the run's Activity entry; 0 without one.
	Entry int64
	// Files is how many files the run made, FilesAtStorage how many of them lie at its storage.
	Files, FilesAtStorage int
}

// WhereStored says where the run's files are: its storage for the files that were sent, "This
// server" for those whose send failed.
func (run Run) WhereStored() string {
	switch {
	case run.Files == run.FilesAtStorage:
		return run.StorageName
	case run.FilesAtStorage == 0:
		return "This server"
	}
	return run.StorageName + " and this server"
}

const runColumns = `backup_runs.number, backup_runs.run, backup_runs.scheduled, backup_runs.started, backup_runs.ended,
	backup_runs.started_by, backup_runs.storage, backup_storages.name, backup_runs.state, backup_runs.domains,
	backup_runs.databases, backup_runs.bytes, backup_runs.entry,
	(SELECT COUNT(*) FROM backup_run_files WHERE backup_run_files.run = backup_runs.number),
	(SELECT COUNT(*) FROM backup_run_files WHERE backup_run_files.run = backup_runs.number
		AND backup_run_files.storage = backup_runs.storage)
	FROM backup_runs JOIN backup_storages ON backup_storages.number = backup_runs.storage`

// Runs lists the runs, the newest first.
func (service *Service) Runs(ctx context.Context) ([]Run, error) {
	return service.runsWhere(ctx, "1 = 1")
}

// RunNumbered returns the run whose number is written as text; accounts.ErrNotAllowed when there
// is none.
func (service *Service) RunNumbered(ctx context.Context, text string) (Run, error) {
	// Only the number as the pages write it, so "+2" and "02" name nothing.
	number, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(number, 10) != text {
		return Run{}, accounts.ErrNotAllowed
	}
	runs, err := service.runsWhere(ctx, "backup_runs.number = ?", number)
	if err != nil {
		return Run{}, err
	}
	if len(runs) == 0 {
		return Run{}, accounts.ErrNotAllowed
	}
	return runs[0], nil
}

func (service *Service) runsWhere(ctx context.Context, condition string, values ...any) ([]Run, error) {
	query := "SELECT " + runColumns + " WHERE " + condition + " ORDER BY backup_runs.started DESC, backup_runs.number DESC"
	rows, err := service.database.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, fmt.Errorf("read the runs of the server's backups: %w", err)
	}
	defer rows.Close()
	var runs []Run
	for rows.Next() {
		var run Run
		var started, ended int64
		err := rows.Scan(&run.Number, &run.Name, &run.IsScheduled, &started, &ended, &run.StartedBy, &run.Storage, &run.StorageName,
			&run.State, &run.Domains, &run.Databases, &run.Bytes, &run.Entry, &run.Files, &run.FilesAtStorage)
		if err != nil {
			return nil, fmt.Errorf("read a run of the server's backups: %w", err)
		}
		run.Started = time.Unix(0, started)
		if ended != 0 {
			run.Ended = time.Unix(0, ended)
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the runs of the server's backups: %w", err)
	}
	return runs, nil
}

// isRunRunning says whether a run reads running.
func (service *Service) isRunRunning(ctx context.Context) (bool, error) {
	var isRunning bool
	err := service.database.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM backup_runs WHERE state = ?)", RunRunning).Scan(&isRunning)
	if err != nil {
		return false, fmt.Errorf("look for a run of the server's backups that runs: %w", err)
	}
	return isRunning, nil
}

// lastScheduledStart is the start of the newest scheduled run; zero before the first.
func (service *Service) lastScheduledStart(ctx context.Context) (time.Time, error) {
	var started sql.NullInt64
	err := service.database.QueryRowContext(ctx, "SELECT MAX(started) FROM backup_runs WHERE scheduled = 1").Scan(&started)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the last scheduled run of the server's backups: %w", err)
	}
	if !started.Valid {
		return time.Time{}, nil
	}
	return time.Unix(0, started.Int64), nil
}

// FailRunning is for the start of the panel: a run that still reads running lost the panel that
// ran it, and reads failed. The files it had made stay and count; otherwise that row would
// refuse every later run.
func (service *Service) FailRunning(ctx context.Context) error {
	const statement = "UPDATE backup_runs SET state = ?, ended = ? WHERE state = ?"
	if _, err := service.database.ExecContext(ctx, statement, RunFailed, service.now().UnixNano(), RunRunning); err != nil {
		return fmt.Errorf("end the runs of the server's backups that ran when the panel stopped: %w", err)
	}
	return nil
}

// runFile is a run's file of an account and where it lies.
type runFile struct {
	username string
	storage  int64
}

func (service *Service) runFiles(ctx context.Context, run int64) ([]runFile, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT username, storage FROM backup_run_files WHERE run = ? ORDER BY username", run)
	if err != nil {
		return nil, fmt.Errorf("read the files of run %d: %w", run, err)
	}
	defer rows.Close()
	var files []runFile
	for rows.Next() {
		var file runFile
		if err := rows.Scan(&file.username, &file.storage); err != nil {
			return nil, fmt.Errorf("read a file of run %d: %w", run, err)
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the files of run %d: %w", run, err)
	}
	return files, nil
}

// runsNaming counts the runs whose row names the storage.
func (service *Service) runsNaming(ctx context.Context, storage int64) (int, error) {
	var count int
	err := service.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM backup_runs WHERE storage = ?", storage).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count the runs that name backup storage %d: %w", storage, err)
	}
	return count, nil
}
