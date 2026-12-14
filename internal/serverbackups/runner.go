package serverbackups

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"serverpanel/internal/backuprules"
	"serverpanel/internal/backups"
	"serverpanel/internal/rootapi"
)

// A run backs up every finished account, in the order of their usernames, into the run's folder,
// and with an SFTP storage sends each file there as soon as it is made. An account the root
// service answers busy for is put at the end and asked again when the others are done, at most
// three times with 600 seconds between; then its step fails by name. One run runs at a time.

// What the Activity log calls a run: one the schedule started, and one of "Back up now".
const (
	WhatNightlyBackup = "Nightly backup"
	WhatBackup        = "Backup"
)

const (
	// maxBusyAsks is how often an account that is busy is asked again after its first time.
	maxBusyAsks = 3
	busyPause   = 600 * time.Second
	// sendBusyPause and maxSendTries bound how long a send waits for another transfer, such as a
	// check on 038, to end.
	sendBusyPause = 10 * time.Second
	maxSendTries  = 60
)

// ErrRunRuns refuses a run while another runs.
var ErrRunRuns = errors.New("A backup of the server is running. Try again when it has ended.")

// plannedRun is what a run is to do, fixed when it starts.
type plannedRun struct {
	number    int64
	name      string
	storage   Storage
	usernames []string
}

func (plan plannedRun) sendsFiles() bool {
	return plan.storage.Kind == KindSFTP
}

// steps are the phrases of the run's Activity entry: per account its backup and, with an SFTP
// storage, its send.
func (plan plannedRun) steps() []string {
	var phrases []string
	for _, username := range plan.usernames {
		phrases = append(phrases, "Back up "+username)
		if plan.sendsFiles() {
			phrases = append(phrases, "Send "+username+" to "+plan.storage.Name)
		}
	}
	return phrases
}

// backupPosition is the place of an account's backup among the steps, the send's the one after.
func (plan plannedRun) backupPosition(username string) int {
	stride := 1
	if plan.sendsFiles() {
		stride = 2
	}
	return slices.Index(plan.usernames, username) * stride
}

// Start starts a run in the background, to the storage the schedule names. startedBy is who the
// row says started it and isScheduled whether the schedule did; watcher writes its Activity entry.
func (service *Service) Start(ctx context.Context, startedBy string, isScheduled bool, watcher Watcher) error {
	var plan plannedRun
	err := service.alone(ctx, func(ctx context.Context) error {
		isRunning, err := service.isRunRunning(ctx)
		if err != nil {
			return err
		}
		if isRunning {
			return ErrRunRuns
		}
		if plan, err = service.plan(ctx); err != nil {
			return err
		}
		started := service.now()
		plan.name = backuprules.RunName(started)
		if plan.number, err = service.insertRun(ctx, plan, started, startedBy, isScheduled); err != nil {
			return err
		}
		watcher.Begin(ctx, "", plan.steps())
		if _, err := service.database.ExecContext(ctx, "UPDATE backup_runs SET entry = ? WHERE number = ?", watcher.Entry(), plan.number); err != nil {
			log.Printf("note the Activity entry of run %d of the server's backups: %v", plan.number, err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	service.running.Add(1)
	go service.carryOut(context.WithoutCancel(ctx), plan, isScheduled, watcher)
	return nil
}

// insertRun stores the row of a run that starts and returns its number. A run that started in
// the same second has the name already and refuses this one.
func (service *Service) insertRun(ctx context.Context, plan plannedRun, started time.Time, startedBy string, isScheduled bool) (int64, error) {
	const statement = `INSERT INTO backup_runs (run, scheduled, started, ended, started_by, storage, state, domains, databases, bytes, entry)
		VALUES (?, ?, ?, 0, ?, ?, ?, 0, 0, 0, 0) ON CONFLICT (run) DO NOTHING`
	inserted, err := service.database.ExecContext(ctx, statement, plan.name, isScheduled, started.UnixNano(), startedBy, plan.storage.Number, RunRunning)
	if err != nil {
		return 0, fmt.Errorf("store run %s of the server's backups: %w", plan.name, err)
	}
	count, err := inserted.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store run %s of the server's backups: %w", plan.name, err)
	}
	if count == 0 {
		return 0, ErrRunRuns
	}
	return inserted.LastInsertId()
}

// plan reads the storage the schedule names and the finished accounts by their usernames.
func (service *Service) plan(ctx context.Context) (plannedRun, error) {
	storages, err := service.All(ctx)
	if err != nil {
		return plannedRun{}, err
	}
	number := service.ScheduleNow().Storage
	position := slices.IndexFunc(storages, func(storage Storage) bool { return storage.Number == number })
	if position < 0 {
		return plannedRun{}, fmt.Errorf("the schedule names backup storage %d, which is not there", number)
	}
	all, err := service.accounts.All(ctx)
	if err != nil {
		return plannedRun{}, err
	}
	plan := plannedRun{storage: storages[position]}
	for _, account := range all {
		if !account.NotFinished {
			plan.usernames = append(plan.usernames, account.Username)
		}
	}
	return plan, nil
}

// stepEnd is how one account's step ended.
type stepEnd int

const (
	stepEndedWell stepEnd = iota
	stepFailed
	stepBusy
	runStopped
)

// runTotals is what the run did so far.
type runTotals struct {
	hasFailed bool
	isStopped bool
}

// carryOut backs up each account, asks the busy ones again, stores how the run ended and, after
// a scheduled run, deletes what is not kept.
func (service *Service) carryOut(ctx context.Context, plan plannedRun, isScheduled bool, watcher Watcher) {
	defer service.running.Done()
	var totals runTotals
	waiting := plan.usernames
	for asked := 0; len(waiting) > 0 && !totals.isStopped; asked++ {
		if asked > 0 {
			time.Sleep(service.busyPause)
		}
		var busy []string
		for _, username := range waiting {
			switch service.backUpAccount(ctx, plan, username, watcher, asked == maxBusyAsks) {
			case stepFailed:
				totals.hasFailed = true
			case stepBusy:
				busy = append(busy, username)
			case runStopped:
				totals.isStopped = true
			}
			if totals.isStopped {
				break
			}
		}
		waiting = busy
	}
	service.endRun(ctx, plan, totals, watcher)
	if isScheduled {
		service.keepAfterScheduledRun(ctx)
	}
}

// backUpAccount runs the steps of one account: its backup into the run and, with an SFTP
// storage, its send. isLastAsk says a busy answer now fails the step.
func (service *Service) backUpAccount(ctx context.Context, plan plannedRun, username string, watcher Watcher, isLastAsk bool) stepEnd {
	position := plan.backupPosition(username)
	if !watcher.StepStarts(ctx, position) {
		return runStopped
	}
	backup, err := service.accountBackups.BackUpForRun(ctx, username, plan.name, func() bool { return watcher.IsStopAsked(ctx) })
	switch {
	case errors.Is(err, backups.ErrBusy) && !isLastAsk:
		watcher.StepEnded(ctx, position, []string{"Another backup or restore of " + username + " runs; it is asked again at the end of the run."}, false)
		return stepBusy
	case errors.Is(err, backups.ErrBusy):
		watcher.StepEnded(ctx, position, []string{"Another backup or restore of " + username + " was still running."}, true)
		return stepFailed
	case err != nil:
		watcher.StepEnded(ctx, position, backup.Output, true)
		log.Printf("the backup of %s for run %s: %v", username, plan.name, err)
		if watcher.IsStopAsked(ctx) {
			return runStopped
		}
		return stepFailed
	}
	output := backup.Output
	if backup.IsWithoutDatabases {
		output = append(output, "The databases of "+username+" are not in the backup: the account is kept out and its database users are locked.")
	}
	watcher.StepEnded(ctx, position, output, false)
	if err := service.noteFile(ctx, plan.number, username, backup); err != nil {
		log.Print(err)
	}
	if !plan.sendsFiles() {
		return stepEndedWell
	}
	return service.sendAccount(ctx, plan, username, watcher)
}

// noteFile stores the run's file of an account, lying on this server, and adds it to the sums.
func (service *Service) noteFile(ctx context.Context, run int64, username string, backup backups.RunBackup) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("note the file of %s in run %d: %w", username, run, err)
	}
	defer transaction.Rollback()
	const file = "INSERT INTO backup_run_files (run, username, bytes, storage) VALUES (?, ?, ?, 1)"
	if _, err := transaction.ExecContext(ctx, file, run, username, backup.Result.Size); err != nil {
		return fmt.Errorf("note the file of %s in run %d: %w", username, run, err)
	}
	const sums = "UPDATE backup_runs SET domains = domains + ?, databases = databases + ?, bytes = bytes + ? WHERE number = ?"
	if _, err := transaction.ExecContext(ctx, sums, backup.Domains, backup.Databases, backup.Result.Size, run); err != nil {
		return fmt.Errorf("add the file of %s to run %d: %w", username, run, err)
	}
	return transaction.Commit()
}

// sendAccount sends the run's file of an account to the storage. One whose send failed stays on
// this server and is named; the later accounts are still tried.
func (service *Service) sendAccount(ctx context.Context, plan plannedRun, username string, watcher Watcher) stepEnd {
	position := plan.backupPosition(username) + 1
	if !watcher.StepStarts(ctx, position) {
		return runStopped
	}
	fields := rootapi.SendBackupFields{StorageFields: plan.storage.transferFields(), Run: plan.name, Username: username}
	output, err := service.sendWhenFree(ctx, fields)
	if err != nil {
		output = append(output, fmt.Sprintf("The file of %s stays on this server: %v", username, err))
		watcher.StepEnded(ctx, position, output, true)
		return stepFailed
	}
	watcher.StepEnded(ctx, position, output, false)
	const statement = "UPDATE backup_run_files SET storage = ? WHERE run = ? AND username = ?"
	if _, err := service.database.ExecContext(ctx, statement, plan.storage.Number, plan.number, username); err != nil {
		log.Printf("note the send of %s in run %d: %v", username, plan.number, err)
	}
	return stepEndedWell
}

// sendWhenFree sends, and while another transfer runs asks again every sendBusyPause.
func (service *Service) sendWhenFree(ctx context.Context, fields rootapi.SendBackupFields) ([]string, error) {
	for tries := 1; ; tries++ {
		output, err := service.rootService.SendBackup(ctx, fields)
		if !isRefusedWith(err, rootapi.CodeBusy) || tries == maxSendTries {
			return output, err
		}
		time.Sleep(service.sendBusyPause)
	}
}

// endRun stores how the run ended and ends its entry.
func (service *Service) endRun(ctx context.Context, plan plannedRun, totals runTotals, watcher Watcher) {
	state := RunComplete
	switch {
	case totals.isStopped:
		state = RunStopped
		watcher.EndStopped(ctx)
	case totals.hasFailed:
		state = RunFailed
		watcher.End(ctx, true)
	default:
		watcher.End(ctx, false)
	}
	const statement = "UPDATE backup_runs SET state = ?, ended = ? WHERE number = ?"
	if _, err := service.database.ExecContext(ctx, statement, state, service.now().UnixNano(), plan.number); err != nil {
		log.Printf("store the end of run %d of the server's backups: %v", plan.number, err)
	}
}
