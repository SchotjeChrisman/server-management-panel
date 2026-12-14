package rootservice

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/backuprules"
	"serverpanel/internal/dbrules"
	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// create_backup: an account's backup into its own folder of backups, written by the account-work
// copy as the account. It is a long job (longjob.go). Under the one-operation lock the root
// service reads what is to be sealed, seals it, opens the doors of the database users and starts
// the copy; then it gives the lock back while the copy works, and takes it again only to close
// the doors.

var (
	errNoPartTicked         = errors.New("Tick at least one part.")
	errUnknownPart          = errors.New("a part is not one of the ten")
	errPastedNotInDomains   = errors.New("a pasted domain is not among the domains")
	errDatabasesWithoutPart = errors.New("databases are given but the part databases is not ticked")
	errNoDestination        = errors.New("the destination is home or run")
	errRunWithoutRun        = errors.New("a run is named only with the destination run")
)

// checkedDatabase is a database of the request with the user its dump signs in as.
type checkedDatabase struct {
	name dbrules.DatabaseName
	user dbrules.UserName
}

// checkedBackup is a request for a backup whose fields passed their rules.
type checkedBackup struct {
	username  string
	account   Account
	fields    rootapi.CreateBackupFields
	databases []checkedDatabase
}

func (backup checkedBackup) has(part string) bool {
	return slices.Contains(backup.fields.Parts, part)
}

// checkBackup checks every field: a panel account with a home folder of its own, known parts,
// the account's domains, pasted ones among them, the account's databases and users, each once.
func (job *job) checkBackup(fields rootapi.CreateBackupFields) (checkedBackup, error) {
	account, err := job.homeAccount(fields.Username)
	if err != nil {
		return checkedBackup{}, err
	}
	if err := checkParts(fields.Parts); err != nil {
		return checkedBackup{}, err
	}
	if err := job.checkBackupDomains(fields); err != nil {
		return checkedBackup{}, err
	}
	databases, err := checkBackupDatabases(fields)
	if err != nil {
		return checkedBackup{}, err
	}
	if err := checkRange("max_home_bytes", fields.MaxHomeBytes, 0, rootapi.MaxHomeBytes); err != nil {
		return checkedBackup{}, err
	}
	return checkedBackup{username: fields.Username, account: account, fields: fields, databases: databases}, nil
}

func checkParts(parts []string) error {
	if len(parts) == 0 {
		return errNoPartTicked
	}
	if slices.ContainsFunc(parts, func(part string) bool { return !backupfile.IsPart(part) }) {
		return errUnknownPart
	}
	return checkOnce("part", parts)
}

func (job *job) checkBackupDomains(fields rootapi.CreateBackupFields) error {
	if err := checkOnce("domain", fields.Domains); err != nil {
		return err
	}
	for _, domain := range fields.Domains {
		if err := siterules.CheckDomain(domain); err != nil {
			return err
		}
		if err := job.checkDomainIsTheAccounts(fields.Username, domain); err != nil {
			return err
		}
	}
	if err := checkOnce("pasted domain", fields.Pasted); err != nil {
		return err
	}
	if slices.ContainsFunc(fields.Pasted, func(domain string) bool { return !slices.Contains(fields.Domains, domain) }) {
		return errPastedNotInDomains
	}
	return nil
}

func checkBackupDatabases(fields rootapi.CreateBackupFields) ([]checkedDatabase, error) {
	if len(fields.Databases) > 0 && !slices.Contains(fields.Parts, backupfile.PartDatabases) {
		return nil, errDatabasesWithoutPart
	}
	if len(fields.Databases) > dbrules.MaxDatabasesPerAccount {
		return nil, errTooManyDatabasesNamed
	}
	names := make([]string, len(fields.Databases))
	checked := make([]checkedDatabase, len(fields.Databases))
	for index, database := range fields.Databases {
		name, err := dbrules.CheckDatabaseName(fields.Username, database.Name)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", database.Name, err)
		}
		user, err := dbrules.CheckUserName(fields.Username, database.User)
		if err != nil {
			return nil, fmt.Errorf("%q: %w", database.User, err)
		}
		names[index], checked[index] = database.Name, checkedDatabase{name: name, user: user}
	}
	return checked, checkOnce("database", names)
}

// serveCreateBackup holds the conversation of create_backup and returns its last answer.
func (server *Server) serveCreateBackup(conn *net.UnixConn, request rootapi.Request) rootapi.Answer {
	job := server.newJob()
	backup, err := server.checkBackupRequest(job, request)
	if err != nil {
		server.logger.Printf("%q %q: refused: %q", request.Operation, backup.username, err)
		return refusalOf(job, err)
	}
	if !server.longJobRoom.take(backup.username) {
		server.logger.Printf("%q %q: refused: busy", request.Operation, backup.username)
		return refusal(errBusy)
	}
	defer server.longJobRoom.give(backup.username)
	talk := newLongJobTalk(conn, server.longJobSilence, server.longJobLimit)
	result, err := server.backUp(job, backup, talk)
	if err != nil {
		server.logger.Printf("%q %q: failed: %q", request.Operation, backup.username, err)
		return refusalOf(job, err)
	}
	server.logger.Printf("%q %q: ok", request.Operation, backup.username)
	encoded, err := json.Marshal(result)
	if err != nil {
		return refusalOf(job, err)
	}
	return rootapi.Answer{OK: true, Output: job.output, Result: encoded}
}

func (server *Server) checkBackupRequest(job *job, request rootapi.Request) (checkedBackup, error) {
	fields, err := readFields[rootapi.CreateBackupFields](request.Fields)
	if err != nil {
		return checkedBackup{}, err
	}
	if err := checkDestination(fields); err != nil {
		return checkedBackup{username: fields.Username}, err
	}
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	backup, err := job.checkBackup(fields)
	backup.username = fields.Username
	return backup, err
}

// checkDestination takes the account's folder of backups without a run, or a run of the
// server's backups by its name.
func checkDestination(fields rootapi.CreateBackupFields) error {
	switch fields.Destination {
	case rootapi.DestinationHome:
		if fields.Run != "" {
			return errRunWithoutRun
		}
		return nil
	case rootapi.DestinationRun:
		if !backuprules.IsRun(fields.Run) {
			return errNoRun
		}
		return nil
	}
	return errNoDestination
}

func (backup checkedBackup) isForRun() bool {
	return backup.fields.Destination == rootapi.DestinationRun
}

// backUp takes the manifest from panel-web, starts the copy and follows it to its end.
func (server *Server) backUp(job *job, backup checkedBackup, talk *longJobTalk) (rootapi.BackupResult, error) {
	if err := talk.writeClient(rootapi.Answer{OK: true}); err != nil {
		return rootapi.BackupResult{}, err
	}
	manifest, err := talk.receiveFromClient(backupfile.MaxManifestBytes)
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	started, err := server.startBackupCopy(job, backup)
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	result, err := talk.relayBackup(started, manifest)
	if started.homeCopy.end(server.killGrace) {
		server.logger.Printf("%q %q: the copy did not end when its input closed and was killed", rootapi.CreateBackup, backup.username)
	}
	if started.hasDoors {
		server.closeDoorsAfter(job, rootapi.CreateBackup, backup.username, started.usable)
	}
	if started.runFile != nil {
		err = keepRunFileAfter(job, started.runFile, &result, err)
	}
	if err != nil {
		return rootapi.BackupResult{}, err
	}
	result.NotDumped = append(started.leftOut, result.NotDumped...)
	sayBackupResult(job, backup, result)
	return result, nil
}

// keepRunFileAfter names the run's file of an account whose copy ended well, with the size the
// root service wrote, and removes it when the copy did not.
func keepRunFileAfter(job *job, written *runBackupFile, result *rootapi.BackupResult, relayErr error) error {
	if relayErr != nil {
		if err := written.discard(); err != nil {
			job.say("the unfinished file of the run was not removed: %v", err)
		}
		return relayErr
	}
	if err := written.keep(job); err != nil {
		return err
	}
	result.File, result.Size = filepath.Base(written.final), written.written
	return nil
}

// startedBackup is a copy that was started with what it is to get.
type startedBackup struct {
	homeCopy *HomeCopy
	task     rootapi.HomeTask
	sealed   []byte
	// usable are the databases the copy dumps, leftOut those it was not given.
	usable   []doorUser
	leftOut  []rootapi.NotDumped
	hasDoors bool
	// runFile is what a backup for a run writes the copy's data lines to; nil for one into the
	// home.
	runFile *runBackupFile
}

// startBackupCopy does the root part before the copy, under the lock: the key, what is sealed,
// the doors, and the copy. When the copy cannot be started the doors are closed again.
func (server *Server) startBackupCopy(job *job, backup checkedBackup) (startedBackup, error) {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	key, err := job.keyForSealing()
	if err != nil {
		return startedBackup{}, err
	}
	var started startedBackup
	hashes, err := job.chooseDatabases(backup, &started)
	if err != nil {
		return startedBackup{}, err
	}
	secrets, err := job.readSecrets(backup, hashes)
	if err != nil {
		return startedBackup{}, failedUnlessCoded(err)
	}
	if started.sealed, err = seal(key, secrets); err != nil {
		return startedBackup{}, failedUnlessCoded(err)
	}
	started.task, err = copyTaskOf(job, backup, started.usable)
	if err != nil {
		return startedBackup{}, err
	}
	if backup.isForRun() {
		if started.runFile, err = job.createRunFile(backup.fields.Run, backup.username, server.freeBlocks); err != nil {
			return startedBackup{}, err
		}
	}
	if err := server.startCopyWithDoors(job, backup, hashes, &started); err != nil {
		if started.runFile != nil {
			err = errors.Join(err, started.runFile.discard())
		}
		return startedBackup{}, err
	}
	return started, nil
}

// startCopyWithDoors opens the doors of the databases the copy works on and starts the copy. When
// the copy cannot be started the doors are closed again.
func (server *Server) startCopyWithDoors(job *job, backup checkedBackup, hashes []mariadb.UserHash, started *startedBackup) error {
	if started.hasDoors {
		if err := job.openDoors(backup.username, hashes, started.usable); err != nil {
			return err
		}
	}
	var err error
	started.homeCopy, err = server.system.StartHomeWork(backup.account)
	if err != nil {
		if started.hasDoors {
			err = errors.Join(err, job.closeDoorsOf(backup.username, started.usable))
		}
		return failedUnlessCoded(fmt.Errorf("start the account-work copy: %w", err))
	}
	return nil
}

// chooseDatabases reads the hashes when the backup needs MariaDB and decides which databases are
// dumped. On a server without MariaDB every database is left out.
func (job *job) chooseDatabases(backup checkedBackup, started *startedBackup) ([]mariadb.UserHash, error) {
	if !backup.has(backupfile.PartDatabases) {
		return nil, nil
	}
	isInstalled, err := job.isDatabaseServerInstalled()
	if err != nil {
		return nil, err
	}
	if !isInstalled {
		for _, database := range backup.databases {
			started.leftOut = append(started.leftOut, rootapi.NotDumped{Database: database.name.String(), Reason: databaseServerNotInstalled})
		}
		return nil, nil
	}
	picture, err := job.readPicture()
	if err != nil {
		return nil, err
	}
	hashes, err := job.readHashes()
	if err != nil {
		return nil, err
	}
	started.usable, started.leftOut = doorUsersOf(picture, hashes, backup.databases)
	started.hasDoors = true
	return hashes, nil
}

// copyTaskOf is the task the copy gets: the request with only the databases it dumps.
func copyTaskOf(job *job, backup checkedBackup, usable []doorUser) (rootapi.HomeTask, error) {
	fields := backup.fields
	fields.Pasted = nil
	fields.Databases = []rootapi.BackupDatabase{}
	for _, door := range usable {
		fields.Databases = append(fields.Databases, rootapi.BackupDatabase{Name: door.database.String(), User: door.user.String()})
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return rootapi.HomeTask{}, err
	}
	return rootapi.HomeTask{Uid: backup.account.Uid, Home: job.path(backup.account.Home), Operation: rootapi.CreateBackup, Fields: encoded}, nil
}

// closeDoorsAfter closes the doors of the job under the lock, each to its user's hash from before
// the job, however the job ended. One that cannot be closed now stays open until the next job of
// the account or panel-web's next close_database_doors; the backup is whole either way.
func (server *Server) closeDoorsAfter(job *job, operation rootapi.Operation, username string, doors []doorUser) {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	if err := job.closeDoorsOf(username, doors); err != nil {
		job.say("the doors of the database users were not closed: %v", err)
		server.logger.Printf("%q %q: the doors were not closed: %q", operation, username, err)
	}
}

// sayBackupResult writes the counts of a backup into the output for its Activity entry.
func sayBackupResult(job *job, backup checkedBackup, result rootapi.BackupResult) {
	folder := backuprules.Folder
	if backup.isForRun() {
		folder = runsFolder + "/" + backup.fields.Run
	}
	job.say("wrote %s/%q, %d bytes: %d files, %d folders, %d links", folder, result.File, result.Size, result.Files, result.Folders, result.Links)
	for _, left := range []struct {
		what  string
		tally rootapi.Tally
	}{
		{"entries for their name", result.BadNames}, {"special files", result.SpecialFiles},
		{"entries that could not be read", result.Unreadable},
	} {
		if left.tally.Count > 0 {
			job.say("left out %d %s", left.tally.Count, left.what)
		}
	}
	if result.Changed.Count > 0 {
		job.say("%d files changed while they were read", result.Changed.Count)
	}
	for _, database := range result.NotDumped {
		job.say("no dump of the database %s: %s", database.Database, database.Reason)
	}
}
