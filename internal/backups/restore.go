package backups

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

// The steps of a restore's Activity entry.
const (
	StepReadBackup       = "Read backup"
	StepRestoreSettings  = "Restore settings"
	StepRestoreFiles     = "Restore files and databases"
	StepRestorePasswords = "Restore passwords and certificates"
)

const (
	positionReadBackup = iota
	positionRestoreSettings
	positionRestoreFiles
	positionRestorePasswords
)

var restoreSteps = []string{StepReadBackup, StepRestoreSettings, StepRestoreFiles, StepRestorePasswords}

var errNoTickedPartInBackup = errors.New("None of the ticked parts is in this backup.")

// RestoreSummary is what a restore did, as far as it came: the domains of the backup it skipped,
// the rows of each part, what the root service wrote and put back, and the domains whose stored
// certificate the panel could not serve.
type RestoreSummary struct {
	SkippedDomains []string                `json:"skipped_domains,omitzero"`
	Settings       []PartOutcome           `json:"settings,omitzero"`
	Written        *rootapi.RestoredFiles  `json:"written,omitzero"`
	Secrets        rootapi.RestoredSecrets `json:"secrets,omitzero"`
	NotServed      []string                `json:"not_served,omitzero"`
}

// Manifest reads the manifest of a backup of the account's folder of backups, for 112: a file
// that is none is backupfile.ErrNotBackup, one made for another account a
// backupfile.ForeignBackupError.
func (service *Service) Manifest(ctx context.Context, username, file string) (backupfile.Manifest, error) {
	encoded, err := service.rootService.ReadBackupManifest(ctx, rootapi.BackupFileFields{Username: username, File: file})
	if isRefusedWith(err, rootapi.CodeNotBackup) || isRefusedWith(err, rootapi.CodeTooLarge) {
		return backupfile.Manifest{}, backupfile.ErrNotBackup
	}
	if err != nil {
		return backupfile.Manifest{}, err
	}
	return backupfile.ReadManifest(encoded, username)
}

// Restore handles "Restore selected items": the ticked parts of a backup of the session's account
// put back into the account, in the background. Like Create, once the entry is begun every end
// but busy is the account's last result.
func (service *Service) Restore(ctx context.Context, session Session, file string, parts []string, watcher Watcher, settings Settings) error {
	if err := service.CheckSession(ctx, session); err != nil {
		return err
	}
	ticked, err := tickedParts(parts)
	if err != nil {
		return err
	}
	owner := session.Account
	service.jobs.Lock()
	defer service.jobs.Unlock()
	last, found, err := service.Job(ctx, owner.Username)
	if err != nil {
		return err
	}
	if found && last.State == Running {
		return ErrBusy
	}
	restoring := &restoring{owner: owner, file: file, ticked: ticked, started: service.now(), watcher: watcher, settings: settings}
	watcher.Begin(ctx, owner.Username, restoreSteps)
	if err := service.storeJob(ctx, owner.Username, Job{Kind: KindRestore, State: Running, Started: restoring.started, File: file}); err != nil {
		return err
	}
	service.running.Add(1)
	go service.restoreInBackground(context.WithoutCancel(ctx), restoring)
	return nil
}

// restoring is one restore while it runs: what it was asked for, what it found on the way, and
// what it did so far.
type restoring struct {
	owner    accounts.Account
	file     string
	ticked   []string
	started  time.Time
	watcher  Watcher
	settings Settings

	// parts are the ticked parts the manifest names; domains the backup's domains that are
	// finished domains of the account now.
	parts   []string
	domains []string
	summary RestoreSummary
}

func (restoring *restoring) has(part string) bool {
	return slices.Contains(restoring.parts, part)
}

func (service *Service) restoreInBackground(ctx context.Context, restoring *restoring) {
	defer service.running.Done()
	err := service.runRestore(ctx, restoring)
	job := Job{
		Kind: KindRestore, State: stateAfter(err), Started: restoring.started, Ended: service.now(), File: restoring.file,
		Result: Result{Restore: restoring.summary},
	}
	if err != nil {
		log.Printf("the restore of %s: %v", restoring.owner.Username, err)
		job.Result.Problem = restoreSentenceFor(err)
	}
	if err := service.storeJob(ctx, restoring.owner.Username, job); err != nil {
		log.Print(err)
	}
}

// runRestore runs the four steps; a step that fails or is stopped ends the entry.
func (service *Service) runRestore(ctx context.Context, restoring *restoring) error {
	watcher := restoring.watcher
	var manifest backupfile.Manifest
	err := inStep(ctx, watcher, positionReadBackup, func() ([]string, error) {
		var err error
		manifest, err = service.readBackup(ctx, restoring)
		return []string{fmt.Sprintf("read backups/%q", restoring.file)}, err
	})
	if err != nil {
		return err
	}
	err = inStep(ctx, watcher, positionRestoreSettings, func() ([]string, error) {
		err := service.restoreSettings(ctx, restoring, manifest)
		return settingsLines(restoring.summary.Settings), err
	})
	if err != nil {
		return err
	}
	var result rootapi.RestoreResult
	err = inStep(ctx, watcher, positionRestoreFiles, func() ([]string, error) {
		var output []string
		var err error
		result, output, err = service.restoreFiles(ctx, restoring, manifest)
		return output, err
	})
	if err != nil {
		return err
	}
	err = inStep(ctx, watcher, positionRestorePasswords, func() ([]string, error) {
		service.serveRestoredCertificates(ctx, restoring, result.Secrets.Certificates)
		return secretsLines(restoring.summary.Secrets, restoring.summary.NotServed), nil
	})
	if err != nil {
		return err
	}
	watcher.End(ctx, false)
	return nil
}

// inStep runs one step of the entry: it starts it unless an admin asked the job to stop, and ends
// it with its output, or failed with the sentence of its error, which ends the entry.
func inStep(ctx context.Context, watcher Watcher, position int, work func() ([]string, error)) error {
	if !watcher.StepStarts(ctx, position) {
		return errStopped
	}
	output, err := work()
	if err == nil {
		watcher.StepEnded(ctx, position, output, false)
		return nil
	}
	watcher.StepEnded(ctx, position, append(output, restoreSentenceFor(err)), true)
	if errors.Is(err, errStopped) {
		watcher.EndStopped(ctx)
	} else {
		watcher.End(ctx, true)
	}
	return err
}

// readBackup reads the manifest and decides what the restore works on: the ticked parts the
// manifest names, and the backup's domains that are finished domains of the account now. The
// others are skipped with everything under them.
func (service *Service) readBackup(ctx context.Context, restoring *restoring) (backupfile.Manifest, error) {
	manifest, err := service.Manifest(ctx, restoring.owner.Username, restoring.file)
	if err != nil {
		return backupfile.Manifest{}, err
	}
	known := manifest.KnownParts()
	restoring.parts = slices.DeleteFunc(slices.Clone(restoring.ticked), func(part string) bool { return !slices.Contains(known, part) })
	if len(restoring.parts) == 0 {
		return backupfile.Manifest{}, errNoTickedPartInBackup
	}
	current, _, err := service.reader.Domains(ctx, restoring.owner.Username)
	if err != nil {
		return backupfile.Manifest{}, err
	}
	for _, domain := range manifest.Domains {
		if slices.Contains(current, domain) {
			restoring.domains = append(restoring.domains, domain)
		} else {
			restoring.summary.SkippedDomains = append(restoring.summary.SkippedDomains, domain)
		}
	}
	return manifest, nil
}

// restoreFiles is restore_backup with what the root service checks itself: the domains, the
// databases of the backup that are the account's now, each with its first user, and the parts.
func (service *Service) restoreFiles(ctx context.Context, restoring *restoring, manifest backupfile.Manifest) (rootapi.RestoreResult, []string, error) {
	username := restoring.owner.Username
	fields := rootapi.RestoreBackupFields{Username: username, File: restoring.file, Parts: restoring.parts, Domains: restoring.domains, Databases: []rootapi.BackupDatabase{}}
	var noUser []rootapi.NotDumped
	if restoring.has(backupfile.PartDatabases) {
		current, err := service.reader.Databases(ctx, username)
		if err != nil {
			return rootapi.RestoreResult{}, nil, err
		}
		inBackup := slices.DeleteFunc(current, func(database backupfile.Database) bool {
			return !slices.ContainsFunc(manifest.Databases, func(backedUp backupfile.Database) bool { return backedUp.Name == database.Name })
		})
		fields.Databases, noUser = databasesToDump(inBackup)
	}
	run, err := service.rootService.StartRestoreBackup(ctx, fields)
	if isBusy(err) {
		return rootapi.RestoreResult{}, nil, ErrBusy
	}
	if err != nil {
		return rootapi.RestoreResult{}, nil, err
	}
	result, output, err := run.FinishRestore(ctx, func(rootapi.BackupProgress) error {
		if restoring.watcher.IsStopAsked(ctx) {
			return errStopped
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopped) && !isAnswer(err) && len(fields.Databases) > 0 {
		service.closeDoorsUntilAnswered(ctx, username)
	}
	if err != nil {
		return rootapi.RestoreResult{}, output, err
	}
	for _, database := range noUser {
		result.Written.Databases = append(result.Written.Databases, rootapi.DatabaseImport{Database: database.Database, Problem: database.Reason})
	}
	restoring.summary.Written, restoring.summary.Secrets = &result.Written, result.Secrets
	return result, append(output, writtenLines(result.Written)...), nil
}

// serveRestoredCertificates has each domain whose pair or request the root service stored
// follow it, as after a paste.
func (service *Service) serveRestoredCertificates(ctx context.Context, restoring *restoring, certificates []rootapi.RestoredCertificate) {
	for _, certificate := range certificates {
		if !slices.Contains(restoring.domains, certificate.Domain) {
			continue
		}
		if err := restoring.settings.Certificate(ctx, certificate); err != nil {
			log.Printf("the restored certificate of %s is not served: %v", certificate.Domain, err)
			restoring.summary.NotServed = append(restoring.summary.NotServed, certificate.Domain)
		}
	}
}

func isRefusedWith(err error, code string) bool {
	var refused *rootapi.RefusedError
	return errors.As(err, &refused) && refused.Reason == code
}

// The sentences of a restore that did not end well, where they differ from a backup's.
const (
	restoreStoppedSentence  = "The restore was stopped."
	restoreEndedSentence    = "The restore was ended: it sent no progress for 120 seconds, or ran longer than 6 hours."
	restoreNotTakenSentence = "The root service did not accept the restore."
)

func restoreSentenceFor(err error) string {
	var foreign backupfile.ForeignBackupError
	switch {
	case errors.Is(err, errStopped):
		return restoreStoppedSentence
	case isRefusedWith(err, rootapi.CodeStopped):
		return restoreEndedSentence
	case isRefusedWith(err, rootapi.CodeNotBackup), errors.Is(err, backupfile.ErrNotBackup):
		return backupfile.ErrNotBackup.Error()
	case errors.As(err, &foreign), errors.Is(err, errNoTickedPartInBackup):
		return err.Error()
	}
	if sentence := sentenceFor(err); sentence != notTakenSentence {
		return sentence
	}
	return restoreNotTakenSentence
}
