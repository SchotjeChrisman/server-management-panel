package rootservice

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

const (
	ftpPassword = "correct-horse-battery"
	// ftpHash is a hash as ftpasswd makes one: a salt of 16 and a hash of 86 characters.
	ftpHash        = "$6$YjsIqZgb9NHPbzin$i9q2Ycat/ewltahWkzQVuw5stehlhgJB/13Af6zDJdZooGg3RYrwojZSbuU/IVH4WwJsQmJfzcCb25IiRx4Lq0"
	ftpasswdAnswer = "ftpasswd: " + ftpHash + "\n"
	bobUid         = 1002
)

var ftpasswdCommand = []string{"/usr/sbin/ftpasswd", "--hash", "--sha512", "--stdin"}

// Lines of the FTP account file as the root service writes them.
var (
	aliceMainLine      = "alice1:" + ftpHash + ":1001:1001::/home/alice1:/usr/sbin/nologin\n"
	aliceAnnaLine      = "anna@example.org:" + ftpHash + ":1001:1001::/home/alice1/domains/example.org:/usr/sbin/nologin\n"
	aliceUploadsLine   = "uploads@example.org:" + ftpHash + ":1001:1001::/home/alice1/domains/example.org/public_ftp:/usr/sbin/nologin\n"
	aliceAnonymousLine = "anonymous@example.org:!:1001:1001::/home/alice1/domains/example.org/public_ftp:/usr/sbin/nologin\n"
	aliceOtherLine     = "anna@other.example:!" + ftpHash + ":1001:1001::/home/alice1/domains/other.example/public_html/anna:/usr/sbin/nologin\n"
	bobMainLine        = "bob12:" + ftpHash + ":1002:1002::/home/bob12:/usr/sbin/nologin\n"
	bobCarlLine        = "carl@bob.example:" + ftpHash + ":1002:1002::/home/bob12/domains/bob.example/public_ftp:/usr/sbin/nologin\n"
	bobAnonymousLine   = "anonymous@bob.example:!:1002:1002::/home/bob12/domains/bob.example/public_ftp:/usr/sbin/nologin\n"
)

// ftpSystem is the stand-in machine for the FTP operations: alice1 with example.org and
// other.example, bob12 with bob.example, an empty FTP account file and an ftpasswd that answers.
func ftpSystem(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	system.accounts = map[string]Account{bob: {Uid: bobUid, Gid: bobUid, Home: "/home/" + bob}}
	system.commandOutput = ftpasswdAnswer
	job := newJob(t, system)
	prepareFTP(t, job.fileRoot)
	return job, system
}

// prepareFTP makes what the install step and two accounts' domains leave under the stand-in /.
func prepareFTP(t *testing.T, fileRoot string) {
	t.Helper()
	writeFile(t, fileRoot+ftpAccountFile, "")
	for _, record := range [][2]string{{alice, aliceDomain}, {alice, "other.example"}, {bob, bobDomain}} {
		writeFile(t, fileRoot+recordFile(record[0], record[1]), "")
	}
}

// removeAlicesDomains removes alice's records, as her domains' deletes leave the account for
// delete_user.
func removeAlicesDomains(t *testing.T, job *job) {
	t.Helper()
	if err := os.RemoveAll(job.path(recordsFolder + "/" + alice)); err != nil {
		t.Fatal(err)
	}
}

func accountFileOf(t *testing.T, job *job) string {
	t.Helper()
	return readFile(t, job.path(ftpAccountFile))
}

func setAccountFile(t *testing.T, job *job, lines ...string) {
	t.Helper()
	writeFile(t, job.path(ftpAccountFile), strings.Join(lines, ""))
}

func annaFields(access string) rootapi.FTPAccountFields {
	return rootapi.FTPAccountFields{Username: alice, Access: access, Domain: aliceDomain, Local: "anna", Password: ftpPassword}
}

func TestSetFTPAccountWritesTheLineOfEachAccess(t *testing.T) {
	tests := []struct {
		access   string
		fields   rootapi.FTPAccountFields
		wantLine string
		// wantFolder is the folder the account makes, "" for none.
		wantFolder string
	}{
		{"main", rootapi.FTPAccountFields{Username: alice, Access: "main", Password: ftpPassword}, aliceMainLine, ""},
		{"domain", annaFields("domain"), aliceAnnaLine, ""},
		{"ftp", annaFields("ftp"), "anna@example.org:" + ftpHash + ":1001:1001::/home/alice1/domains/example.org/public_ftp:/usr/sbin/nologin\n", "domains/example.org/public_ftp"},
		{"user", annaFields("user"), "anna@example.org:" + ftpHash + ":1001:1001::/home/alice1/domains/example.org/public_html/anna:/usr/sbin/nologin\n", "domains/example.org/public_html/anna"},
	}
	for _, test := range tests {
		t.Run(test.access, func(t *testing.T) {
			job, system := ftpSystem(t)

			ask(t, job, rootapi.SetFTPAccount, test.fields)

			if file := accountFileOf(t, job); file != test.wantLine {
				t.Errorf("the account file is %q, want %q", file, test.wantLine)
			}
			if mode := modeOf(t, job.path(ftpAccountFile)); mode != 0o600 {
				t.Errorf("the account file has mode %v, want 0600", mode)
			}
			if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], ftpasswdCommand) {
				t.Errorf("ran %q, want ftpasswd alone", commands)
			}
			if !slices.Equal(system.inputs, []string{ftpPassword + "\n"}) {
				t.Errorf("ftpasswd read %q, want the password and a line feed", system.inputs)
			}
			tasks := system.tasksGiven()
			if test.wantFolder == "" && len(tasks) != 0 {
				t.Errorf("gave the account work %+v, want none", tasks)
			}
			wantTask := AccountTask{Uid: uidOfFakeAccounts, Home: job.path("/home/" + alice), Operation: rootapi.SetFTPAccount, Path: test.wantFolder}
			if test.wantFolder != "" && (len(tasks) != 1 || !reflect.DeepEqual(tasks[0], wantTask)) {
				t.Errorf("gave the account work %+v, want only %+v", tasks, wantTask)
			}
		})
	}
}

func TestSetFTPAccountLocksTheLineOfAKeptOutAccount(t *testing.T) {
	job, _ := ftpSystem(t)
	fields := annaFields("domain")
	fields.Locked = true

	ask(t, job, rootapi.SetFTPAccount, fields)

	if file, want := accountFileOf(t, job), strings.Replace(aliceAnnaLine, ":$6$", ":!$6$", 1); file != want {
		t.Errorf("the account file is %q, want %q", file, want)
	}
}

func TestSetFTPAccountReplacesTheLineOfItsNameAndKeepsTheOthers(t *testing.T) {
	job, _ := ftpSystem(t)
	setAccountFile(t, job, aliceMainLine, aliceAnnaLine, bobMainLine)

	ask(t, job, rootapi.SetFTPAccount, annaFields("ftp"))

	want := aliceMainLine + strings.Replace(aliceAnnaLine, "example.org:/usr", "example.org/public_ftp:/usr", 1) + bobMainLine
	if file := accountFileOf(t, job); file != want {
		t.Errorf("the account file is\n%s\nwant\n%s", file, want)
	}
}

func TestSetFTPAccountRefuses(t *testing.T) {
	tests := []struct {
		about  string
		change func(fields *rootapi.FTPAccountFields)
	}{
		{"an account the system does not have", func(fields *rootapi.FTPAccountFields) { fields.Username = "carol1" }},
		{"a username that breaks its rule", func(fields *rootapi.FTPAccountFields) { fields.Username = "Alice1" }},
		{"no access", func(fields *rootapi.FTPAccountFields) { fields.Access = "" }},
		{"an access in capitals", func(fields *rootapi.FTPAccountFields) { fields.Access = "Domain" }},
		{"an access of DirectAdmin's that is not drawn", func(fields *rootapi.FTPAccountFields) { fields.Access = "custom" }},
		{"main with a domain", func(fields *rootapi.FTPAccountFields) { fields.Access, fields.Local = "main", "" }},
		{"main with a local part", func(fields *rootapi.FTPAccountFields) { fields.Access, fields.Domain = "main", "" }},
		{"a domain that breaks its rule", func(fields *rootapi.FTPAccountFields) { fields.Domain = "Example.org" }},
		{"a domain with a path", func(fields *rootapi.FTPAccountFields) { fields.Domain = "example.org/../../.." }},
		{"no domain", func(fields *rootapi.FTPAccountFields) { fields.Domain = "" }},
		{"a domain without a record", func(fields *rootapi.FTPAccountFields) { fields.Domain = "missing.example" }},
		{"a domain whose record is under another username", func(fields *rootapi.FTPAccountFields) { fields.Domain = bobDomain }},
		{"the local part anonymous", func(fields *rootapi.FTPAccountFields) { fields.Local = "anonymous" }},
		{"the local part ftp", func(fields *rootapi.FTPAccountFields) { fields.Local = "ftp" }},
		{"a local part with @", func(fields *rootapi.FTPAccountFields) { fields.Local = "a@b" }},
		{"a local part with :", func(fields *rootapi.FTPAccountFields) { fields.Local = "a:0:0" }},
		{"a local part with a line feed", func(fields *rootapi.FTPAccountFields) { fields.Local = "a\nroot" }},
		{"a local part with a leading period", func(fields *rootapi.FTPAccountFields) { fields.Local = ".anna" }},
		{"a local part with a slash", func(fields *rootapi.FTPAccountFields) { fields.Local = "a/../../b" }},
		{"no local part", func(fields *rootapi.FTPAccountFields) { fields.Local = "" }},
		{"a password of 11 bytes", func(fields *rootapi.FTPAccountFields) { fields.Password = strings.Repeat("p", 11) }},
		{"a password of 129 bytes", func(fields *rootapi.FTPAccountFields) { fields.Password = strings.Repeat("p", 129) }},
		{"a password with a space", func(fields *rootapi.FTPAccountFields) { fields.Password = "correct horse battery" }},
		{"a password with a line feed", func(fields *rootapi.FTPAccountFields) { fields.Password = "correct-horse\nsecond" }},
		{"a password with a letter that is not ASCII", func(fields *rootapi.FTPAccountFields) { fields.Password = "correct-hörse-battery" }},
		{"a name that is another account's line", func(fields *rootapi.FTPAccountFields) { fields.Local = "carl"; fields.Domain = "carl.example" }},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := ftpSystem(t)
			writeFile(t, job.path(recordFile(alice, "carl.example")), "")
			otherAccountsLine := "carl@carl.example:" + ftpHash + ":1002:1002::/home/bob12/domains/carl.example:/usr/sbin/nologin\n"
			setAccountFile(t, job, aliceMainLine, otherAccountsLine)
			fields := annaFields("user")
			test.change(&fields)

			refused(t, job, rootapi.SetFTPAccount, fields)

			checkFTPUntouched(t, job, system, aliceMainLine+otherAccountsLine)
		})
	}
}

// checkFTPUntouched fails the test unless the account file holds what it held and nothing ran.
func checkFTPUntouched(t *testing.T, job *job, system *fakeSystem, wantFile string) {
	t.Helper()
	if file := accountFileOf(t, job); file != wantFile {
		t.Errorf("the account file is %q, want it as it was: %q", file, wantFile)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want nothing", commands)
	}
	if tasks := system.tasksGiven(); len(tasks) != 0 {
		t.Errorf("gave the account work %+v, want none", tasks)
	}
}

func TestSetFTPAccountKeepsADomainToItsCap(t *testing.T) {
	job, _ := ftpSystem(t)
	var lines []string
	for number := range 100 {
		lines = append(lines, strings.Replace(aliceAnnaLine, "anna@", fmt.Sprintf("anna%d@", number), 1))
	}
	setAccountFile(t, job, lines...)

	err := refused(t, job, rootapi.SetFTPAccount, annaFields("domain"))
	if err.Error() != "A domain has at most 100 FTP accounts." {
		t.Errorf("got error %q, want the cap's sentence", err)
	}

	changed := annaFields("domain")
	changed.Local = "anna42"
	ask(t, job, rootapi.SetFTPAccount, changed)

	inOtherDomain := annaFields("domain")
	inOtherDomain.Domain = "other.example"
	ask(t, job, rootapi.SetFTPAccount, inOtherDomain)

	// The anonymous line is no FTP account of the domain.
	setAccountFile(t, job, append(lines[:99], aliceAnonymousLine)...)
	ask(t, job, rootapi.SetFTPAccount, annaFields("domain"))
}

func TestSetFTPAccountWritesNoLineWhenItsFolderCannotBeMade(t *testing.T) {
	job, system := ftpSystem(t)
	setAccountFile(t, job, aliceMainLine)
	system.doWork = func(AccountTask) (jsontext.Value, error) {
		return nil, errors.New("domains/example.org/public_html/anna is there already and is not a folder")
	}

	refused(t, job, rootapi.SetFTPAccount, annaFields("user"))

	if file := accountFileOf(t, job); file != aliceMainLine {
		t.Errorf("the account file is %q, want it as it was", file)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no ftpasswd", commands)
	}
}

func TestSetFTPAccountTakesOnlyAHashFromFtpasswd(t *testing.T) {
	tests := []struct {
		about      string
		output     string
		commandErr error
	}{
		{"two lines", ftpasswdAnswer + ftpasswdAnswer, nil},
		{"no prefix", ftpHash + "\n", nil},
		{"no line feed", strings.TrimSuffix(ftpasswdAnswer, "\n"), nil},
		{"a hash that is too short", strings.TrimSuffix(ftpasswdAnswer, "0\n") + "\n", nil},
		{"a hash that is too long", strings.TrimSuffix(ftpasswdAnswer, "\n") + "0\n", nil},
		{"an MD5 hash", "ftpasswd: $1$abcdefgh$" + strings.Repeat("a", 22) + "\n", nil},
		{"a hash with a colon", strings.Replace(ftpasswdAnswer, "/ewl", ":ewl", 1), nil},
		{"nothing", "", nil},
		{"a failed ftpasswd", "ftpasswd: unable to read password\n", exitedWith(1)},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := ftpSystem(t)
			setAccountFile(t, job, aliceMainLine)
			system.commandOutput, system.commandErr = test.output, test.commandErr

			err := refused(t, job, rootapi.SetFTPAccount, annaFields("domain"))

			if file := accountFileOf(t, job); file != aliceMainLine {
				t.Errorf("the account file is %q, want it as it was", file)
			}
			if strings.Contains(err.Error(), "$6$") || strings.Contains(err.Error(), ftpPassword) {
				t.Errorf("the error %q holds a hash or the password", err)
			}
		})
	}
}

// accountFilesNotAsWritten are FTP account files with a line the root service never writes.
var accountFilesNotAsWritten = map[string]string{
	"a line of six fields":                 "alice1:" + ftpHash + ":1001:1001::/home/alice1\n",
	"a line of eight fields":               strings.TrimSuffix(aliceMainLine, "\n") + ":x\n",
	"uid 0":                                strings.Replace(aliceMainLine, ":1001:1001:", ":0:1001:", 1),
	"gid 0":                                strings.Replace(aliceMainLine, ":1001:1001:", ":1001:0:", 1),
	"uid 60001":                            strings.Replace(aliceMainLine, ":1001:1001:", ":60001:1001:", 1),
	"a uid with a leading zero":            strings.Replace(aliceMainLine, ":1001:1001:", ":01001:1001:", 1),
	"a uid with a sign":                    strings.Replace(aliceMainLine, ":1001:1001:", ":+1001:1001:", 1),
	"the folder /etc":                      strings.Replace(aliceMainLine, "/home/alice1", "/etc", 1),
	"a folder no access gives":             strings.Replace(aliceAnnaLine, "/example.org:", "/example.org/public_html:", 1),
	"a main line in another's home":        strings.Replace(aliceMainLine, "/home/alice1", "/home/bob12", 1),
	"a user folder of another name":        strings.Replace(aliceOtherLine, "public_html/anna", "public_html/bert", 1),
	"no hash":                              strings.Replace(aliceMainLine, ftpHash, "", 1),
	"a password in the clear":              strings.Replace(aliceMainLine, ftpHash, ftpPassword, 1),
	"the anonymous mark on an FTP account": strings.Replace(aliceMainLine, ftpHash, "!", 1),
	"a hash on the anonymous line":         strings.Replace(aliceAnonymousLine, ":!:", ":"+ftpHash+":", 1),
	"a name in capitals":                   strings.Replace(aliceAnnaLine, "anna@", "Anna@", 1),
	"something in the fifth field":         strings.Replace(aliceMainLine, "::", ":x:", 1),
	"another shell":                        strings.Replace(aliceMainLine, "/usr/sbin/nologin", "/bin/sh", 1),
	"a last line without a line feed":      strings.TrimSuffix(aliceMainLine, "\n"),
	"an empty line":                        aliceMainLine + "\n",
	"a comment":                            "# by hand\n" + aliceMainLine,
	"a name twice":                         aliceMainLine + aliceMainLine,
}

// Every operation that changes the account file, and delete_user that reads it, leaves a file
// that is not as the panel wrote it untouched and fails.
func TestFTPOperationsLeaveAnAccountFileNotAsWrittenUntouched(t *testing.T) {
	operations := []struct {
		operation rootapi.Operation
		fields    any
	}{
		{rootapi.SetFTPAccount, annaFields("domain")},
		{rootapi.RemoveFTPAccounts, rootapi.FTPAccountsFields{Username: alice, Domain: aliceDomain, Locals: []string{"anna"}}},
		{rootapi.RemoveAllFTP, rootapi.DomainFields{Username: alice, Domain: aliceDomain}},
		{rootapi.RemoveAllFTP, rootapi.DomainFields{Username: alice}},
		{rootapi.LockFTP, rootapi.LockFTPFields{Username: alice, Locked: true}},
		{rootapi.WriteFTPServer, aliceFTPServer()},
		{rootapi.DeleteUser, rootapi.UserFields{Username: alice}},
	}
	for about, file := range accountFilesNotAsWritten {
		for _, operation := range operations {
			t.Run(about+", "+string(operation.operation), func(t *testing.T) {
				job, system := ftpSystem(t)
				if operation.operation == rootapi.DeleteUser {
					removeAlicesDomains(t, job)
				}
				setAccountFile(t, job, file)

				err := refused(t, job, operation.operation, operation.fields)

				if !errors.Is(err, errFTPAccountFileNotAsWritten) {
					t.Errorf("got error %q, want %q", err, errFTPAccountFileNotAsWritten)
				}
				checkFTPUntouched(t, job, system, file)
				if _, err := os.Lstat(job.path(ftpServerFile + newFileSuffix)); err == nil {
					t.Error("a new configuration of the FTP server was left")
				}
			})
		}
	}
}

func TestRemoveFTPAccountsRemovesTheNamedLinesOfTheAccount(t *testing.T) {
	job, system := ftpSystem(t)
	bobsLineInAlicesDomain := "carl@example.org:" + ftpHash + ":1002:1002::/home/bob12/domains/example.org:/usr/sbin/nologin\n"
	setAccountFile(t, job, aliceMainLine, aliceAnnaLine, aliceUploadsLine, aliceAnonymousLine, aliceOtherLine, bobsLineInAlicesDomain)

	ask(t, job, rootapi.RemoveFTPAccounts, rootapi.FTPAccountsFields{Username: alice, Domain: aliceDomain, Locals: []string{"anna", "carl", "gone"}})

	want := aliceMainLine + aliceUploadsLine + aliceAnonymousLine + aliceOtherLine + bobsLineInAlicesDomain
	if file := accountFileOf(t, job); file != want {
		t.Errorf("the account file is\n%s\nwant\n%s", file, want)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no program", commands)
	}
}

func TestRemoveFTPAccountsRefuses(t *testing.T) {
	tooMany := make([]string, 101)
	for index := range tooMany {
		tooMany[index] = fmt.Sprintf("anna%d", index)
	}
	tests := []struct {
		about  string
		fields rootapi.FTPAccountsFields
	}{
		{"101 names", rootapi.FTPAccountsFields{Username: alice, Domain: aliceDomain, Locals: tooMany}},
		{"a name twice", rootapi.FTPAccountsFields{Username: alice, Domain: aliceDomain, Locals: []string{"anna", "anna"}}},
		{"the anonymous name", rootapi.FTPAccountsFields{Username: alice, Domain: aliceDomain, Locals: []string{"anonymous"}}},
		{"a local part that breaks its rule", rootapi.FTPAccountsFields{Username: alice, Domain: aliceDomain, Locals: []string{"a:b"}}},
		{"a domain that breaks its rule", rootapi.FTPAccountsFields{Username: alice, Domain: "example.org\n", Locals: []string{"anna"}}},
		{"a username that breaks its rule", rootapi.FTPAccountsFields{Username: "../bob12", Domain: aliceDomain, Locals: []string{"anna"}}},
		{"a domain whose record is under another username", rootapi.FTPAccountsFields{Username: alice, Domain: bobDomain, Locals: []string{"carl"}}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := ftpSystem(t)
			file := aliceAnnaLine + aliceAnonymousLine + bobCarlLine
			setAccountFile(t, job, file)

			refused(t, job, rootapi.RemoveFTPAccounts, test.fields)

			checkFTPUntouched(t, job, system, file)
		})
	}
}

func TestRemoveAllFTP(t *testing.T) {
	tests := []struct {
		about    string
		domain   string
		wantFile string
	}{
		{"of a domain, the anonymous line included", aliceDomain, aliceMainLine + bobMainLine + bobCarlLine + aliceOtherLine + bobAnonymousLine},
		{"of the account", "", bobMainLine + bobCarlLine + bobAnonymousLine},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, _ := ftpSystem(t)
			setAccountFile(t, job, aliceMainLine, aliceAnnaLine, bobMainLine, aliceUploadsLine, bobCarlLine, aliceAnonymousLine, aliceOtherLine, bobAnonymousLine)

			ask(t, job, rootapi.RemoveAllFTP, rootapi.DomainFields{Username: alice, Domain: test.domain})

			if file := accountFileOf(t, job); file != test.wantFile {
				t.Errorf("the account file is\n%s\nwant\n%s", file, test.wantFile)
			}
		})
	}
}

func TestRemoveAllFTPKeepsALineOfAnotherAccountInTheDomain(t *testing.T) {
	job, _ := ftpSystem(t)
	bobsLineInAlicesDomain := "stale@example.org:" + ftpHash + ":1002:1002::/home/bob12/domains/example.org:/usr/sbin/nologin\n"
	setAccountFile(t, job, aliceAnnaLine, bobsLineInAlicesDomain)

	ask(t, job, rootapi.RemoveAllFTP, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	if file := accountFileOf(t, job); file != bobsLineInAlicesDomain {
		t.Errorf("the account file is\n%s\nwant bob's line alone", file)
	}
}

func TestSetFTPAccountCountsOnlyTheAccountsLinesTowardsTheDomainsCap(t *testing.T) {
	job, _ := ftpSystem(t)
	lines := make([]string, 0, filerules.MaxFTPAccountsPerDomain)
	for index := 1; index < filerules.MaxFTPAccountsPerDomain; index++ {
		lines = append(lines, fmt.Sprintf("a%d@example.org:%s:1001:1001::/home/alice1/domains/example.org:/usr/sbin/nologin\n", index, ftpHash))
	}
	bobsLineInAlicesDomain := "stale@example.org:" + ftpHash + ":1002:1002::/home/bob12/domains/example.org:/usr/sbin/nologin\n"
	setAccountFile(t, job, append(lines, bobsLineInAlicesDomain)...)

	ask(t, job, rootapi.SetFTPAccount, annaFields("domain"))

	if file := accountFileOf(t, job); !strings.Contains(file, "anna@example.org:") {
		t.Error("the 100th FTP account of the account was not written")
	}
	refused(t, job, rootapi.SetFTPAccount, rootapi.FTPAccountFields{Username: alice, Access: "domain", Domain: aliceDomain, Local: "one-more", Password: ftpPassword})
}

// An account that is half deleted is no panel account any more; its lines still go.
func TestRemoveAllFTPOfAnAccountTheSystemNoLongerHas(t *testing.T) {
	job, _ := ftpSystem(t)
	setAccountFile(t, job, aliceMainLine, bobMainLine)
	job.system = &fakeSystem{}

	ask(t, job, rootapi.RemoveAllFTP, rootapi.DomainFields{Username: alice})

	if file := accountFileOf(t, job); file != bobMainLine {
		t.Errorf("the account file is %q, want bob's line alone", file)
	}
}

func TestRemoveAllFTPRefuses(t *testing.T) {
	tests := []struct {
		about  string
		fields rootapi.DomainFields
	}{
		{"a domain whose record is under another username", rootapi.DomainFields{Username: alice, Domain: bobDomain}},
		{"a domain that breaks its rule", rootapi.DomainFields{Username: alice, Domain: "*.example.org"}},
		{"a username that breaks its rule", rootapi.DomainFields{Username: "alice1/../bob12"}},
		{"no username", rootapi.DomainFields{}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := ftpSystem(t)
			file := aliceMainLine + bobMainLine + bobCarlLine
			setAccountFile(t, job, file)

			refused(t, job, rootapi.RemoveAllFTP, test.fields)

			checkFTPUntouched(t, job, system, file)
		})
	}
}

func TestLockFTPLocksAndOpensEveryHashOfTheAccount(t *testing.T) {
	job, _ := ftpSystem(t)
	open := aliceMainLine + aliceAnnaLine + aliceAnonymousLine + bobMainLine
	setAccountFile(t, job, open)
	locked := strings.Replace(aliceMainLine, ":$6$", ":!$6$", 1) + strings.Replace(aliceAnnaLine, ":$6$", ":!$6$", 1) + aliceAnonymousLine + bobMainLine

	for range 2 {
		ask(t, job, rootapi.LockFTP, rootapi.LockFTPFields{Username: alice, Locked: true})
		if file := accountFileOf(t, job); file != locked {
			t.Errorf("after a lock the account file is\n%s\nwant\n%s", file, locked)
		}
	}
	for range 2 {
		ask(t, job, rootapi.LockFTP, rootapi.LockFTPFields{Username: alice, Locked: false})
		if file := accountFileOf(t, job); file != open {
			t.Errorf("after an unlock the account file is\n%s\nwant\n%s", file, open)
		}
	}
}

func TestLockFTPRefusesAUsernameThatBreaksItsRule(t *testing.T) {
	job, system := ftpSystem(t)
	setAccountFile(t, job, aliceMainLine)

	refused(t, job, rootapi.LockFTP, rootapi.LockFTPFields{Username: "Alice1", Locked: true})

	checkFTPUntouched(t, job, system, aliceMainLine)
}

func TestEndAccountProcessesHasTheCopyEndThem(t *testing.T) {
	job, system := ftpSystem(t)

	ask(t, job, rootapi.EndAccountProcesses, rootapi.UserFields{Username: alice})

	wantTask := AccountTask{Uid: uidOfFakeAccounts, Home: job.path("/home/" + alice), Operation: rootapi.EndAccountProcesses}
	if tasks := system.tasksGiven(); len(tasks) != 1 || !reflect.DeepEqual(tasks[0], wantTask) {
		t.Errorf("gave the account work %+v, want only %+v", tasks, wantTask)
	}
	if !slices.Contains(job.output, "ended the processes of alice1") {
		t.Errorf("output %q does not say so", job.output)
	}
}

func TestEndAccountProcessesRefuses(t *testing.T) {
	tests := []struct {
		about    string
		username string
		prepare  func(system *fakeSystem)
	}{
		{"an account the system does not have", "carol1", func(*fakeSystem) {}},
		{"a system service", alice, func(system *fakeSystem) { system.accounts[alice] = Account{Uid: 0, Gid: 0, Home: "/root"} }},
		{"a user outside the panel's group", alice, func(system *fakeSystem) { system.groupsOf[alice] = []string{alice} }},
		{"processes that could not be ended", alice, func(system *fakeSystem) {
			system.doWork = func(AccountTask) (jsontext.Value, error) { return nil, errors.New("operation not permitted") }
		}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := ftpSystem(t)
			test.prepare(system)

			refused(t, job, rootapi.EndAccountProcesses, rootapi.UserFields{Username: test.username})

			if test.about != "processes that could not be ended" && len(system.tasksGiven()) != 0 {
				t.Errorf("gave the account work %+v, want none", system.tasksGiven())
			}
		})
	}
}

func TestDeleteUserRefusesWhileTheAccountFileHasALineOfIt(t *testing.T) {
	for about, line := range map[string]string{
		"the line named after it":  aliceMainLine,
		"an FTP account of it":     aliceOtherLine,
		"the anonymous line of it": aliceAnonymousLine,
	} {
		t.Run(about, func(t *testing.T) {
			job, system := ftpSystem(t)
			removeAlicesDomains(t, job)
			setAccountFile(t, job, bobMainLine, line)

			err := refused(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

			if !errors.Is(err, errUserHasFTPAccounts) {
				t.Errorf("got error %q, want %q", err, errUserHasFTPAccounts)
			}
			checkFTPUntouched(t, job, system, bobMainLine+line)
		})
	}
}

func TestDeleteUserGoesOnWhenTheAccountFileHasLinesOfOthersOnly(t *testing.T) {
	job, system := ftpSystem(t)
	removeAlicesDomains(t, job)
	// alice12's home begins with alice1's name.
	alice12Line := "alice12:" + ftpHash + ":1003:1003::/home/alice12:/usr/sbin/nologin\n"
	setAccountFile(t, job, bobMainLine, bobCarlLine, alice12Line)

	ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], userdelAlice) {
		t.Errorf("ran %q, want userdel", commands)
	}
}
