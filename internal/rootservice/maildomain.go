package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

var (
	errNoMailDomainFolder = errors.New("the domain has no folder in the mail server yet")
	errNotMailboxOrOwn    = errors.New("a vacation message is for a mailbox of the domain or the account's own")
	errNoLocalCatchAll    = errors.New("An address at this domain must be one of its mail accounts or forwarders.")
)

// writeMailDomain gives the mail servers everything of a domain's mail. The six lookup files come
// first and the domain's lines in names last, because Exim opens all six for every domain it
// finds in names and stops at one that is missing.
func (job *job) writeMailDomain(fields rootapi.MailDomainFields) error {
	domain, err := checkMailDomain(fields)
	if err != nil {
		return err
	}
	account, err := job.accountOwningDomain(fields.Username, fields.Domain)
	if err != nil {
		return err
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return err
	}
	for _, pointer := range fields.Pointers {
		if err := job.checkIsNobodysDomain(pointer); err != nil {
			return err
		}
	}
	shared, err := job.readSharedMailFiles()
	if err != nil {
		return err
	}
	nameLines := nameLinesOf(fields)
	if err := checkNameLinesAreFree(shared.names, fields.Username, fields.Domain, nameLines); err != nil {
		return err
	}
	if err := job.checkReplyTextsAreThere(fields); err != nil {
		return err
	}
	return failedUnlessCoded(job.writeMailDomainFiles(fields, domain, account, shared, nameLines))
}

func (job *job) writeMailDomainFiles(fields rootapi.MailDomainFields, domain mailserver.Domain, account Account, shared sharedMailFiles, nameLines []mailserver.NameLine) error {
	if err := job.writeLookupFiles(domain); err != nil {
		return err
	}
	if err := job.removeUnlistedReplies(fields); err != nil {
		return err
	}
	passwd, gone := passwdWithDomain(shared.passwd, fields, account)
	if err := job.writePasswd(passwd); err != nil {
		return err
	}
	locked, newlyLocked := lockedWithDomain(shared.locked, fields)
	if err := job.writeLocked(locked); err != nil {
		return err
	}
	if err := job.writeNames(append(withoutNameLinesOf(shared.names, fields.Domain), nameLines...)); err != nil {
		return err
	}
	local := withoutNameLinesOf(shared.local, fields.Domain)
	if fields.Local {
		local = append(local, nameLines...)
	}
	if err := job.writeLocal(local); err != nil {
		return err
	}
	return job.kickMailboxes(append(gone, newlyLocked...))
}

// nameLinesOf returns the lines of names for the domain and each of its pointers, whose mail is
// the domain's.
func nameLinesOf(fields rootapi.MailDomainFields) []mailserver.NameLine {
	lines := make([]mailserver.NameLine, 0, 1+len(fields.Pointers))
	for _, name := range append([]string{fields.Domain}, fields.Pointers...) {
		lines = append(lines, mailserver.NameLine{
			Name: name, Username: fields.Username, Domain: fields.Domain, Address: fields.Address, IsSuspended: fields.Suspended,
		})
	}
	return lines
}

// checkIsNobodysDomain refuses a pointer that the root service's records give to any account,
// this one included: its mail would be two domains' at once.
func (job *job) checkIsNobodysDomain(name string) error {
	owners, err := os.ReadDir(job.path(recordsFolder))
	if err != nil {
		return err
	}
	for _, owner := range owners {
		hasRecord, err := exists(job.path(recordFile(owner.Name(), name)))
		if err != nil {
			return err
		}
		if hasRecord {
			return withCode(rootapi.CodeExists, fmt.Errorf("%s is a domain of an account", name))
		}
	}
	return nil
}

// checkNameLinesAreFree refuses when names has a line that gives one of the asked names to
// another domain, or a line of the domain to another account.
func checkNameLinesAreFree(lines []mailserver.NameLine, username, domain string, asked []mailserver.NameLine) error {
	for _, line := range lines {
		isAsked := slices.ContainsFunc(asked, func(askedLine mailserver.NameLine) bool { return askedLine.Name == line.Name })
		if isAsked && line.Domain != domain {
			return withCode(rootapi.CodeExists, fmt.Errorf("the mail server has %s for the domain %s", line.Name, line.Domain))
		}
		if line.Domain == domain && line.Username != username {
			return withCode(rootapi.CodeExists, fmt.Errorf("the mail server has %s for another account", line.Name))
		}
	}
	return nil
}

// checkReplyTextsAreThere wants the text file of every autoresponder and vacation message, which
// Exim sends as it is: set_mail_text writes it before the reply is listed.
func (job *job) checkReplyTextsAreThere(fields rootapi.MailDomainFields) error {
	var texts []string
	for _, autoresponder := range fields.Autoresponders {
		texts = append(texts, mailTextFile(fields.Domain, rootapi.MailTextAutoresponder, autoresponder.Name))
	}
	for _, vacation := range fields.Vacations {
		texts = append(texts, mailTextFile(fields.Domain, rootapi.MailTextVacation, vacation.Name))
	}
	for _, text := range texts {
		info, err := os.Lstat(job.path(text))
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.Mode().IsRegular()) {
			return withCode(rootapi.CodeMissing, fmt.Errorf("%s is not there", text))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// writeLookupFiles writes the domain's folder with its six lookup files, and the folder of
// Exim's notes for its automatic replies.
func (job *job) writeLookupFiles(domain mailserver.Domain) error {
	folder := mailDomainFolder(domain.Name)
	if err := job.makeGroupFolder(folder, eximGroup); err != nil {
		return err
	}
	for _, file := range mailserver.LookupFiles(domain) {
		if err := job.writeMailFileWhenChanged(folder+"/"+file.Name, file.Content, eximGroup); err != nil {
			return err
		}
	}
	return job.makeMailNotesFolder(domain.Name)
}

func (job *job) makeMailNotesFolder(domain string) error {
	path := job.path(mailNotesFolderOf(domain))
	if err := os.Mkdir(path, groupFolderMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := job.system.SetOwner(path, eximUser); err != nil {
		return err
	}
	// Mkdir takes the umask off the mode.
	return os.Chmod(path, groupFolderMode)
}

// removeUnlistedReplies removes the texts, and Exim's notes of whom they answered, of the
// autoresponders and vacation messages that are no longer listed. A reply made again under its
// old name then answers everybody anew.
func (job *job) removeUnlistedReplies(fields rootapi.MailDomainFields) error {
	listed := map[string][]string{}
	for _, autoresponder := range fields.Autoresponders {
		listed[rootapi.MailTextAutoresponder] = append(listed[rootapi.MailTextAutoresponder], autoresponder.Name)
	}
	for _, vacation := range fields.Vacations {
		listed[rootapi.MailTextVacation] = append(listed[rootapi.MailTextVacation], vacation.Name)
	}
	for _, kind := range []string{rootapi.MailTextAutoresponder, rootapi.MailTextVacation} {
		isListedText := func(fileName string) bool {
			name, isText := strings.CutSuffix(fileName, mailTextSuffix)
			return isText && slices.Contains(listed[kind], name)
		}
		if err := job.removeFilesUnless(mailTextFolder(fields.Domain, kind), isListedText); err != nil {
			return err
		}
		isOtherOrListedNote := func(fileName string) bool {
			name, isNote := strings.CutSuffix(fileName, "."+kind)
			return !isNote || slices.Contains(listed[kind], name)
		}
		if err := job.removeFilesUnless(mailNotesFolderOf(fields.Domain), isOtherOrListedNote); err != nil {
			return err
		}
	}
	return nil
}

// removeFilesUnless removes every file of a folder that isKept does not take. A folder that is
// not there holds nothing.
func (job *job) removeFilesUnless(folder string, isKept func(fileName string) bool) error {
	entries, err := os.ReadDir(job.path(folder))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if isKept(entry.Name()) {
			continue
		}
		file := folder + "/" + entry.Name()
		if err := os.Remove(job.path(file)); err != nil {
			return err
		}
		job.say("removed %s", file)
	}
	return nil
}

// passwdWithDomain matches the domain's passwd lines to its mailboxes: a line goes when its
// mailbox is gone or it is not the account's (another account's folder or ids, which a domain
// that changed hands could have left), and the others get the mailbox's size. Their hashes stay.
// It returns the sign-in names that lost their line.
func passwdWithDomain(lines []mailserver.PasswdLine, fields rootapi.MailDomainFields, account Account) ([]mailserver.PasswdLine, []string) {
	sizes := map[string]int{}
	for _, mailbox := range fields.Mailboxes {
		sizes[mailrules.SignInName(mailbox.Name, fields.Domain)] = mailbox.SizeMB
	}
	kept, gone := withoutPasswdLines(lines, func(line mailserver.PasswdLine) bool {
		if !isSignInNameOf(line.SignInName, fields.Domain) {
			return false
		}
		name, _, _ := strings.Cut(line.SignInName, "@")
		_, isMailbox := sizes[line.SignInName]
		isAccounts := line.Uid == account.Uid && line.Gid == account.Gid && line.Folder == mailrules.MailboxFolder(fields.Username, fields.Domain, name)
		return !isMailbox || !isAccounts
	})
	for index, line := range kept {
		if size, isMailbox := sizes[line.SignInName]; isMailbox {
			kept[index].QuotaMB = size
		}
	}
	return kept, gone
}

// lockedWithDomain puts every mailbox of a suspended domain into locked and none of a domain that
// is not suspended. It returns the sign-in names that came into the file.
func lockedWithDomain(locked []string, fields rootapi.MailDomainFields) (result []string, newlyLocked []string) {
	result = slices.DeleteFunc(slices.Clone(locked), func(signInName string) bool { return isSignInNameOf(signInName, fields.Domain) })
	if !fields.Suspended {
		return result, nil
	}
	for _, mailbox := range fields.Mailboxes {
		signInName := mailrules.SignInName(mailbox.Name, fields.Domain)
		result = append(result, signInName)
		if !slices.Contains(locked, signInName) {
			newlyLocked = append(newlyLocked, signInName)
		}
	}
	return result, newlyLocked
}
