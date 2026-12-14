package backups

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"serverpanel/internal/rootapi"
)

// errStopped ends a job whose entry an admin marked to stop.
var errStopped = errors.New("stopped")

// finishInBackground sends the manifest, follows the job to its end and stores how it ended.
func (service *Service) finishInBackground(ctx context.Context, username string, started time.Time, backup startedBackup, watcher Watcher) {
	defer service.running.Done()
	result, output, err := backup.run.FinishBackup(ctx, backup.manifest, func(rootapi.BackupProgress) error {
		if watcher.IsStopAsked(ctx) {
			return errStopped
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopped) && !isAnswer(err) && backup.hasDatabases {
		service.closeDoorsUntilAnswered(ctx, username)
	}
	err = withThreshold(err, backup.percent)
	result.NotDumped = slices.Concat(backup.noUser, result.NotDumped)
	tellWatcher(ctx, watcher, output, err)
	job := Job{Kind: KindBackup, State: stateAfter(err), Started: started, Ended: service.now(), File: result.File}
	if err != nil {
		log.Printf("the backup of %s: %v", username, err)
		job.Result.Problem = sentenceFor(err)
	} else {
		job.Result.Backup = result
		if err := service.noteBackedUp(ctx, dumpedOf(backup.databases, result.NotDumped), job.Ended); err != nil {
			log.Print(err)
		}
	}
	if err := service.storeJob(ctx, username, job); err != nil {
		log.Print(err)
	}
}

// dumpedOf are the databases a backup was asked to dump that its result does not name as not
// dumped.
func dumpedOf(asked []string, notDumped []rootapi.NotDumped) []string {
	return slices.DeleteFunc(slices.Clone(asked), func(database string) bool {
		return slices.ContainsFunc(notDumped, func(left rootapi.NotDumped) bool { return left.Database == database })
	})
}

// tellWatcher ends the step that writes the backup and the entry.
func tellWatcher(ctx context.Context, watcher Watcher, output []string, err error) {
	if err == nil {
		watcher.StepEnded(ctx, positionWriteBackup, output, false)
		watcher.End(ctx, false)
		return
	}
	watcher.StepEnded(ctx, positionWriteBackup, slices.Concat(output, outputOf(err)), true)
	if errors.Is(err, errStopped) {
		watcher.EndStopped(ctx)
		return
	}
	watcher.End(ctx, true)
}

// closeDoorsUntilAnswered is for a job whose connection broke before its answer: the root service
// may have died with the doors of the account open. It asks for them to be closed until the root
// service answers, which a root service that was started again does within a minute.
func (service *Service) closeDoorsUntilAnswered(ctx context.Context, username string) {
	for {
		_, err := service.rootService.CloseDatabaseDoors(ctx, rootapi.UserFields{Username: username})
		if err == nil || isAnswer(err) {
			return
		}
		log.Printf("the doors of the database users of %s were not closed: %v", username, err)
		time.Sleep(service.doorRetry)
	}
}

// stateAfter is the state of a job that ended with err.
func stateAfter(err error) State {
	switch {
	case err == nil:
		return Done
	case errors.Is(err, errStopped):
		return Stopped
	}
	return Failed
}

// isAnswer says whether the root service answered, with a refusal.
func isAnswer(err error) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused)
}

func isBusy(err error) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused) && refused.Reason == rootapi.CodeBusy
}
