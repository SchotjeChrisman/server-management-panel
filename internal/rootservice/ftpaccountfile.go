package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// The FTP account file has one line per name that may sign in, in the passwd form ProFTPD's
// AuthUserFile reads: <name>:<hash>:<uid>:<gid>::<folder>:/usr/sbin/nologin. The passwords are
// in it and nowhere else, so it is read whole, changed in memory and written anew, and it is
// never changed while it holds a line the root service would not have written.

const (
	ftpAccountFileMode fs.FileMode = 0o600
	ftpLineFields                  = 7
	// lockedMark in front of a hash refuses every password. Alone it is the hash of an anonymous
	// line, which no password opens.
	lockedMark = "!"
	// anonymousLocal names the line ProFTPD runs a domain's anonymous visitors as.
	anonymousLocal = "anonymous"
	// lastAccountUid is the last uid of "id 1000-60000" in the FTP server's AuthUserFile line,
	// UID_MAX of Ubuntu's login.defs; ProFTPD itself skips a line outside that range.
	lastAccountUid = 60000
)

var (
	errFTPAccountFileNotAsWritten = errors.New("the FTP account file is not as the panel wrote it")
	// ftpasswdHash is what "ftpasswd --hash --sha512" makes: SHA-512 crypt with its salt.
	ftpasswdHash = regexp.MustCompile(`^\$6\$[./0-9A-Za-z]{1,16}\$[./0-9A-Za-z]{86}$`)
)

// ftpLine is one line of the FTP account file.
type ftpLine struct {
	name   string
	hash   string
	uid    uint32
	gid    uint32
	folder string
}

func (line ftpLine) String() string {
	return fmt.Sprintf("%s:%s:%d:%d::%s:%s\n", line.name, line.hash, line.uid, line.gid, line.folder, noLoginShell)
}

// isOf says whether the line is one of the account's: it is named after the account or works in
// its home.
func (line ftpLine) isOf(username string) bool {
	home := homeFolders + username
	return line.name == username || line.folder == home || strings.HasPrefix(line.folder, home+"/")
}

func (line ftpLine) isAnonymous() bool {
	return strings.HasPrefix(line.name, anonymousLocal+"@")
}

// isOfDomain says whether the line is an FTP account of the domain, the anonymous one included.
func (line ftpLine) isOfDomain(domain string) bool {
	return strings.HasSuffix(line.name, "@"+domain)
}

// lockedAs returns the line with its hash locked or open. An anonymous line has no hash to lock.
func (line ftpLine) lockedAs(isLocked bool) ftpLine {
	hash := strings.TrimPrefix(line.hash, lockedMark)
	if hash == "" {
		return line
	}
	if isLocked {
		hash = lockedMark + hash
	}
	line.hash = hash
	return line
}

// check holds a line to the forms the root service writes: a name by its rule, a hash of
// ftpasswd (locked or not) or the anonymous mark, ids of an account and the folder the name's
// access gives in the home of one account.
func (line ftpLine) check() error {
	if line.uid < minAccountUid || line.uid > lastAccountUid || line.gid < minAccountUid || line.gid > lastAccountUid {
		return errFTPAccountFileNotAsWritten
	}
	if line.isAnonymous() != (line.hash == lockedMark) {
		return errFTPAccountFileNotAsWritten
	}
	if !line.isAnonymous() && !ftpasswdHash.MatchString(strings.TrimPrefix(line.hash, lockedMark)) {
		return errFTPAccountFileNotAsWritten
	}
	owner, _, _ := strings.Cut(strings.TrimPrefix(line.folder, homeFolders), "/")
	if rootapi.ValidUsername(owner) != nil || !slices.Contains(possibleFolders(line.name, owner), line.folder) {
		return errFTPAccountFileNotAsWritten
	}
	return nil
}

// possibleFolders lists the folders a line of that name in the owner's home can have; none for
// a name that breaks its rule.
func possibleFolders(name, owner string) []string {
	local, domain, isOfDomain := strings.Cut(name, "@")
	if !isOfDomain {
		if rootapi.ValidUsername(name) != nil {
			return nil
		}
		return folders(name, "", "", filerules.AccessMain)
	}
	if siterules.CheckDomain(domain) != nil {
		return nil
	}
	if local == anonymousLocal {
		return folders(owner, domain, "", filerules.AccessFTP)
	}
	if filerules.CheckFTPLocalPart(local) != nil {
		return nil
	}
	return folders(owner, domain, local, filerules.ChoosableAccesses...)
}

func folders(username, domain, local string, accesses ...filerules.Access) []string {
	var found []string
	for _, access := range accesses {
		folder, err := access.Folder(username, domain, local)
		if err == nil {
			found = append(found, folder)
		}
	}
	return found
}

// readFTPAccounts reads every line of the FTP account file. A file that is not there has none.
func (job *job) readFTPAccounts() ([]ftpLine, error) {
	content, err := os.ReadFile(job.path(ftpAccountFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var lines []ftpLine
	names := map[string]bool{}
	for text := range strings.Lines(string(content)) {
		line, err := parseFTPLine(text)
		if err != nil || names[line.name] {
			return nil, errFTPAccountFileNotAsWritten
		}
		names[line.name] = true
		lines = append(lines, line)
	}
	return lines, nil
}

func parseFTPLine(text string) (ftpLine, error) {
	text, hasLineFeed := strings.CutSuffix(text, "\n")
	fields := strings.Split(text, ":")
	if !hasLineFeed || len(fields) != ftpLineFields || fields[4] != "" || fields[6] != noLoginShell {
		return ftpLine{}, errFTPAccountFileNotAsWritten
	}
	uid, uidErr := parseId(fields[2])
	gid, gidErr := parseId(fields[3])
	if uidErr != nil || gidErr != nil {
		return ftpLine{}, errFTPAccountFileNotAsWritten
	}
	line := ftpLine{name: fields[0], hash: fields[1], uid: uid, gid: gid, folder: fields[5]}
	return line, line.check()
}

// parseId reads a uid or gid as the root service writes it: decimal, without a sign or a leading
// zero.
func parseId(text string) (uint32, error) {
	id, err := strconv.ParseUint(text, 10, 32)
	if err != nil || strconv.FormatUint(id, 10) != text {
		return 0, errFTPAccountFileNotAsWritten
	}
	return uint32(id), nil
}

// writeFTPAccounts writes the lines as the new FTP account file. ProFTPD reads the file at every
// sign-in, so it takes effect at once and without a reload.
func (job *job) writeFTPAccounts(lines []ftpLine) error {
	var content strings.Builder
	for _, line := range lines {
		content.WriteString(line.String())
	}
	if err := replaceFile(job.path(ftpAccountFile), []byte(content.String()), ftpAccountFileMode); err != nil {
		return err
	}
	job.say("wrote %s", ftpAccountFile)
	return nil
}

// hasFTPAccounts says whether the FTP account file has a line of the account.
func (job *job) hasFTPAccounts(username string) (bool, error) {
	lines, err := job.readFTPAccounts()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(lines, func(line ftpLine) bool { return line.isOf(username) }), nil
}
