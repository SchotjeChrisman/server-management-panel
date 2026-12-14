package rootservice

import (
	"errors"
	"io/fs"
	"os"

	"serverpanel/internal/cronrules"
	"serverpanel/internal/rootapi"
)

// This file holds write_crontab and remove_crontab: the crontab of an account, which crontab
// alone writes. cron runs its jobs as the account's system user through /bin/sh.

// What tells whether cron is installed.
const (
	crontabProgram = "/usr/bin/crontab"
	crontabsFolder = "/var/spool/cron/crontabs/"
)

var errCronNotInstalled = errors.New("cron is not installed on this server")

func (job *job) writeCrontab(fields rootapi.CrontabFields) error {
	if _, err := job.panelAccount(fields.Username); err != nil {
		return err
	}
	jobs := make([]cronrules.Job, len(fields.Jobs))
	for position, cronJob := range fields.Jobs {
		jobs[position] = cronrules.Job(cronJob)
	}
	if err := cronrules.CheckJobs(jobs); err != nil {
		return err
	}
	if err := job.checkCronIsInstalled(); err != nil {
		return err
	}
	// crontab refuses a file it does not like and leaves the one that is installed.
	write := Command{Program: crontabProgram, Arguments: []string{"-u", fields.Username, "-"}, Input: cronrules.Crontab(jobs)}
	if err := job.run(write); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("wrote the cron jobs of %s", fields.Username)
	return nil
}

func (job *job) checkCronIsInstalled() error {
	for _, path := range []string{crontabProgram, crontabsFolder} {
		isThere, err := exists(job.path(path))
		if err != nil {
			return withCode(rootapi.CodeUnreachable, err)
		}
		if !isThere {
			return withCode(rootapi.CodeUnreachable, errCronNotInstalled)
		}
	}
	return nil
}

func (job *job) removeCrontab(fields rootapi.UserFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	return job.removeCrontabOf(fields.Username)
}

// removeCrontabOf removes the crontab of an account that may be half deleted: crontab removes it
// while the system has the user, and the file is removed when it has not, since userdel leaves
// it behind for a uid that is given again. A user of the system that the panel did not make
// keeps its crontab.
func (job *job) removeCrontabOf(username string) error {
	file := job.path(crontabsFolder + username)
	isThere, err := exists(file)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if !isThere {
		return nil
	}
	userExists, err := job.system.UserExists(username)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if userExists {
		if err := job.removeCrontabOfUser(username); err != nil {
			return err
		}
	} else if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("removed the cron jobs of %s", username)
	return nil
}

func (job *job) removeCrontabOfUser(username string) error {
	isPanelAccount, err := job.system.UserInGroup(username, rootapi.AccountsGroup)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if !isPanelAccount {
		return errNotMadeByPanel
	}
	if err := job.run(Command{Program: crontabProgram, Arguments: []string{"-u", username, "-r"}}); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	return nil
}
