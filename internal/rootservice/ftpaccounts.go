package rootservice

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

const ftpasswdProgram = "/usr/sbin/ftpasswd"

// ftpasswdPrefix begins the one line ftpasswd answers with.
const ftpasswdPrefix = "ftpasswd: "

var (
	errMainHasNoDomain       = errors.New("the FTP account named after the user has no domain and no local part")
	errNoDomainOfAccount     = errors.New("that domain is not a domain of this account")
	errFTPAccountOfAnother   = errors.New("that FTP account belongs to another account")
	errTooManyFTPAccounts    = fmt.Errorf("A domain has at most %d FTP accounts.", filerules.MaxFTPAccountsPerDomain)
	errTooManyLocalsNamed    = fmt.Errorf("Name at most %d FTP accounts.", filerules.MaxFTPAccountsPerDomain)
	errFtpasswdAnswerNotHash = errors.New("ftpasswd did not answer with a hash")
)

// setFTPAccount writes the line of an FTP account with a new password. The folder of the line
// is derived from the access and the uid and gid are the account's own; nothing of a path comes
// from the request.
func (job *job) setFTPAccount(fields rootapi.FTPAccountFields) error {
	account, err := job.panelAccount(fields.Username)
	if err != nil {
		return err
	}
	access := filerules.Access(fields.Access)
	name, err := job.checkFTPAccountName(fields, access)
	if err != nil {
		return err
	}
	if err := filerules.CheckFTPPassword(fields.Password); err != nil {
		return err
	}
	lines, err := job.readFTPAccounts()
	if err != nil {
		return err
	}
	if err := checkRoomForFTPAccount(lines, fields.Username, fields.Domain, name); err != nil {
		return err
	}
	folder, err := access.Folder(fields.Username, fields.Domain, fields.Local)
	if err != nil {
		return err
	}
	if err := job.makeFTPFolder(account, access, folder); err != nil {
		return err
	}
	hash, err := job.hashFTPPassword(fields.Password)
	if err != nil {
		return err
	}
	line := ftpLine{name: name, hash: hash, uid: account.Uid, gid: account.Gid, folder: folder}.lockedAs(fields.Locked)
	if err := line.check(); err != nil {
		return fmt.Errorf("the account cannot have an FTP line: %w", err)
	}
	return job.writeFTPAccounts(withLine(lines, line))
}

// checkFTPAccountName checks the access, domain and local part and returns the sign-in name.
func (job *job) checkFTPAccountName(fields rootapi.FTPAccountFields, access filerules.Access) (string, error) {
	if access == filerules.AccessMain {
		if fields.Domain != "" || fields.Local != "" {
			return "", errMainHasNoDomain
		}
		return fields.Username, nil
	}
	if err := filerules.CheckAccess(access); err != nil {
		return "", err
	}
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return "", err
	}
	if err := filerules.CheckFTPLocalPart(fields.Local); err != nil {
		return "", err
	}
	if err := job.checkDomainIsTheAccounts(fields.Username, fields.Domain); err != nil {
		return "", err
	}
	return filerules.FTPSignInName(fields.Local, fields.Domain), nil
}

// checkDomainIsTheAccounts wants the root service's own record of the domain under this username.
func (job *job) checkDomainIsTheAccounts(username, domain string) error {
	hasRecord, err := exists(job.path(recordFile(username, domain)))
	if err != nil {
		return err
	}
	if !hasRecord {
		return errNoDomainOfAccount
	}
	return nil
}

// checkRoomForFTPAccount refuses a line of another account's name and a new FTP account beyond
// the domain's cap. A line that is there already only gets a new password.
func checkRoomForFTPAccount(lines []ftpLine, username, domain, name string) error {
	index := slices.IndexFunc(lines, func(line ftpLine) bool { return line.name == name })
	if index >= 0 && !lines[index].isOf(username) {
		return errFTPAccountOfAnother
	}
	if index >= 0 || domain == "" {
		return nil
	}
	accountsOfDomain := 0
	for _, line := range lines {
		if line.isOf(username) && line.isOfDomain(domain) && !line.isAnonymous() {
			accountsOfDomain++
		}
	}
	if accountsOfDomain >= filerules.MaxFTPAccountsPerDomain {
		return errTooManyFTPAccounts
	}
	return nil
}

// makeFTPFolder has the account make the folder of an FTP account of access ftp or user, which a
// domain does not have from the start. The others are the home and the domain's folder.
func (job *job) makeFTPFolder(account Account, access filerules.Access, folder string) error {
	if access != filerules.AccessFTP && access != filerules.AccessUser {
		return nil
	}
	inHome := strings.TrimPrefix(folder, account.Home+"/")
	_, err := job.accountWork(account, AccountTask{Operation: rootapi.SetFTPAccount, Path: inHome})
	return err
}

// hashFTPPassword has ftpasswd hash the password, which it reads from its standard input, so it
// stands in no argument list other processes can see.
func (job *job) hashFTPPassword(password string) (string, error) {
	output, err := job.system.Run(Command{
		Program:   ftpasswdProgram,
		Arguments: []string{"--hash", "--sha512", "--stdin"},
		Input:     password + "\n",
	})
	if err != nil {
		job.sayOutputOf(output)
		return "", err
	}
	line, isOneLine := strings.CutSuffix(string(output), "\n")
	hash, hasPrefix := strings.CutPrefix(line, ftpasswdPrefix)
	if !isOneLine || !hasPrefix || !ftpasswdHash.MatchString(hash) {
		return "", errFtpasswdAnswerNotHash
	}
	return hash, nil
}

// withLine returns the lines with the new one in place of the line of its name, or added.
func withLine(lines []ftpLine, newLine ftpLine) []ftpLine {
	index := slices.IndexFunc(lines, func(line ftpLine) bool { return line.name == newLine.name })
	if index < 0 {
		return append(lines, newLine)
	}
	lines[index] = newLine
	return lines
}

// removeFTPAccounts removes FTP accounts of one domain of the account. A name that has no line,
// or a line of another account, is left as it is.
func (job *job) removeFTPAccounts(fields rootapi.FTPAccountsFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return err
	}
	if len(fields.Locals) > filerules.MaxFTPAccountsPerDomain {
		return errTooManyLocalsNamed
	}
	names := make([]string, 0, len(fields.Locals))
	for _, local := range fields.Locals {
		if err := filerules.CheckFTPLocalPart(local); err != nil {
			return err
		}
		names = append(names, filerules.FTPSignInName(local, fields.Domain))
	}
	if err := checkOnce("FTP account", fields.Locals); err != nil {
		return err
	}
	if err := job.checkDomainIsNotAnothers(fields.Username, fields.Domain); err != nil {
		return err
	}
	return job.removeFTPLines(func(line ftpLine) bool {
		return line.isOf(fields.Username) && slices.Contains(names, line.name)
	})
}

// removeAllFTP removes every FTP account of a domain, or with no domain every line of the
// account. That one needs no more than the username rule: the account may be half deleted.
func (job *job) removeAllFTP(fields rootapi.DomainFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	if fields.Domain == "" {
		return job.removeFTPLines(func(line ftpLine) bool { return line.isOf(fields.Username) })
	}
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return err
	}
	if err := job.checkDomainIsNotAnothers(fields.Username, fields.Domain); err != nil {
		return err
	}
	return job.removeFTPLines(func(line ftpLine) bool {
		return line.isOf(fields.Username) && line.isOfDomain(fields.Domain)
	})
}

func (job *job) removeFTPLines(isRemoved func(ftpLine) bool) error {
	lines, err := job.readFTPAccounts()
	if err != nil {
		return err
	}
	return job.writeFTPAccounts(slices.DeleteFunc(lines, isRemoved))
}

// lockFTP locks or opens every FTP account of the account. The passwords stay as they were.
func (job *job) lockFTP(fields rootapi.LockFTPFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	lines, err := job.readFTPAccounts()
	if err != nil {
		return err
	}
	for index, line := range lines {
		if line.isOf(fields.Username) {
			lines[index] = line.lockedAs(fields.Locked)
		}
	}
	return job.writeFTPAccounts(lines)
}

// endAccountProcesses ends everything a kept-out account still runs, its FTP sessions among it.
func (job *job) endAccountProcesses(fields rootapi.UserFields) error {
	account, err := job.panelAccount(fields.Username)
	if err != nil {
		return err
	}
	return job.endProcesses(fields.Username, account, rootapi.EndAccountProcesses)
}
