package serverbackups

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// errRunRunsNow refuses the delete of a run that still runs.
var errRunRunsNow = errors.New("A run that is running cannot be deleted. Stop it in Activity first.")

// DeleteRun handles "Delete" of a run and what is not kept: the run's files are removed at the
// storage they were sent to, then its folder here, then the row. A file that is gone already is
// fine at either place, so a delete that failed half-way can be done again.
func (service *Service) DeleteRun(ctx context.Context, number int64) error {
	return service.alone(ctx, func(ctx context.Context) error {
		runs, err := service.runsWhere(ctx, "backup_runs.number = ?", number)
		if err != nil {
			return err
		}
		if len(runs) == 0 {
			return accounts.ErrNotAllowed
		}
		run := runs[0]
		if run.State == RunRunning {
			return refusedAt("", errRunRunsNow)
		}
		deletion, err := service.deletionSteps(ctx, run)
		if err != nil {
			return err
		}
		err = sites.RunSteps(ctx, nil, "", deletion...)
		if isRefusedWith(err, rootapi.CodeBusy) {
			return ErrBusy
		}
		var failed *sites.FailedError
		if errors.As(err, &failed) {
			failed.Reason = "The root service did not remove the run's files; the run stays."
		}
		if err != nil {
			return err
		}
		if _, err := service.database.ExecContext(ctx, "DELETE FROM backup_runs WHERE number = ?", number); err != nil {
			return fmt.Errorf("delete run %d of the server's backups: %w", number, err)
		}
		return nil
	})
}

// deletionSteps remove the run's files at each storage they lie at, at most
// backuprules.MaxStoredFiles at a time, and last the run's folder here.
func (service *Service) deletionSteps(ctx context.Context, run Run) ([]steps.Step, error) {
	files, err := service.runFiles(ctx, run.Number)
	if err != nil {
		return nil, err
	}
	storages, err := service.All(ctx)
	if err != nil {
		return nil, err
	}
	var deletion []steps.Step
	for _, storage := range storages {
		var stored []rootapi.StoredFile
		for _, file := range files {
			if file.storage == storage.Number && storage.Kind == KindSFTP {
				stored = append(stored, rootapi.StoredFile{Run: run.Name, Username: file.username})
			}
		}
		for part := range slices.Chunk(stored, backuprules.MaxStoredFiles) {
			fields := rootapi.RemoveStoredFields{StorageFields: storage.transferFields(), Files: part}
			deletion = append(deletion, steps.Step{
				Phrase: fmt.Sprintf("Remove run %s at backup storage %d", run.Name, storage.Number),
				Run:    func(ctx context.Context) ([]string, error) { return service.rootService.RemoveStored(ctx, fields) },
			})
		}
	}
	deletion = append(deletion, steps.Step{
		Phrase: "Remove run " + run.Name + " from this server",
		Run: func(ctx context.Context) ([]string, error) {
			return service.rootService.RemoveRun(ctx, rootapi.RunFields{Run: run.Name})
		},
	})
	return deletion, nil
}
