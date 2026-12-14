package rootservice

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

// The four files every domain's mail shares: names and local, which Exim reads, and passwd and
// locked, which Dovecot reads. Each holds only what package mailserver writes; an operation reads
// all it needs before it changes anything, and a file that does not read back stops it there.

type sharedMailFiles struct {
	names  []mailserver.NameLine
	local  []mailserver.NameLine
	passwd []mailserver.PasswdLine
	locked []string
}

func (job *job) readSharedMailFiles() (sharedMailFiles, error) {
	var shared sharedMailFiles
	var err error
	if shared.names, err = readMailFile(job, mailNamesFile, mailserver.ParseNames); err != nil {
		return shared, err
	}
	if shared.local, err = readMailFile(job, mailLocalFile, mailserver.ParseNames); err != nil {
		return shared, err
	}
	if shared.passwd, err = readMailFile(job, dovecotPasswdFile, mailserver.ParsePasswd); err != nil {
		return shared, err
	}
	shared.locked, err = readMailFile(job, dovecotLockedFile, mailserver.ParseLocked)
	return shared, err
}

// readMailFile reads one of the files the root service writes for the mail servers. One that
// cannot be read or parsed fails the operation before anything is changed.
func readMailFile[Content any](job *job, file string, parse func([]byte) (Content, error)) (Content, error) {
	var parsed Content
	content, err := os.ReadFile(job.path(file))
	if err != nil {
		return parsed, withCode(rootapi.CodeFailed, err)
	}
	parsed, err = parse(content)
	if err != nil {
		return parsed, withCode(rootapi.CodeFailed, fmt.Errorf("%s: %w", file, err))
	}
	return parsed, nil
}

// writeMailFileWhenChanged writes a file the mail servers read, with mode 0640 for the group that
// reads it, unless it holds the content already: an operation sent twice changes nothing.
func (job *job) writeMailFileWhenChanged(file string, content []byte, group string) error {
	old, err := os.ReadFile(job.path(file))
	if err == nil && bytes.Equal(old, content) {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	newFile, err := job.writeNewGroupFile(file, content, groupFileMode, group)
	if err != nil {
		return err
	}
	if err := keepAheadOf(newFile, job.path(file)); err != nil {
		return errors.Join(err, os.Remove(newFile))
	}
	return job.renameNewGroupFile(file)
}

// keepAheadOf gives a new file a modification time at least one second past the old file's.
// Dovecot reads a passwd-file again only when its size or its modification time in whole seconds
// changed, and a new hash or mailbox size is often as long as the old one: two writes within one
// second would leave Dovecot with the first of them until the file changes again (tried).
func keepAheadOf(newFile, oldFile string) error {
	old, err := os.Stat(oldFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	written, err := os.Stat(newFile)
	if err != nil {
		return err
	}
	earliest := old.ModTime().Truncate(time.Second).Add(time.Second)
	if !written.ModTime().Before(earliest) {
		return nil
	}
	return os.Chtimes(newFile, earliest, earliest)
}

func (job *job) writeNames(lines []mailserver.NameLine) error {
	return job.writeMailFileWhenChanged(mailNamesFile, mailserver.NamesFile(lines), eximGroup)
}

func (job *job) writeLocal(lines []mailserver.NameLine) error {
	return job.writeMailFileWhenChanged(mailLocalFile, mailserver.NamesFile(lines), eximGroup)
}

func (job *job) writePasswd(lines []mailserver.PasswdLine) error {
	return job.writeMailFileWhenChanged(dovecotPasswdFile, mailserver.PasswdFile(lines), dovecotGroup)
}

func (job *job) writeLocked(signInNames []string) error {
	return job.writeMailFileWhenChanged(dovecotLockedFile, mailserver.LockedFile(signInNames), dovecotGroup)
}

func (job *job) readKeptOut() ([]mailserver.KeptOutLine, error) {
	return readMailFile(job, mailKeptOutFile, mailserver.ParseKeptOut)
}

func (job *job) writeKeptOut(lines []mailserver.KeptOutLine) error {
	return job.writeMailFileWhenChanged(mailKeptOutFile, mailserver.KeptOutFile(lines), eximGroup)
}

// isSignInNameOf says whether a sign-in name is one of a mailbox of the domain.
func isSignInNameOf(signInName, domain string) bool {
	_, signInDomain, isOfDomain := strings.Cut(signInName, "@")
	return isOfDomain && signInDomain == domain
}

// withoutNameLinesOf returns the lines of names or local that are not of the domain or its
// pointers.
func withoutNameLinesOf(lines []mailserver.NameLine, domain string) []mailserver.NameLine {
	return slices.DeleteFunc(slices.Clone(lines), func(line mailserver.NameLine) bool { return line.Domain == domain })
}

// withoutPasswdLines returns the passwd lines the sign-in names are not taken out of, and the
// sign-in names that lost their line.
func withoutPasswdLines(lines []mailserver.PasswdLine, isTakenOut func(mailserver.PasswdLine) bool) (kept []mailserver.PasswdLine, gone []string) {
	for _, line := range lines {
		if isTakenOut(line) {
			gone = append(gone, line.SignInName)
			continue
		}
		kept = append(kept, line)
	}
	return kept, gone
}

// kickMailboxes ends the open sessions of the sign-in names once Dovecot goes by the files just
// written. Dovecot runs only once the server has a hostname; a kick that fails while it does not
// run had nobody to end.
func (job *job) kickMailboxes(signInNames []string) error {
	if len(signInNames) == 0 {
		return nil
	}
	waitForDovecotToReread()
	for _, signInName := range signInNames {
		err := job.run(Command{Program: doveadmProgram, Arguments: []string{"-c", dovecotConfigurationFile, "kick", signInName}})
		if err == nil {
			job.say("ended the sessions of %s", signInName)
			continue
		}
		isActive := Command{Program: systemctlProgram, Arguments: []string{"is-active", "--quiet", dovecotUnit}}
		if _, activeErr := job.system.Run(isActive); activeErr == nil {
			return err
		}
		job.say("Dovecot is not running, so no mailbox has a session")
		return nil
	}
	return nil
}

// waitForDovecotToReread waits into the next whole second. Dovecot looks at a passwd-file at most
// once a second, so within the second of a change a sign-in can still pass on the file before
// it (tried: a deleted mailbox signed in, up to a second after the delete answered). From the
// next second on, its first sign-in reads the file again, and a session ended after that cannot
// be opened again.
func waitForDovecotToReread() {
	now := time.Now()
	time.Sleep(now.Truncate(time.Second).Add(time.Second).Sub(now))
}

// readMailboxes returns the domain's own mailboxes as its mailboxes file lists them, and whether
// the file is there.
func (job *job) readMailboxes(username, domain string) (mailboxes []mailserver.Mailbox, isThere bool, err error) {
	file := mailDomainFolder(domain) + "/" + mailserver.MailboxesFileName
	content, err := os.ReadFile(job.path(file))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, withCode(rootapi.CodeFailed, err)
	}
	mailboxes, err = mailserver.ParseMailboxes(content, username, domain)
	if err != nil {
		return nil, false, withCode(rootapi.CodeFailed, fmt.Errorf("%s: %w", file, err))
	}
	return mailboxes, true, nil
}
