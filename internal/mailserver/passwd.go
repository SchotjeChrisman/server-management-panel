package mailserver

import (
	"fmt"
	"strings"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// PasswdLine is a line of Dovecot's passwd file: a mailbox that has a password, with the hash,
// the account's ids it is read as, its folder and its size, which Dovecot shows the mail program.
type PasswdLine struct {
	SignInName string
	Hash       string
	Uid        uint32
	Gid        uint32
	Folder     string
	// QuotaMB is the mailbox size, 0 for no limit.
	QuotaMB int
}

const (
	passwdFields     = 8
	quotaFieldPrefix = "userdb_quota_storage_size="
	// The uids Dovecot's configuration takes (first_valid_uid and last_valid_uid).
	firstAccountUid = 1000
	lastAccountUid  = 60000
	// homeFolders is where every account's home is, named after its username.
	homeFolders = "/home/"
)

func (line PasswdLine) String() string {
	quota := "0"
	if line.QuotaMB > 0 {
		quota = fmt.Sprintf("%dM", line.QuotaMB)
	}
	return fmt.Sprintf("%s:%s:%d:%d::%s::%s%s\n", line.SignInName, line.Hash, line.Uid, line.Gid, line.Folder, quotaFieldPrefix, quota)
}

// PasswdFile returns Dovecot's passwd file with the lines in the order given.
func PasswdFile(lines []PasswdLine) []byte {
	return joinLines(lines, PasswdLine.String)
}

// ParsePasswd reads a file PasswdFile wrote, with no sign-in name twice.
func ParsePasswd(content []byte) ([]PasswdLine, error) {
	texts, err := splitLines(content)
	if err != nil {
		return nil, err
	}
	var lines []PasswdLine
	isListed := map[string]bool{}
	for _, text := range texts {
		line, err := parsePasswdLine(text)
		if err != nil || isListed[line.SignInName] {
			return nil, errNotAsWritten
		}
		isListed[line.SignInName] = true
		lines = append(lines, line)
	}
	return lines, nil
}

func parsePasswdLine(text string) (PasswdLine, error) {
	fields := strings.Split(text, ":")
	if len(fields) != passwdFields {
		return PasswdLine{}, errNotAsWritten
	}
	quota, hasQuota := strings.CutPrefix(fields[7], quotaFieldPrefix)
	uid, uidErr := parseNumber(fields[2], 32)
	gid, gidErr := parseNumber(fields[3], 32)
	quotaMB, quotaErr := parseNumber(strings.TrimSuffix(quota, "M"), 31)
	if !hasQuota || uidErr != nil || gidErr != nil || quotaErr != nil {
		return PasswdLine{}, errNotAsWritten
	}
	line := PasswdLine{SignInName: fields[0], Hash: fields[1], Uid: uint32(uid), Gid: uint32(gid), Folder: fields[5], QuotaMB: int(quotaMB)}
	if line.String() != text+lineEnd || mailrules.CheckHash(line.Hash) != nil || mailrules.CheckMailboxSize(line.QuotaMB) != nil {
		return PasswdLine{}, errNotAsWritten
	}
	if !isAccountId(line.Uid) || !isAccountId(line.Gid) || !isFolderOf(line.SignInName, line.Folder) {
		return PasswdLine{}, errNotAsWritten
	}
	return line, nil
}

func isAccountId(id uint32) bool {
	return id >= firstAccountUid && id <= lastAccountUid
}

// isFolderOf says whether the folder is the one of the sign-in name in an account's home: the
// home itself for the account's own mailbox, the mailbox's folder under its domain otherwise.
func isFolderOf(signInName, folder string) bool {
	if !strings.Contains(signInName, "@") {
		return rootapi.ValidUsername(signInName) == nil && folder == mailrules.MainMailboxFolder(signInName)
	}
	name, domain, _ := strings.Cut(signInName, "@")
	owner, _, _ := strings.Cut(strings.TrimPrefix(folder, homeFolders), "/")
	if rootapi.ValidUsername(owner) != nil || siterules.CheckDomain(domain) != nil || mailrules.CheckMailboxOrForwarderName(name, owner) != nil {
		return false
	}
	return folder == mailrules.MailboxFolder(owner, domain, name)
}

// LockedFile returns Dovecot's locked file: the sign-in names that may not sign in.
func LockedFile(signInNames []string) []byte {
	return joinLines(signInNames, func(signInName string) string { return signInName + lineEnd })
}

// ParseLocked reads a file LockedFile wrote, with no sign-in name twice.
func ParseLocked(content []byte) ([]string, error) {
	signInNames, err := splitLines(content)
	if err != nil {
		return nil, err
	}
	isListed := map[string]bool{}
	for _, signInName := range signInNames {
		if !isSignInName(signInName) || isListed[signInName] {
			return nil, errNotAsWritten
		}
		isListed[signInName] = true
	}
	return signInNames, nil
}

// isSignInName says whether a name is the username of an account's own mailbox or a mailbox's
// name at a domain.
func isSignInName(signInName string) bool {
	name, domain, isOfDomain := strings.Cut(signInName, "@")
	if !isOfDomain {
		return rootapi.ValidUsername(name) == nil
	}
	return mailrules.CheckName(name) == nil && siterules.CheckDomain(domain) == nil
}
