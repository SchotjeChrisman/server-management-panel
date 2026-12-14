package rootservice

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

// doveadmHashArguments make doveadm print the hash of the password it reads twice on its
// standard input.
var doveadmHashArguments = []string{"pw", "-s", "SHA512-CRYPT"}

var errNoMailboxForm = errors.New("the mailbox is the username, or a name, @ and a domain")

// setMailPassword writes the passwd line of a mailbox with a new hash and ends the mailbox's
// sessions. The line's ids, folder and size are the root service's own: the account's, and what
// the domain's mailboxes file holds.
func (job *job) setMailPassword(fields rootapi.MailPasswordFields) error {
	if err := mailrules.CheckPassword(fields.Password); err != nil {
		return err
	}
	line, err := job.passwdLineOf(fields.Username, fields.Mailbox)
	if err != nil {
		return err
	}
	shared, err := job.readSharedMailFiles()
	if err != nil {
		return err
	}
	return failedUnlessCoded(job.writeMailPassword(line, fields.Password, shared.passwd))
}

// passwdLineOf checks the account and the mailbox and returns the mailbox's line without its hash.
func (job *job) passwdLineOf(username, mailbox string) (mailserver.PasswdLine, error) {
	if mailbox == username {
		account, err := job.panelAccount(username)
		if err != nil {
			return mailserver.PasswdLine{}, err
		}
		if err := job.checkMailServerIsInstalled(); err != nil {
			return mailserver.PasswdLine{}, err
		}
		return mailserver.PasswdLine{SignInName: username, Uid: account.Uid, Gid: account.Gid, Folder: mailrules.MainMailboxFolder(username)}, nil
	}
	name, domain, isOfDomain := strings.Cut(mailbox, "@")
	if !isOfDomain {
		return mailserver.PasswdLine{}, errNoMailboxForm
	}
	if err := mailrules.CheckMailboxOrForwarderName(name, username); err != nil {
		return mailserver.PasswdLine{}, err
	}
	account, err := job.accountOwningDomain(username, domain)
	if err != nil {
		return mailserver.PasswdLine{}, err
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return mailserver.PasswdLine{}, err
	}
	mailboxes, _, err := job.readMailboxes(username, domain)
	if err != nil {
		return mailserver.PasswdLine{}, err
	}
	index := slices.IndexFunc(mailboxes, func(listed mailserver.Mailbox) bool { return listed.Name == name })
	if index < 0 {
		return mailserver.PasswdLine{}, withCode(rootapi.CodeMissing, fmt.Errorf("the domain has no mailbox %s", name))
	}
	return mailserver.PasswdLine{
		SignInName: mailbox, Uid: account.Uid, Gid: account.Gid,
		Folder: mailrules.MailboxFolder(username, domain, name), QuotaMB: mailboxes[index].QuotaMB,
	}, nil
}

func (job *job) writeMailPassword(line mailserver.PasswdLine, password string, passwd []mailserver.PasswdLine) error {
	hash, err := job.hashMailPassword(password)
	if err != nil {
		return err
	}
	line.Hash = hash
	index := slices.IndexFunc(passwd, func(old mailserver.PasswdLine) bool { return old.SignInName == line.SignInName })
	if index >= 0 {
		passwd = slices.Replace(slices.Clone(passwd), index, index+1, line)
	} else {
		passwd = append(slices.Clone(passwd), line)
	}
	// Dovecot takes uids within a range only, and a file this service cannot read back would stop
	// every later mail operation.
	if _, err := mailserver.ParsePasswd(mailserver.PasswdFile(passwd)); err != nil {
		return fmt.Errorf("the passwd line of %s would not be read back: %w", line.SignInName, err)
	}
	if err := job.writePasswd(passwd); err != nil {
		return err
	}
	job.say("gave %s a new password", line.SignInName)
	return job.kickMailboxes([]string{line.SignInName})
}

// hashMailPassword has doveadm make the hash. The password travels on its standard input alone,
// and neither it nor the hash reaches the output.
func (job *job) hashMailPassword(password string) (string, error) {
	input := password + "\n" + password + "\n"
	output, err := job.system.Run(Command{Program: doveadmProgram, Arguments: doveadmHashArguments, Input: input})
	if err != nil {
		job.sayOutputOf(output)
		return "", err
	}
	return mailrules.HashFromDoveadm(string(output))
}

// lockMainMailbox puts the account's own mailbox into locked, or takes it out, and ends its
// sessions when it locks. Exim's kept_out follows, so that Exim refuses the mail the account's
// uid hands it while the account is kept out. An account without a domain, an admin among them,
// has no mailbox yet and is locked all the same: the start-up run locks every account that is
// kept out, and its scripts must send nothing either.
func (job *job) lockMainMailbox(fields rootapi.LockMainMailboxFields) error {
	account, err := job.panelAccount(fields.Username)
	if err != nil {
		return err
	}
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
	return failedUnlessCoded(job.writeMainMailboxLock(shared.locked, keptOut, account, fields))
}

func (job *job) writeMainMailboxLock(locked []string, keptOut []mailserver.KeptOutLine, account Account, fields rootapi.LockMainMailboxFields) error {
	if err := job.writeLocked(lockedWith(locked, fields.Username, fields.Locked)); err != nil {
		return err
	}
	keptOut = withoutKeptOutLineOf(keptOut, fields.Username)
	if fields.Locked {
		keptOut = append(keptOut, mailserver.KeptOutLine{Uid: account.Uid, Username: fields.Username})
	}
	if err := job.writeKeptOut(keptOut); err != nil {
		return err
	}
	if !fields.Locked {
		return nil
	}
	return job.kickMailboxes([]string{fields.Username})
}

// withoutKeptOutLineOf returns the lines of kept_out that are not the account's.
func withoutKeptOutLineOf(lines []mailserver.KeptOutLine, username string) []mailserver.KeptOutLine {
	return slices.DeleteFunc(slices.Clone(lines), func(line mailserver.KeptOutLine) bool { return line.Username == username })
}

// lockedWith returns the sign-in names of locked with this one in or out, the others where they
// stand.
func lockedWith(locked []string, signInName string, isLocked bool) []string {
	isThere := slices.Contains(locked, signInName)
	switch {
	case isLocked && !isThere:
		return append(slices.Clone(locked), signInName)
	case !isLocked && isThere:
		return slices.DeleteFunc(slices.Clone(locked), func(listed string) bool { return listed == signInName })
	}
	return locked
}
