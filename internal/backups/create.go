package backups

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// The steps of a backup's Activity entry.
const (
	StepReadSettings = "Read settings"
	StepWriteBackup  = "Write backup"
)

const (
	positionReadSettings = iota
	positionWriteBackup
)

var errNoPartTicked = &accounts.FieldError{Field: FieldParts, Message: "Tick at least one part."}

// Create handles "Create backup": a backup of the session's account with the ticked parts, which
// runs in the background once the root service took it. The watcher writes its Activity entry,
// whose subject is the username. Once the entry is begun every end but busy is the account's last
// result, which the page shows; so a job that failed before the root service took it answers nil
// like one that runs.
func (service *Service) Create(ctx context.Context, session Session, parts []string, watcher Watcher) error {
	owner := session.Account
	actingRole, err := service.actingRole(ctx, session)
	if err != nil {
		return err
	}
	current := service.settings.Current()
	if err := refusalOfSession(actingRole, current.IsOn(settings.ResellersBackUpUsers)); err != nil {
		return err
	}
	ticked, err := tickedParts(parts)
	if err != nil {
		return err
	}
	percent := current.Number(settings.BackupMaxDiskUsagePercent)
	maxBytes, err := maxHomeBytes(owner, actingRole, percent)
	if err != nil {
		return err
	}

	// ponytail: one lock for every account, held while the root service takes the job; a lock per
	// account if many accounts start backups at one moment.
	service.jobs.Lock()
	defer service.jobs.Unlock()
	last, found, err := service.Job(ctx, owner.Username)
	if err != nil {
		return err
	}
	if found && last.State == Running {
		return ErrBusy
	}
	started := service.now()
	// The job's connection to the root service outlives the page's request.
	jobContext := context.WithoutCancel(ctx)
	watcher.Begin(ctx, owner.Username, []string{StepReadSettings, StepWriteBackup})
	run, err := service.startBackup(jobContext, owner.Username, ticked, maxBytes, watcher)
	if errors.Is(err, ErrBusy) {
		return err
	}
	if err != nil {
		return service.storeJob(ctx, owner.Username, Job{Kind: KindBackup, State: stateAfter(err), Started: started, Ended: service.now(), Result: Result{Problem: sentenceFor(err)}})
	}
	if err := service.storeJob(ctx, owner.Username, Job{Kind: KindBackup, State: Running, Started: started}); err != nil {
		return err
	}
	run.percent = percent
	service.running.Add(1)
	go service.finishInBackground(jobContext, owner.Username, started, run, watcher)
	return nil
}

// tickedParts are the ticked parts in the order of the page. A name that is no part, or one
// ticked twice, was not sent by the page.
func tickedParts(parts []string) ([]string, error) {
	if len(parts) == 0 {
		return nil, errNoPartTicked
	}
	for index, part := range parts {
		if !backupfile.IsPart(part) || slices.Contains(parts[:index], part) {
			return nil, accounts.ErrNotAllowed
		}
	}
	return slices.DeleteFunc(slices.Clone(backupfile.Parts), func(part string) bool { return !slices.Contains(parts, part) }), nil
}

// startedBackup is a backup the root service took, with what panel-web still has to send and to
// add to its result.
type startedBackup struct {
	run      BackupRun
	manifest []byte
	// noUser are the databases without a user, which cannot be dumped.
	noUser []rootapi.NotDumped
	// hasDatabases says whether the root service may have opened doors for the job.
	hasDatabases bool
	// databases are the databases the root service was asked to dump.
	databases []string
	// percent is 023's threshold the job was started with, for the sentence of over_threshold.
	percent int
}

// startBackup runs the first step and starts the second. A step that fails ends the entry.
func (service *Service) startBackup(ctx context.Context, username string, parts []string, maxBytes int64, watcher Watcher) (startedBackup, error) {
	if !watcher.StepStarts(ctx, positionReadSettings) {
		return startedBackup{}, errStopped
	}
	fields := rootapi.CreateBackupFields{Username: username, Destination: rootapi.DestinationHome, Parts: parts, MaxHomeBytes: maxBytes}
	started, err := service.writeManifest(ctx, &fields)
	if err != nil {
		watcher.StepEnded(ctx, positionReadSettings, []string{sentenceFor(err)}, true)
		watcher.End(ctx, true)
		return startedBackup{}, err
	}
	watcher.StepEnded(ctx, positionReadSettings, nil, false)
	if !watcher.StepStarts(ctx, positionWriteBackup) {
		return startedBackup{}, errStopped
	}
	started.run, err = service.rootService.StartCreateBackup(ctx, fields)
	if err != nil {
		watcher.StepEnded(ctx, positionWriteBackup, outputOf(err), true)
		watcher.End(ctx, true)
		if isBusy(err) {
			return startedBackup{}, ErrBusy
		}
		return startedBackup{}, err
	}
	return started, nil
}

// writeManifest writes the manifest from panel-web's own tables and fills in the request what the
// root service needs of them: the domains, the pasted certificates and each database's user.
func (service *Service) writeManifest(ctx context.Context, fields *rootapi.CreateBackupFields) (startedBackup, error) {
	manifest := backupfile.Manifest{Version: backupfile.ManifestVersion, Made: service.now(), Username: fields.Username, Parts: fields.Parts}
	domains, pasted, err := service.reader.Domains(ctx, fields.Username)
	if err != nil {
		return startedBackup{}, err
	}
	manifest.Domains, fields.Domains = domains, domains
	if slices.Contains(fields.Parts, backupfile.PartDomainsDirectory) {
		fields.Pasted = pasted
	}
	var started startedBackup
	if slices.Contains(fields.Parts, backupfile.PartDatabases) {
		if manifest.Databases, err = service.reader.Databases(ctx, fields.Username); err != nil {
			return startedBackup{}, err
		}
		fields.Databases, started.noUser = databasesToDump(manifest.Databases)
		started.hasDatabases = len(fields.Databases) > 0
		for _, database := range fields.Databases {
			started.databases = append(started.databases, database.Name)
		}
	}
	if err := service.reader.Rows(ctx, &manifest); err != nil {
		return startedBackup{}, err
	}
	if started.manifest, err = json.Marshal(manifest); err != nil {
		return startedBackup{}, err
	}
	if len(started.manifest) > backupfile.MaxManifestBytes {
		return startedBackup{}, ErrManifestTooLarge
	}
	return started, nil
}

// databasesToDump gives each database the first of its users by name to dump it as; one without
// a user cannot be dumped.
func databasesToDump(databases []backupfile.Database) (toDump []rootapi.BackupDatabase, noUser []rootapi.NotDumped) {
	toDump = []rootapi.BackupDatabase{}
	for _, database := range databases {
		if len(database.Users) == 0 {
			noUser = append(noUser, rootapi.NotDumped{Database: database.Name, Reason: rootapi.NoDatabaseUser})
			continue
		}
		toDump = append(toDump, rootapi.BackupDatabase{Name: database.Name, User: database.Users[0]})
	}
	return toDump, noUser
}
