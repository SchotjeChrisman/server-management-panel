package backups

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

// The backup of one account for a run of the server's backups (032): every part and no
// threshold, written by the root service into the run's folder. The run follows it in its own
// Activity entry; it is no long job of the account and leaves the account's row alone. A kept-out
// account is backed up without its databases, whose users the panel keeps locked.

// RunBackup is what the backup of one account for a run did.
type RunBackup struct {
	Result rootapi.BackupResult
	// Output is what the root service did, for the run's Activity entry; for a backup that did
	// not end well its last line says why.
	Output []string
	// Domains and Databases are how many the file holds.
	Domains, Databases int
	// IsWithoutDatabases says the account is kept out, so the file holds none of its databases.
	IsWithoutDatabases bool
}

// BackUpForRun writes the backup of the account into the run's folder and returns when it ended.
// isStopAsked is looked at with each progress line; when it says yes the job is ended. It answers
// ErrBusy while the root service has no room for the account, which the run asks again later.
func (service *Service) BackUpForRun(ctx context.Context, username, run string, isStopAsked func() bool) (RunBackup, error) {
	account, found, err := service.accounts.Account(ctx, username)
	if err != nil {
		return RunBackup{}, err
	}
	if !found {
		return RunBackup{}, fmt.Errorf("back up %s for a run: there is no such account", username)
	}
	creator, err := service.accounts.Creator(ctx, account)
	if err != nil {
		return RunBackup{}, err
	}
	backup := RunBackup{IsWithoutDatabases: accounts.KeptOut(account, creator)}
	fields := rootapi.CreateBackupFields{Username: username, Destination: rootapi.DestinationRun, Run: run, Parts: backupfile.Parts}
	if backup.IsWithoutDatabases {
		fields.Parts = slices.DeleteFunc(slices.Clone(backupfile.Parts), func(part string) bool { return part == backupfile.PartDatabases })
	}
	started, err := service.writeManifest(ctx, &fields)
	if err != nil {
		return RunBackup{Output: outputOf(err)}, err
	}
	started.run, err = service.rootService.StartCreateBackup(ctx, fields)
	if isBusy(err) {
		return RunBackup{}, ErrBusy
	}
	if err != nil {
		return RunBackup{Output: outputOf(err)}, err
	}
	result, output, err := started.run.FinishBackup(ctx, started.manifest, func(rootapi.BackupProgress) error {
		if isStopAsked() {
			return errStopped
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopped) && !isAnswer(err) && started.hasDatabases {
		service.closeDoorsUntilAnswered(ctx, username)
	}
	backup.Output = output
	if err != nil {
		backup.Output = append(backup.Output, outputOf(err)...)
		return backup, err
	}
	result.NotDumped = slices.Concat(started.noUser, result.NotDumped)
	dumped := dumpedOf(started.databases, result.NotDumped)
	if err := service.noteBackedUp(ctx, dumped, service.now()); err != nil {
		log.Print(err)
	}
	backup.Result, backup.Domains, backup.Databases = result, len(fields.Domains), len(dumped)
	return backup, nil
}
