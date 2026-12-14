package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net"
	"slices"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// export_database and import_database: one database dumped into the account's folder of backups,
// or a file of its home imported into it, by the account-work copy as the account. Each is a long
// job with the door of one database user (doors.go): under the one-operation lock the root
// service opens it and starts the copy, and takes the lock again only to close it.

var (
	errPathWithExport = errors.New("an export takes no path")
	errNotImportable  = errors.New("the file's name does not end in .sql or .sql.gz")
	// errNoDatabaseServer and errNoDoorUser refuse a job whose database cannot be signed in to.
	errNoDatabaseServer = withCode(rootapi.CodeUnreachable, errors.New(databaseServerNotInstalled))
	errNoDoorUser       = withCode(rootapi.CodeMissing, errors.New(rootapi.NoDatabaseUser))
)

// checkedDatabaseJob is a request for an export or an import whose fields passed their rules. Its
// database is the one database of a backup of the part databases, which is what the doors take.
type checkedDatabaseJob struct {
	operation rootapi.Operation
	fields    rootapi.DatabaseJobFields
	backup    checkedBackup
}

// serveDatabaseJob holds the conversation of export_database or import_database and returns its
// last answer.
func (server *Server) serveDatabaseJob(conn *net.UnixConn, request rootapi.Request) rootapi.Answer {
	job := server.newJob()
	checked, err := server.checkDatabaseJobRequest(job, request)
	if err != nil {
		server.logger.Printf("%q %q %q: refused: %q", request.Operation, checked.fields.Username, checked.fields.Database, err)
		return refusalOf(job, err)
	}
	username := checked.fields.Username
	if !server.longJobRoom.take(username) {
		server.logger.Printf("%q %q: refused: busy", request.Operation, username)
		return refusal(errBusy)
	}
	defer server.longJobRoom.give(username)
	talk := newLongJobTalk(conn, server.longJobSilence, server.longJobLimit)
	result, err := server.runDatabaseJob(job, checked, talk)
	if err != nil {
		server.logger.Printf("%q %q %q: failed: %q", request.Operation, username, checked.fields.Database, err)
		return refusalOf(job, err)
	}
	server.logger.Printf("%q %q %q: ok", request.Operation, username, checked.fields.Database)
	encoded, err := json.Marshal(result)
	if err != nil {
		return refusalOf(job, err)
	}
	return rootapi.Answer{OK: true, Output: job.output, Result: encoded}
}

// checkDatabaseJobRequest checks the account, the database and its user as a backup's, and for
// an import the path.
func (server *Server) checkDatabaseJobRequest(job *job, request rootapi.Request) (checkedDatabaseJob, error) {
	fields, err := readFields[rootapi.DatabaseJobFields](request.Fields)
	if err != nil {
		return checkedDatabaseJob{}, err
	}
	checked := checkedDatabaseJob{operation: request.Operation, fields: fields}
	if err := checkDatabaseJobPath(request.Operation, fields.Path); err != nil {
		return checked, withCode(rootapi.CodeInvalid, err)
	}
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	asBackup := rootapi.CreateBackupFields{
		Username: fields.Username, Parts: []string{backupfile.PartDatabases},
		Databases: []rootapi.BackupDatabase{{Name: fields.Database, User: fields.User}},
	}
	checked.backup, err = job.checkBackup(asBackup)
	checked.backup.username = fields.Username
	return checked, err
}

// checkDatabaseJobPath takes no path for an export, and for an import a path of the home whose
// name ends as an import's must.
func checkDatabaseJobPath(operation rootapi.Operation, path string) error {
	if operation == rootapi.ExportDatabase {
		if path != "" {
			return errPathWithExport
		}
		return nil
	}
	if err := filerules.CheckPath(path); err != nil {
		return err
	}
	if !backuprules.IsImportable(path) {
		return errNotImportable
	}
	return nil
}

// runDatabaseJob starts the copy, follows it to its end and closes the door. An export is taken
// at once; an import once the copy has opened its file (relayDatabaseJob).
func (server *Server) runDatabaseJob(job *job, checked checkedDatabaseJob, talk *longJobTalk) (rootapi.DatabaseJobResult, error) {
	if checked.operation == rootapi.ExportDatabase {
		if err := talk.writeClient(rootapi.Answer{OK: true}); err != nil {
			return rootapi.DatabaseJobResult{}, err
		}
	}
	started, err := server.startDatabaseCopy(job, checked)
	if err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	result, err := talk.relayDatabaseJob(started, checked)
	if started.homeCopy.end(server.killGrace) {
		server.logger.Printf("%q %q: the copy did not end when its input closed and was killed", checked.operation, checked.fields.Username)
	}
	server.closeDoorsAfter(job, checked.operation, checked.fields.Username, started.usable)
	if err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	sayDatabaseJobResult(job, checked, result)
	return result, nil
}

// startDatabaseCopy does the root part before the copy, under the lock: the user's door, and the
// copy. A database whose user cannot open a door is refused.
func (server *Server) startDatabaseCopy(job *job, checked checkedDatabaseJob) (startedBackup, error) {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	var started startedBackup
	hashes, err := job.chooseDatabases(checked.backup, &started)
	if err != nil {
		return startedBackup{}, err
	}
	if !started.hasDoors {
		return startedBackup{}, errNoDatabaseServer
	}
	if len(started.usable) == 0 {
		return startedBackup{}, errNoDoorUser
	}
	encoded, err := json.Marshal(checked.fields)
	if err != nil {
		return startedBackup{}, err
	}
	account := checked.backup.account
	started.task = rootapi.HomeTask{Uid: account.Uid, Home: job.path(account.Home), Operation: checked.operation, Fields: encoded}
	return started, server.startCopyWithDoors(job, checked.backup, hashes, &started)
}

// relayDatabaseJob gives the copy its task, passes its progress on to panel-web and returns its
// result, checked against the request.
func (talk *longJobTalk) relayDatabaseJob(started startedBackup, checked checkedDatabaseJob) (rootapi.DatabaseJobResult, error) {
	copyLines := talk.copyTalkOf(started.homeCopy)
	if err := copyLines.write(started.task); err != nil {
		return rootapi.DatabaseJobResult{}, withCode(rootapi.CodeFailed, err)
	}
	if checked.operation == rootapi.ImportDatabase {
		if err := talk.takeOnceTheFileOpens(copyLines, databaseNamesOf(started.usable)); err != nil {
			return rootapi.DatabaseJobResult{}, err
		}
	}
	line, err := talk.relayProgress(copyLines, databaseNamesOf(started.usable), nil)
	if err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	answer, err := copyAnswerOf(line)
	if err != nil || answer.End {
		return rootapi.DatabaseJobResult{}, errCopyBackupLine
	}
	if !answer.OK {
		return rootapi.DatabaseJobResult{}, withCode(answer.Error, errors.New("the copy answered "+answer.Error))
	}
	result, err := readDatabaseJobResult(answer.Result, checked)
	if err != nil {
		return rootapi.DatabaseJobResult{}, withCode(rootapi.CodeFailed, err)
	}
	return result, nil
}

// fileRefusals are the copy's answers to an import's path that names no regular file of the
// home the account can open.
var fileRefusals = []string{rootapi.CodeMissing, rootapi.CodeNotFile, rootapi.CodeNotFolder, rootapi.CodeOutside, rootapi.CodeDenied}

// takeOnceTheFileOpens answers panel-web that the import is taken when the copy's first line says
// that the file opened. A refusal of the file comes instead of that answer, as invalid, so that
// the form can show it as it shows a path that breaks the rule.
func (talk *longJobTalk) takeOnceTheFileOpens(copyLines *copyTalk, databases []string) error {
	line, err := copyLines.read()
	if err != nil {
		return err
	}
	if line.IsProgress() {
		if !fitsRequest(*line.Progress, databases) {
			return errCopyProgress
		}
		return talk.writeClient(rootapi.Answer{OK: true})
	}
	answer, err := copyAnswerOf(line)
	if err != nil || answer.OK {
		return errCopyBackupLine
	}
	refusal := errors.New("the copy could not open the file: " + answer.Error)
	if slices.Contains(fileRefusals, answer.Error) {
		return withCode(rootapi.CodeInvalid, refusal)
	}
	return withCode(answer.Error, refusal)
}

// readDatabaseJobResult takes the copy's result only in its form: an export names a file of the
// export's form with a size, or a problem and no file; an import names no file; the problem is
// written as a page shows text from outside.
func readDatabaseJobResult(raw jsontext.Value, checked checkedDatabaseJob) (rootapi.DatabaseJobResult, error) {
	var result rootapi.DatabaseJobResult
	if err := json.Unmarshal(raw, &result, json.RejectUnknownMembers(true)); err != nil {
		return rootapi.DatabaseJobResult{}, err
	}
	hasNoFile := result.File == "" && result.Size == 0
	isExportFile := backuprules.IsExportOf(checked.fields.Database, result.File) && result.Size >= 0 && result.Problem == ""
	fits := hasNoFile
	if checked.operation == rootapi.ExportDatabase {
		fits = isExportFile || hasNoFile && result.Problem != ""
	}
	if !fits {
		return rootapi.DatabaseJobResult{}, errCopyResult
	}
	result.Problem = backuprules.ShownLine(result.Problem)
	return result, nil
}

// sayDatabaseJobResult writes what the job did into the output for its Activity entry. The line a
// program stopped with is the account's own SQL and the server's answer to it, so it is left
// out; the path is text the account chose and is quoted.
func sayDatabaseJobResult(job *job, checked checkedDatabaseJob, result rootapi.DatabaseJobResult) {
	database := checked.fields.Database
	switch {
	case checked.operation == rootapi.ImportDatabase && result.Problem != "":
		job.say("the import of %q into the database %s stopped", checked.fields.Path, database)
	case checked.operation == rootapi.ImportDatabase:
		job.say("imported %q into the database %s", checked.fields.Path, database)
	case result.Problem != "":
		job.say("the dump of the database %s stopped", database)
	default:
		job.say("exported the database %s to backups/%q, %d bytes", database, result.File, result.Size)
	}
}
