package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net"
	"slices"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

// restore_backup: the parts of a backup in the account's folder of backups put back into the
// account, a long job as create_backup is. Under the one-operation lock the root service reads
// the names of the mailboxes the restore may write into, opens the doors of the database users
// and starts the copy; the copy restores the files and imports the dumps as the account and
// passes the sealed part up; under the lock again the root service closes the doors and puts back
// what the sealed part holds (putback.go).

var (
	errNoBackupName = errors.New("the file is not named as a backup")
	errCopyEnding   = errors.New("the copy answered with an ending that is none")
)

func checkBackupFileName(name string) error {
	if !backuprules.IsBackupFileName(name) {
		return errNoBackupName
	}
	return nil
}

// checkedRestore is a request for a restore whose fields passed the checks of a backup and whose
// file is named as a backup.
type checkedRestore struct {
	checkedBackup
	file string
}

// serveRestoreBackup holds the conversation of restore_backup and returns its last answer.
func (server *Server) serveRestoreBackup(conn *net.UnixConn, request rootapi.Request) rootapi.Answer {
	job := server.newJob()
	restore, err := server.checkRestoreRequest(job, request)
	if err != nil {
		server.logger.Printf("%q %q: refused: %q", request.Operation, restore.username, err)
		return refusalOf(job, err)
	}
	if !server.longJobRoom.take(restore.username) {
		server.logger.Printf("%q %q: refused: busy", request.Operation, restore.username)
		return refusal(errBusy)
	}
	defer server.longJobRoom.give(restore.username)
	talk := newLongJobTalk(conn, server.longJobSilence, server.longJobLimit)
	result, err := server.restore(job, restore, talk)
	if err != nil {
		server.logger.Printf("%q %q %q: failed: %q", request.Operation, restore.username, restore.file, err)
		return refusalOf(job, err)
	}
	server.logger.Printf("%q %q %q: ok", request.Operation, restore.username, restore.file)
	encoded, err := json.Marshal(result)
	if err != nil {
		return refusalOf(job, err)
	}
	return rootapi.Answer{OK: true, Output: job.output, Result: encoded}
}

// checkRestoreRequest checks the fields as those of a backup, which name the same things, and
// the file's name.
func (server *Server) checkRestoreRequest(job *job, request rootapi.Request) (checkedRestore, error) {
	fields, err := readFields[rootapi.RestoreBackupFields](request.Fields)
	if err != nil {
		return checkedRestore{}, err
	}
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	asBackup := rootapi.CreateBackupFields{Username: fields.Username, Parts: fields.Parts, Domains: fields.Domains, Databases: fields.Databases}
	backup, err := job.checkBackup(asBackup)
	restore := checkedRestore{checkedBackup: backup, file: fields.File}
	restore.username = fields.Username
	if err != nil {
		return restore, err
	}
	return restore, checkBackupFileName(fields.File)
}

// restore starts the copy, follows it to its end and puts back the sealed part.
func (server *Server) restore(job *job, restore checkedRestore, talk *longJobTalk) (rootapi.RestoreResult, error) {
	if err := talk.writeClient(rootapi.Answer{OK: true}); err != nil {
		return rootapi.RestoreResult{}, err
	}
	started, err := server.startRestoreCopy(job, restore)
	if err != nil {
		return rootapi.RestoreResult{}, err
	}
	written, sealed, err := talk.relayRestore(started)
	if started.homeCopy.end(server.killGrace) {
		server.logger.Printf("%q %q: the copy did not end when its input closed and was killed", rootapi.RestoreBackup, restore.username)
	}
	if started.hasDoors {
		server.closeDoorsAfter(job, rootapi.RestoreBackup, restore.username, started.usable)
	}
	if err != nil {
		return rootapi.RestoreResult{}, err
	}
	for _, left := range started.leftOut {
		written.Databases = append(written.Databases, rootapi.DatabaseImport{Database: left.Database, Problem: left.Reason})
	}
	sayRestoreResult(job, restore.file, written)
	return rootapi.RestoreResult{Written: written, Secrets: server.putBackSecrets(job, restore, sealed)}, nil
}

// startRestoreCopy does the root part before the copy, under the lock: the names of the
// mailboxes, the doors, and the copy.
func (server *Server) startRestoreCopy(job *job, restore checkedRestore) (startedBackup, error) {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	mailboxes, err := job.mailboxNamesOf(restore)
	if err != nil {
		return startedBackup{}, failedUnlessCoded(err)
	}
	var started startedBackup
	hashes, err := job.chooseDatabases(restore.checkedBackup, &started)
	if err != nil {
		return startedBackup{}, err
	}
	started.task, err = restoreTaskOf(job, restore, mailboxes, started.usable)
	if err != nil {
		return startedBackup{}, err
	}
	return started, server.startCopyWithDoors(job, restore.checkedBackup, hashes, &started)
}

// mailboxNamesOf reads, for pop_accounts, the names each domain's mailboxes file holds now: the
// only mail folders a restore writes into.
func (job *job) mailboxNamesOf(restore checkedRestore) (map[string][]string, error) {
	names := map[string][]string{}
	if !restore.has(backupfile.PartPOPAccounts) {
		return names, nil
	}
	for _, domain := range restore.fields.Domains {
		mailboxes, _, err := job.readMailboxes(restore.username, domain)
		if err != nil {
			return nil, err
		}
		names[domain] = []string{}
		for _, mailbox := range mailboxes {
			names[domain] = append(names[domain], mailbox.Name)
		}
	}
	return names, nil
}

func restoreTaskOf(job *job, restore checkedRestore, mailboxes map[string][]string, usable []doorUser) (rootapi.HomeTask, error) {
	work := rootapi.RestoreWork{
		File: restore.file, Parts: restore.fields.Parts, Domains: restore.fields.Domains, Mailboxes: mailboxes,
		Databases: []rootapi.BackupDatabase{},
	}
	for _, door := range usable {
		work.Databases = append(work.Databases, rootapi.BackupDatabase{Name: door.database.String(), User: door.user.String()})
	}
	encoded, err := json.Marshal(work)
	if err != nil {
		return rootapi.HomeTask{}, err
	}
	account := restore.account
	return rootapi.HomeTask{Uid: account.Uid, Home: job.path(account.Home), Operation: rootapi.RestoreBackup, Fields: encoded}, nil
}

// relayRestore gives the copy its task, passes its progress on to panel-web, keeps the sealed
// part it sends up and returns its result, checked against the request.
func (talk *longJobTalk) relayRestore(started startedBackup) (rootapi.RestoredFiles, []byte, error) {
	copyLines := talk.copyTalkOf(started.homeCopy)
	if err := copyLines.write(started.task); err != nil {
		return rootapi.RestoredFiles{}, nil, withCode(rootapi.CodeFailed, err)
	}
	databases := databaseNamesOf(started.usable)
	var sealed []byte
	for {
		line, err := copyLines.read()
		if err != nil {
			return rootapi.RestoredFiles{}, nil, err
		}
		switch {
		case line.IsProgress():
			if !fitsRequest(*line.Progress, databases) {
				return rootapi.RestoredFiles{}, nil, errCopyProgress
			}
			if err := talk.writeClient(rootapi.Line{Progress: line.Progress}); err != nil {
				return rootapi.RestoredFiles{}, nil, err
			}
		case line.IsPiece():
			if len(line.Data) > rootapi.MaxPieceBytes || len(sealed)+len(line.Data) > backupfile.MaxSealedBytes {
				return rootapi.RestoredFiles{}, nil, withCode(rootapi.CodeFailed, errCopyResult)
			}
			sealed = append(sealed, line.Data...)
		default:
			written, err := restoredFilesOf(line, databases)
			return written, sealed, err
		}
	}
}

// restoredFilesOf reads the copy's last line, taken only in its form as a backup's result is.
func restoredFilesOf(line rootapi.Line, databases []string) (rootapi.RestoredFiles, error) {
	answer, err := copyAnswerOf(line)
	if err != nil {
		return rootapi.RestoredFiles{}, errCopyBackupLine
	}
	if !answer.OK {
		return rootapi.RestoredFiles{}, withCode(answer.Error, errors.New("the copy answered "+answer.Error))
	}
	if answer.End {
		return rootapi.RestoredFiles{}, errCopyBackupLine
	}
	written, err := readRestoredFiles(answer.Result, databases)
	if err != nil {
		return rootapi.RestoredFiles{}, withCode(rootapi.CodeFailed, err)
	}
	return written, nil
}

var copyEndings = []string{rootapi.EndedWhole, rootapi.EndedAtEntryCap, rootapi.EndedAtByteCap, rootapi.EndedBroken}

func readRestoredFiles(raw jsontext.Value, databases []string) (rootapi.RestoredFiles, error) {
	var written rootapi.RestoredFiles
	if err := json.Unmarshal(raw, &written, json.RejectUnknownMembers(true)); err != nil {
		return rootapi.RestoredFiles{}, err
	}
	if written.Files < 0 || written.Folders < 0 || written.Links < 0 {
		return rootapi.RestoredFiles{}, errCopyResult
	}
	if !slices.Contains(copyEndings, written.Ending) {
		return rootapi.RestoredFiles{}, errCopyEnding
	}
	if err := checkTallies(&written.WrongTypes, &written.BadNames, &written.Outside, &written.Clashes, &written.Refused); err != nil {
		return rootapi.RestoredFiles{}, err
	}
	var imported []string
	for index, database := range written.Databases {
		if !slices.Contains(databases, database.Database) || slices.Contains(imported, database.Database) {
			return rootapi.RestoredFiles{}, errCopyResult
		}
		imported = append(imported, database.Database)
		written.Databases[index].Problem = backuprules.ShownLine(database.Problem)
	}
	if written.Databases == nil {
		written.Databases = []rootapi.DatabaseImport{}
	}
	return written, nil
}

// sayRestoreResult writes the counts of a restore into the output for its Activity entry. The
// file's name is text the account chose and is quoted.
func sayRestoreResult(job *job, file string, written rootapi.RestoredFiles) {
	job.say("restored from backups/%q: %d files, %d folders, %d links; ending %s", file, written.Files, written.Folders, written.Links, written.Ending)
	for _, skipped := range []struct {
		what  string
		tally rootapi.Tally
	}{
		{"of a type that is not restored", written.WrongTypes}, {"for their name", written.BadNames},
		{"outside the chosen parts", written.Outside}, {"against an entry of the other kind", written.Clashes},
		{"that could not be written", written.Refused},
	} {
		if skipped.tally.Count > 0 {
			job.say("skipped %d entries %s", skipped.tally.Count, skipped.what)
		}
	}
	for _, database := range written.Databases {
		if database.Problem != "" {
			job.say("the import of the database %s stopped", database.Database)
		}
	}
}
