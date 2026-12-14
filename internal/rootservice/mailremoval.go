package rootservice

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/filerules"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

var (
	errNoMailFolderNamed       = errors.New("Name at least one mailbox.")
	errTooManyMailFoldersNamed = fmt.Errorf("Name at most %d mailboxes.", filerules.MaxTickedNames)
)

// removeMailFolders removes the folders of mailboxes, as the account, once write_mail_domain no
// longer lists them: nothing is delivered into a folder while it goes.
func (job *job) removeMailFolders(fields rootapi.MailFoldersFields) error {
	if err := checkMailFolderNames(fields); err != nil {
		return err
	}
	account, err := job.accountOwningDomain(fields.Username, fields.Domain)
	if err != nil {
		return err
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return err
	}
	mailboxes, _, err := job.readMailboxes(fields.Username, fields.Domain)
	if err != nil {
		return err
	}
	for _, mailbox := range mailboxes {
		if slices.Contains(fields.Names, mailbox.Name) {
			return withCode(rootapi.CodeExists, fmt.Errorf("the domain still has the mailbox %s", mailbox.Name))
		}
	}
	folders := make([]string, 0, len(fields.Names))
	for _, name := range fields.Names {
		folders = append(folders, mailboxFolderInHome(fields.Username, fields.Domain, name))
	}
	if _, err := job.accountWork(account, AccountTask{Operation: rootapi.RemoveMailFolders, Paths: folders}); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.say("removed the mail folders %s of %s, where they were", strings.Join(fields.Names, ", "), fields.Domain)
	return nil
}

func checkMailFolderNames(fields rootapi.MailFoldersFields) error {
	if len(fields.Names) == 0 {
		return errNoMailFolderNamed
	}
	if len(fields.Names) > filerules.MaxTickedNames {
		return errTooManyMailFoldersNamed
	}
	for _, name := range fields.Names {
		if err := mailrules.CheckMailboxOrForwarderName(name, fields.Username); err != nil {
			return fmt.Errorf("%q: %w", name, err)
		}
	}
	return checkOnce("mailbox", fields.Names)
}

// removeMailDomain takes the domain out of names and local before anything else, so Exim no
// longer opens its files, then out of Dovecot's files, ends its mailboxes' sessions, and only
// then removes its folders. It needs no more than the rules of the two names: the account may be
// half deleted.
func (job *job) removeMailDomain(fields rootapi.DomainFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return err
	}
	if err := job.checkDomainIsNotAnothers(fields.Username, fields.Domain); err != nil {
		return withCode(rootapi.CodeExists, err)
	}
	isInstalled, err := job.isMailServerInstalled()
	if err != nil || !isInstalled {
		return err
	}
	shared, err := job.readSharedMailFiles()
	if err != nil {
		return err
	}
	if err := checkNameLinesAreFree(shared.names, fields.Username, fields.Domain, nil); err != nil {
		return err
	}
	return failedUnlessCoded(job.removeMailDomainFiles(fields.Domain, shared))
}

func (job *job) removeMailDomainFiles(domain string, shared sharedMailFiles) error {
	if err := job.writeNames(withoutNameLinesOf(shared.names, domain)); err != nil {
		return err
	}
	if err := job.writeLocal(withoutNameLinesOf(shared.local, domain)); err != nil {
		return err
	}
	passwd, gone := withoutPasswdLines(shared.passwd, func(line mailserver.PasswdLine) bool { return isSignInNameOf(line.SignInName, domain) })
	if err := job.writePasswd(passwd); err != nil {
		return err
	}
	locked := slices.DeleteFunc(slices.Clone(shared.locked), func(signInName string) bool { return isSignInNameOf(signInName, domain) })
	if err := job.writeLocked(locked); err != nil {
		return err
	}
	if err := job.kickMailboxes(gone); err != nil {
		return err
	}
	if err := job.removeFolder(mailDomainFolder(domain)); err != nil {
		return err
	}
	return job.removeFolder(mailNotesFolderOf(domain))
}

// checkMailServerHasNoDomainOf refuses to give a username back to the system while a line of
// names still gives a domain's mail to it: a new account of that username would get the mail.
func (job *job) checkMailServerHasNoDomainOf(username string) error {
	isInstalled, err := job.isMailServerInstalled()
	if err != nil || !isInstalled {
		return err
	}
	names, err := readMailFile(job, mailNamesFile, mailserver.ParseNames)
	if err != nil {
		return err
	}
	for _, line := range names {
		if line.Username == username {
			return withCode(rootapi.CodeExists, fmt.Errorf("the mail server still has %s for that user", line.Name))
		}
	}
	return nil
}

// removeMainMailboxOf takes the account's own mailbox out of Dovecot's files and the account out
// of Exim's kept_out and held, and ends the mailbox's sessions, so its password does not open the
// mail of a new account of the same username, nor its uid refuse a new account's mail.
func (job *job) removeMainMailboxOf(username string) error {
	isInstalled, err := job.isMailServerInstalled()
	if err != nil || !isInstalled {
		return err
	}
	shared, err := job.readSharedMailFiles()
	if err != nil {
		return err
	}
	keptOut, err := job.readKeptOut()
	if err != nil {
		return err
	}
	if err := job.writeKeptOut(withoutKeptOutLineOf(keptOut, username)); err != nil {
		return err
	}
	if err := job.removeHoldOf(username); err != nil {
		return err
	}
	passwd, _ := withoutPasswdLines(shared.passwd, func(line mailserver.PasswdLine) bool { return line.SignInName == username })
	if err := job.writePasswd(passwd); err != nil {
		return err
	}
	if err := job.writeLocked(lockedWith(shared.locked, username, false)); err != nil {
		return err
	}
	return job.kickMailboxes([]string{username})
}

// mailboxFolderInHome is the folder of a mailbox counted from the account's home.
func mailboxFolderInHome(username, domain, name string) string {
	return strings.TrimPrefix(mailrules.MailboxFolder(username, domain, name), mailrules.MainMailboxFolder(username)+"/")
}
