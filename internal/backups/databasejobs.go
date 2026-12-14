package backups

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/filerules"
	"serverpanel/internal/files"
	"serverpanel/internal/rootapi"
)

// Export and Import of 109: one database dumped into the account's folder of backups, or a file
// of its home imported into it, each a long job of the account with one step, signed in as the
// first of the database's users by name. Like a backup they answer the form at once and the page
// shows the job's row.

// The one step of an export's and an import's Activity entry.
const (
	StepWriteExport = "Write export"
	StepImportFile  = "Import file"
)

// FieldPath is the form field of the file an import reads, as accounts.FieldError.Field carries it.
const FieldPath = "path"

var (
	// ErrNoDatabaseUser refuses an export or an import of a database without a user to sign in as.
	ErrNoDatabaseUser = errors.New(rootapi.NoDatabaseUser)
	errNotImportable  = &accounts.FieldError{Field: FieldPath, Message: "Name a file in your home folder whose name ends in .sql or .sql.gz."}
)

// databaseJob is an export or an import as it was asked for.
type databaseJob struct {
	kind   Kind
	fields rootapi.DatabaseJobFields
}

func (asked databaseJob) step() string {
	if asked.kind == KindExport {
		return StepWriteExport
	}
	return StepImportFile
}

// Export handles "Export": the database of the session's account dumped into its folder of
// backups in the background. The watcher writes its Activity entry, whose subject is the
// database. Once the entry is begun every end but busy is the account's last result, as with
// Create.
func (service *Service) Export(ctx context.Context, session Session, database string, watcher Watcher) error {
	asked := databaseJob{kind: KindExport, fields: rootapi.DatabaseJobFields{Username: session.Account.Username, Database: database}}
	return service.startDatabaseJob(ctx, session, asked, watcher)
}

// Import handles Import: the file at path in the home of the session's account imported into the
// database in the background, as Export runs.
func (service *Service) Import(ctx context.Context, session Session, database, path string, watcher Watcher) error {
	if path == "" || filerules.CheckPath(path) != nil || !backuprules.IsImportable(path) {
		return errNotImportable
	}
	asked := databaseJob{kind: KindImport, fields: rootapi.DatabaseJobFields{Username: session.Account.Username, Database: database, Path: path}}
	return service.startDatabaseJob(ctx, session, asked, watcher)
}

func (service *Service) startDatabaseJob(ctx context.Context, session Session, asked databaseJob, watcher Watcher) error {
	if err := service.CheckSession(ctx, session); err != nil {
		return err
	}
	username := session.Account.Username
	user, err := service.firstUserOf(ctx, username, asked.fields.Database)
	if err != nil {
		return err
	}
	asked.fields.User = user

	service.jobs.Lock()
	defer service.jobs.Unlock()
	last, found, err := service.Job(ctx, username)
	if err != nil {
		return err
	}
	if found && last.State == Running {
		return ErrBusy
	}
	started := service.now()
	job := Job{Kind: asked.kind, Started: started, File: asked.fields.Path, Result: Result{Database: asked.fields.Database}}
	// The job's connection to the root service outlives the page's request.
	jobContext := context.WithoutCancel(ctx)
	watcher.Begin(ctx, asked.fields.Database, []string{asked.step()})
	run, err := service.startDatabaseRun(jobContext, asked, watcher)
	if errors.Is(err, ErrBusy) || errors.Is(err, errNotImportable) {
		return err
	}
	if err != nil {
		if asked.kind == KindImport && !errors.Is(err, errStopped) && !isAnswer(err) {
			// An import's door opens before the root service's first answer.
			service.running.Go(func() { service.closeDoorsUntilAnswered(jobContext, username) })
		}
		job.State, job.Ended, job.Result.Problem = stateAfter(err), service.now(), databaseJobSentence(asked.kind, err)
		return service.storeJob(ctx, username, job)
	}
	job.State = Running
	if err := service.storeJob(ctx, username, job); err != nil {
		return err
	}
	service.running.Add(1)
	go service.finishDatabaseJob(jobContext, asked, job, run, watcher)
	return nil
}

// firstUserOf is the first by name of the finished users of a finished database of the account.
// Any other database was not offered by the page.
func (service *Service) firstUserOf(ctx context.Context, username, database string) (string, error) {
	databases, err := service.reader.Databases(ctx, username)
	if err != nil {
		return "", err
	}
	index := slices.IndexFunc(databases, func(each backupfile.Database) bool { return each.Name == database })
	if index < 0 {
		return "", accounts.ErrNotAllowed
	}
	if len(databases[index].Users) == 0 {
		return "", ErrNoDatabaseUser
	}
	return databases[index].Users[0], nil
}

// startDatabaseRun starts the entry's one step and the job. A start that fails ends the entry.
func (service *Service) startDatabaseRun(ctx context.Context, asked databaseJob, watcher Watcher) (DatabaseJobRun, error) {
	if !watcher.StepStarts(ctx, 0) {
		watcher.EndStopped(ctx)
		return nil, errStopped
	}
	start := service.rootService.StartImportDatabase
	if asked.kind == KindExport {
		start = service.rootService.StartExportDatabase
	}
	run, err := start(ctx, asked.fields)
	if err == nil {
		return run, nil
	}
	watcher.StepEnded(ctx, 0, []string{databaseJobSentence(asked.kind, err)}, true)
	watcher.End(ctx, true)
	if isBusy(err) {
		return nil, ErrBusy
	}
	// The root service answers an import's path that names no file the account can open with
	// invalid before it takes the job, so the form shows it as a path that breaks the rule.
	if asked.kind == KindImport && isRefusedWith(err, rootapi.CodeInvalid) {
		return nil, errNotImportable
	}
	return nil, err
}

// finishDatabaseJob follows the job to its end and stores how it ended. An export that ended well
// is the database's last backup.
func (service *Service) finishDatabaseJob(ctx context.Context, asked databaseJob, job Job, run DatabaseJobRun, watcher Watcher) {
	defer service.running.Done()
	result, output, err := run.FinishDatabaseJob(ctx, func(rootapi.BackupProgress) error {
		if watcher.IsStopAsked(ctx) {
			return errStopped
		}
		return nil
	})
	if err != nil && !errors.Is(err, errStopped) && !isAnswer(err) {
		service.closeDoorsUntilAnswered(ctx, asked.fields.Username)
	}
	job.State, job.Ended = stateAfter(err), service.now()
	switch {
	case err != nil:
		log.Printf("the %s of %s: %v", asked.kind, asked.fields.Database, err)
		job.Result.Problem = databaseJobSentence(asked.kind, err)
		output = append(output, job.Result.Problem)
	case result.Problem != "":
		job.State, job.Result.Problem = Failed, stoppedAt(asked.kind)+" "+result.Problem
	case asked.kind == KindExport:
		job.File, job.Result.Export = result.File, result
		if err := service.noteBackedUp(ctx, []string{asked.fields.Database}, job.Ended); err != nil {
			log.Print(err)
		}
	}
	endDatabaseEntry(ctx, watcher, output, job.State)
	if err := service.storeJob(ctx, asked.fields.Username, job); err != nil {
		log.Print(err)
	}
}

// endDatabaseEntry ends the step and the entry as the job ended. The line a program stopped with
// is not in the output: it is the account's own SQL and the server's answer to it.
func endDatabaseEntry(ctx context.Context, watcher Watcher, output []string, state State) {
	watcher.StepEnded(ctx, 0, output, state != Done)
	switch state {
	case Done:
		watcher.End(ctx, false)
	case Stopped:
		watcher.EndStopped(ctx)
	default:
		watcher.End(ctx, true)
	}
}

// stoppedAt begins the problem of an export or an import whose program stopped.
func stoppedAt(kind Kind) string {
	if kind == KindExport {
		return "The export stopped:"
	}
	return "The import stopped:"
}

// databaseJobSentence is what a page and an entry say of an export or an import that ended with
// err, where it differs from a backup.
func databaseJobSentence(kind Kind, err error) string {
	var refused *rootapi.RefusedError
	isExport := kind == KindExport
	theJob := "The import"
	if isExport {
		theJob = "The export"
	}
	switch {
	case errors.Is(err, errStopped):
		return theJob + " was stopped."
	case !errors.As(err, &refused):
		return sentenceFor(err)
	}
	switch refused.Reason {
	case rootapi.CodeStopped:
		return theJob + " was ended: it sent no progress for 120 seconds, or ran longer than 6 hours."
	case rootapi.CodeExists:
		return "There are 99 exports of this database of today already. Delete one or rename it."
	case rootapi.CodeUnreachable:
		return "The database server could not be reached."
	case rootapi.CodeMissing:
		if isExport {
			return rootapi.NoDatabaseUser
		}
		return "The file is not in your home folder, or the database server does not have the database's user."
	case rootapi.CodeNotFile:
		return "This is not a file."
	case rootapi.CodeOutside, rootapi.CodeDenied:
		return "The account cannot read this file."
	case rootapi.CodeInvalid:
		if !isExport {
			return errNotImportable.Message
		}
	case rootapi.CodeBusy, rootapi.CodeLowSpace, rootapi.CodeDiskFull, rootapi.CodeNotFolder:
		return sentenceForCode(refused.Reason)
	}
	return "The root service did not accept " + strings.ToLower(theJob) + "."
}

// databaseJobLines are what 111's and 109's cards say of an export or an import that ended.
func (job Job) databaseJobLines() []string {
	switch {
	case job.State == Running:
		return nil
	case job.State != Done:
		return []string{job.Result.Problem}
	case job.Kind == KindExport:
		return []string{job.Result.Export.File + " was written, " + files.SizeText(job.Result.Export.Size) + "."}
	}
	return []string{"Imported."}
}

// IsAbout says whether the job is an export or an import of the database.
func (job Job) IsAbout(database string) bool {
	return (job.Kind == KindExport || job.Kind == KindImport) && job.Result.Database == database
}
