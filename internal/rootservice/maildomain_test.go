package rootservice

import (
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

var (
	// mailHash is a hash in the form doveadm prints, without its scheme.
	mailHash        = "$6$abcdefghijklmnop$" + strings.Repeat("A", 86)
	dovecotIsActive = []string{"/usr/bin/systemctl", "is-active", "--quiet", "dovecot.service"}
)

func kick(signInName string) []string {
	return []string{"/usr/bin/doveadm", "-c", "/etc/dovecot/server-panel/dovecot.conf", "kick", signInName}
}

// mailDomainSystem is a machine after the mail server's install step on which alice1 has the
// domain example.org and bob12 the domain bob.example.
func mailDomainSystem(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	job, system := mailSystem(t)
	for _, file := range []string{mailNamesFile, mailLocalFile, mailKeptOutFile, dovecotPasswdFile, dovecotLockedFile} {
		writeFile(t, job.path(file), "")
	}
	if err := os.MkdirAll(job.path(mailNotesFolder), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, job.path(recordFile(alice, aliceDomain)), "")
	writeFile(t, job.path(recordFile(bob, bobDomain)), "")
	return job, system
}

// aliceMail is a write_mail_domain request with something of everything.
func aliceMail() rootapi.MailDomainFields {
	return rootapi.MailDomainFields{
		Username: alice, Domain: aliceDomain, Address: address, Pointers: []string{alicePointer}, Local: true,
		Mailboxes:        []rootapi.Mailbox{{Name: "info", SizeMB: 100}, {Name: "sales", SizeMB: 0}},
		Forwarders:       []rootapi.Forwarder{{Name: "team", Destination: "info@example.org,anna@elsewhere.example"}},
		Autoresponders:   []rootapi.Autoresponder{{Name: "info", CC: "boss@elsewhere.example"}},
		Vacations:        []rootapi.Vacation{{Name: "sales", Start: 1765400000, End: 1766000000}},
		CatchAll:         "info@example.org",
		BlockedAddresses: []string{"spam@spam.example"}, BlockedDomains: []string{"spam.example"},
		BlockedWords: []string{"cheap pills"}, MaxKB: 10240, Adult: true,
	}
}

// emptyMail is a write_mail_domain request for a domain with nothing in its mail.
func emptyMail() rootapi.MailDomainFields {
	return rootapi.MailDomainFields{Username: alice, Domain: aliceDomain, Address: address, Local: true}
}

// writeReplyTexts puts the text files of aliceMail's autoresponder and vacation message in place,
// as set_mail_text does.
func writeReplyTexts(t *testing.T, job *job) {
	t.Helper()
	writeFile(t, job.path(mailTextFile(aliceDomain, rootapi.MailTextAutoresponder, "info")), "Back soon.\n")
	writeFile(t, job.path(mailTextFile(aliceDomain, rootapi.MailTextVacation, "sales")), "On holiday.\n")
}

func passwdLine(signInName, folder string, quotaMB int) mailserver.PasswdLine {
	return mailserver.PasswdLine{SignInName: signInName, Hash: mailHash, Uid: uidOfFakeAccounts, Gid: uidOfFakeAccounts, Folder: folder, QuotaMB: quotaMB}
}

func aliceMailboxLine(name string, quotaMB int) mailserver.PasswdLine {
	return passwdLine(mailrules.SignInName(name, aliceDomain), mailrules.MailboxFolder(alice, aliceDomain, name), quotaMB)
}

func nameLine(name, username, domain string) mailserver.NameLine {
	return mailserver.NameLine{Name: name, Username: username, Domain: domain, Address: address}
}

func indexOfGroupSet(system *fakeSystem, file string) int {
	return slices.IndexFunc(system.groupsSet, func(set string) bool { return strings.HasSuffix(set, file+newFileSuffix+" "+eximGroup) })
}

func TestWriteMailDomainWritesTheLookupFilesBeforeTheNames(t *testing.T) {
	tests := map[string]rootapi.MailDomainFields{"a domain with everything": aliceMail(), "a domain with nothing": emptyMail()}
	for about, fields := range tests {
		t.Run(about, func(t *testing.T) {
			job, system := mailDomainSystem(t)
			writeReplyTexts(t, job)

			ask(t, job, rootapi.WriteMailDomain, fields)

			domain, err := checkMailDomain(fields)
			if err != nil {
				t.Fatal(err)
			}
			wantLines := nameLinesOf(fields)
			lookupFiles := mailserver.LookupFiles(domain)
			if len(lookupFiles) != 6 {
				t.Fatalf("got %d lookup files, want six", len(lookupFiles))
			}
			namesAt := indexOfGroupSet(system, mailNamesFile)
			for _, file := range lookupFiles {
				path := mailDomainFolder(aliceDomain) + "/" + file.Name
				if content := readFile(t, job.path(path)); content != string(file.Content) {
					t.Errorf("%s holds %q, want %q", path, content, file.Content)
				}
				if mode := modeOf(t, job.path(path)); mode != 0o640 {
					t.Errorf("%s has mode %v, want 0640", path, mode)
				}
				if at := indexOfGroupSet(system, path); at < 0 || at > namesAt {
					t.Errorf("%s was given its group at %d, names at %d; want the lookup file first, as a new file", path, at, namesAt)
				}
			}
			for _, file := range []string{mailNamesFile, mailLocalFile} {
				if content := readFile(t, job.path(file)); content != string(mailserver.NamesFile(wantLines)) {
					t.Errorf("%s holds %q, want the lines of the domain and its pointers", file, content)
				}
			}
			if mode := modeOf(t, job.path(mailDomainFolder(aliceDomain))); mode != fs.ModeDir|0o750 {
				t.Errorf("the domain's folder has mode %v", mode)
			}
			if mode := modeOf(t, job.path(mailNotesFolderOf(aliceDomain))); mode != fs.ModeDir|0o750 {
				t.Errorf("the folder of Exim's notes has mode %v", mode)
			}
			if want := job.path(mailNotesFolderOf(aliceDomain)) + " Debian-exim"; !slices.Contains(system.ownersSet, want) {
				t.Errorf("gave %q, want the folder of Exim's notes to Exim's user", system.ownersSet)
			}
			checkNoNewMailFiles(t, job)
		})
	}
}

func TestWriteMailDomainSentTwiceChangesNothingTheSecondTime(t *testing.T) {
	job, system := mailDomainSystem(t)
	writeReplyTexts(t, job)
	writeFile(t, job.path(dovecotPasswdFile), string(mailserver.PasswdFile([]mailserver.PasswdLine{aliceMailboxLine("gone", 5)})))
	fields := aliceMail()
	fields.Suspended = true
	ask(t, job, rootapi.WriteMailDomain, fields)
	before := filesOf(t, job)
	system.groupsSet, system.commands, system.inputs = nil, nil, nil

	ask(t, job, rootapi.WriteMailDomain, fields)

	if filesAfter := filesOf(t, job); !reflect.DeepEqual(filesAfter, before) {
		t.Errorf("the files changed:\nbefore: %q\nafter:  %q", before, filesAfter)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want nobody kicked", commands)
	}
	for _, set := range system.groupsSet {
		if strings.Contains(set, newFileSuffix+" ") {
			t.Errorf("wrote a new file: %s", set)
		}
	}
}

func TestWriteMailDomainMatchesPasswdToTheMailboxes(t *testing.T) {
	job, system := mailDomainSystem(t)
	writeReplyTexts(t, job)
	ownMailbox := passwdLine(alice, mailrules.MainMailboxFolder(alice), 0)
	otherDomain := passwdLine("info@other.example", mailrules.MailboxFolder(alice, "other.example", "info"), 7)
	bobsFolder := passwdLine("sales@example.org", mailrules.MailboxFolder(bob, aliceDomain, "sales"), 0)
	writeFile(t, job.path(dovecotPasswdFile), string(mailserver.PasswdFile([]mailserver.PasswdLine{
		ownMailbox, aliceMailboxLine("info", 5), aliceMailboxLine("gone", 5), otherDomain, bobsFolder,
	})))

	ask(t, job, rootapi.WriteMailDomain, aliceMail())

	want := mailserver.PasswdFile([]mailserver.PasswdLine{ownMailbox, aliceMailboxLine("info", 100), otherDomain})
	if passwd := readFile(t, job.path(dovecotPasswdFile)); passwd != string(want) {
		t.Errorf("passwd holds\n%s\nwant\n%s", passwd, want)
	}
	if commands, want := system.commandsRun(), [][]string{kick("gone@example.org"), kick("sales@example.org")}; !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want the two names that lost their line kicked", commands)
	}
}

func TestWriteMailDomainLocksTheMailboxesOfASuspendedDomain(t *testing.T) {
	job, system := mailDomainSystem(t)
	writeReplyTexts(t, job)
	writeFile(t, job.path(dovecotLockedFile), "bob12\ninfo@example.org\nold@example.org\n")
	fields := aliceMail()
	fields.Suspended = true

	ask(t, job, rootapi.WriteMailDomain, fields)

	if locked := readFile(t, job.path(dovecotLockedFile)); locked != "bob12\ninfo@example.org\nsales@example.org\n" {
		t.Errorf("locked holds %q, want every mailbox of the domain and the others' lines", locked)
	}
	if commands, want := system.commandsRun(), [][]string{kick("sales@example.org")}; !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want the mailbox that came into locked kicked", commands)
	}
	wantLines := nameLinesOf(fields)
	if !wantLines[0].IsSuspended || readFile(t, job.path(mailNamesFile)) != string(mailserver.NamesFile(wantLines)) {
		t.Errorf("names holds %q, want the lines marked suspended", readFile(t, job.path(mailNamesFile)))
	}
	system.commands = nil

	ask(t, job, rootapi.WriteMailDomain, aliceMail())

	if locked := readFile(t, job.path(dovecotLockedFile)); locked != "bob12\n" {
		t.Errorf("after the domain's suspension ended, locked holds %q", locked)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want nobody kicked", commands)
	}
}

func TestWriteMailDomainGivesNamesAndLocalTheDomainsLinesOnly(t *testing.T) {
	job, _ := mailDomainSystem(t)
	writeReplyTexts(t, job)
	others := []mailserver.NameLine{nameLine(bobDomain, bob, bobDomain)}
	oldPointer := nameLine("old.example", alice, aliceDomain)
	writeFile(t, job.path(mailNamesFile), string(mailserver.NamesFile(append(others, oldPointer))))
	writeFile(t, job.path(mailLocalFile), string(mailserver.NamesFile(append(others, oldPointer))))
	fields := aliceMail()
	fields.Local = false

	ask(t, job, rootapi.WriteMailDomain, fields)

	if names, want := readFile(t, job.path(mailNamesFile)), mailserver.NamesFile(append(others, nameLinesOf(fields)...)); names != string(want) {
		t.Errorf("names holds\n%s\nwant\n%s", names, want)
	}
	if local, want := readFile(t, job.path(mailLocalFile)), mailserver.NamesFile(others); local != string(want) {
		t.Errorf("local holds\n%s\nwant the other domains' lines alone", local)
	}
}

func TestWriteMailDomainRemovesTheTextsAndNotesOfRepliesThatAreGone(t *testing.T) {
	job, _ := mailDomainSystem(t)
	writeReplyTexts(t, job)
	kept := []string{
		mailTextFile(aliceDomain, rootapi.MailTextAutoresponder, "info"), mailTextFile(aliceDomain, rootapi.MailTextVacation, "sales"),
		mailNotesFolderOf(aliceDomain) + "/info.autoresponder", mailNotesFolderOf(aliceDomain) + "/sales.vacation",
	}
	gone := []string{
		mailTextFile(aliceDomain, rootapi.MailTextAutoresponder, "old"), mailTextFile(aliceDomain, rootapi.MailTextVacation, "info"),
		mailNotesFolderOf(aliceDomain) + "/old.autoresponder", mailNotesFolderOf(aliceDomain) + "/info.vacation",
	}
	for _, file := range append(kept[2:], gone...) {
		writeFile(t, job.path(file), "")
	}

	ask(t, job, rootapi.WriteMailDomain, aliceMail())

	for _, file := range kept {
		if isThere, _ := exists(job.path(file)); !isThere {
			t.Errorf("%s was removed, want it kept", file)
		}
	}
	for _, file := range gone {
		if isThere, _ := exists(job.path(file)); isThere {
			t.Errorf("%s is there, want it removed", file)
		}
	}
}

func TestWriteMailDomainRefusesFieldsThatBreakARule(t *testing.T) {
	many := func(count int, item func(number int) string) []string {
		items := make([]string, count)
		for index := range items {
			items[index] = item(index)
		}
		return items
	}
	tests := []struct {
		about  string
		change func(fields *rootapi.MailDomainFields)
		code   string
	}{
		{"a domain that breaks its rule", func(fields *rootapi.MailDomainFields) { fields.Domain = "Example.org" }, rootapi.CodeInvalid},
		{"another account's domain", func(fields *rootapi.MailDomainFields) { fields.Domain = bobDomain }, rootapi.CodeInvalid},
		{"a loopback address", func(fields *rootapi.MailDomainFields) { fields.Address = "127.0.0.2" }, rootapi.CodeInvalid},
		{"no address at all", func(fields *rootapi.MailDomainFields) { fields.Address = "0.0.0.0" }, rootapi.CodeInvalid},
		{"an address that is not dotted", func(fields *rootapi.MailDomainFields) { fields.Address = "203.0.113" }, rootapi.CodeInvalid},
		{"a pointer that breaks its rule", func(fields *rootapi.MailDomainFields) { fields.Pointers = []string{"example.net\nevil: user=root"} }, rootapi.CodeInvalid},
		{"the domain as its own pointer", func(fields *rootapi.MailDomainFields) { fields.Pointers = []string{aliceDomain} }, rootapi.CodeInvalid},
		{"a pointer twice", func(fields *rootapi.MailDomainFields) { fields.Pointers = []string{alicePointer, alicePointer} }, rootapi.CodeInvalid},
		{"too many pointers", func(fields *rootapi.MailDomainFields) {
			fields.Pointers = many(51, func(number int) string { return fmt.Sprintf("p%d.example", number) })
		}, rootapi.CodeTooMany},
		{"a mailbox name with a capital", func(fields *rootapi.MailDomainFields) { fields.Mailboxes[0].Name = "Info" }, rootapi.CodeInvalid},
		{"a mailbox named after a route", func(fields *rootapi.MailDomainFields) { fields.Mailboxes[0].Name = "create" }, rootapi.CodeInvalid},
		{"a mailbox named after the account", func(fields *rootapi.MailDomainFields) { fields.Mailboxes[0].Name = alice }, rootapi.CodeInvalid},
		{"a mailbox name with a path in it", func(fields *rootapi.MailDomainFields) { fields.Mailboxes[0].Name = "../../etc" }, rootapi.CodeInvalid},
		{"a negative size", func(fields *rootapi.MailDomainFields) { fields.Mailboxes[0].SizeMB = -1 }, rootapi.CodeInvalid},
		{"a size above the most", func(fields *rootapi.MailDomainFields) { fields.Mailboxes[0].SizeMB = 1000001 }, rootapi.CodeInvalid},
		{"a mailbox twice", func(fields *rootapi.MailDomainFields) { fields.Mailboxes[1].Name = "info" }, rootapi.CodeInvalid},
		{"a forwarder named as a mailbox", func(fields *rootapi.MailDomainFields) { fields.Forwarders[0].Name = "sales" }, rootapi.CodeInvalid},
		{"a forwarder named after the account", func(fields *rootapi.MailDomainFields) { fields.Forwarders[0].Name = alice }, rootapi.CodeInvalid},
		{"a forwarder to a program", func(fields *rootapi.MailDomainFields) { fields.Forwarders[0].Destination = "|/bin/sh" }, rootapi.CodeInvalid},
		{"a forwarder to an include", func(fields *rootapi.MailDomainFields) { fields.Forwarders[0].Destination = ":include:/etc/passwd" }, rootapi.CodeInvalid},
		{"a forwarder's addresses with a space", func(fields *rootapi.MailDomainFields) {
			fields.Forwarders[0].Destination = "info@example.org, anna@elsewhere.example"
		}, rootapi.CodeInvalid},
		{"an autoresponder name that breaks its rule", func(fields *rootapi.MailDomainFields) { fields.Autoresponders[0].Name = "in fo" }, rootapi.CodeInvalid},
		{"a CC that breaks its rule", func(fields *rootapi.MailDomainFields) { fields.Autoresponders[0].CC = "${run{/bin/id}}@example.org" }, rootapi.CodeInvalid},
		{"an autoresponder twice", func(fields *rootapi.MailDomainFields) {
			fields.Autoresponders = append(fields.Autoresponders, fields.Autoresponders[0])
		}, rootapi.CodeInvalid},
		{"a vacation message of no mailbox", func(fields *rootapi.MailDomainFields) { fields.Vacations[0].Name = "team" }, rootapi.CodeInvalid},
		{"a vacation message that ends before it starts", func(fields *rootapi.MailDomainFields) { fields.Vacations[0].End = fields.Vacations[0].Start }, rootapi.CodeInvalid},
		{"a vacation message before 1970", func(fields *rootapi.MailDomainFields) { fields.Vacations[0].Start = 0 }, rootapi.CodeInvalid},
		{"a vacation message after 2106", func(fields *rootapi.MailDomainFields) { fields.Vacations[0].End = 4294967296 }, rootapi.CodeInvalid},
		{"a vacation message twice", func(fields *rootapi.MailDomainFields) {
			fields.Vacations = append(fields.Vacations, fields.Vacations[0])
		}, rootapi.CodeInvalid},
		{"a catch-all that breaks its rule", func(fields *rootapi.MailDomainFields) { fields.CatchAll = ":fail:" }, rootapi.CodeInvalid},
		{"a catch-all at the domain that is no mailbox or forwarder", func(fields *rootapi.MailDomainFields) { fields.CatchAll = "nobody@example.org" }, rootapi.CodeInvalid},
		{"a catch-all at a pointer that is no mailbox or forwarder", func(fields *rootapi.MailDomainFields) { fields.CatchAll = "nobody@" + alicePointer }, rootapi.CodeInvalid},
		{"a catch-all at the domain named only by an autoresponder", func(fields *rootapi.MailDomainFields) {
			fields.Autoresponders[0].Name = "away"
			fields.CatchAll = "away@example.org"
		}, rootapi.CodeInvalid},
		{"a blocked address with a capital", func(fields *rootapi.MailDomainFields) { fields.BlockedAddresses[0] = "Spam@spam.example" }, rootapi.CodeInvalid},
		{"a blocked domain that breaks its rule", func(fields *rootapi.MailDomainFields) { fields.BlockedDomains[0] = "spam" }, rootapi.CodeInvalid},
		{"a blocked word with a pattern sign", func(fields *rootapi.MailDomainFields) { fields.BlockedWords[0] = "cheap.*" }, rootapi.CodeInvalid},
		{"a block twice", func(fields *rootapi.MailDomainFields) {
			fields.BlockedWords = append(fields.BlockedWords, "cheap pills")
		}, rootapi.CodeInvalid},
		{"a negative size block", func(fields *rootapi.MailDomainFields) { fields.MaxKB = -1 }, rootapi.CodeInvalid},
		{"a size block above the largest message", func(fields *rootapi.MailDomainFields) { fields.MaxKB = 51201 }, rootapi.CodeInvalid},
		{"too many mailboxes", func(fields *rootapi.MailDomainFields) {
			fields.Vacations = nil
			fields.Mailboxes = nil
			for number := range 501 {
				fields.Mailboxes = append(fields.Mailboxes, rootapi.Mailbox{Name: fmt.Sprintf("m%d", number)})
			}
		}, rootapi.CodeTooMany},
		{"too many forwarders", func(fields *rootapi.MailDomainFields) {
			fields.Forwarders = nil
			for number := range 501 {
				fields.Forwarders = append(fields.Forwarders, rootapi.Forwarder{Name: fmt.Sprintf("f%d", number), Destination: ":blackhole:"})
			}
		}, rootapi.CodeTooMany},
		{"too many autoresponders", func(fields *rootapi.MailDomainFields) {
			fields.Autoresponders = nil
			for number := range 501 {
				fields.Autoresponders = append(fields.Autoresponders, rootapi.Autoresponder{Name: fmt.Sprintf("a%d", number)})
			}
		}, rootapi.CodeTooMany},
		{"too many blocks", func(fields *rootapi.MailDomainFields) {
			fields.BlockedWords = many(200, func(number int) string { return fmt.Sprintf("word%d", number) })
		}, rootapi.CodeTooMany},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, _ := mailDomainSystem(t)
			writeReplyTexts(t, job)
			before := filesOf(t, job)
			fields := aliceMail()
			test.change(&fields)

			wantCode(t, job, rootapi.WriteMailDomain, fields, test.code)

			checkNothingWasDone(t, job, before)
		})
	}
}

// Rule: a catch-all at the domain or a pointer names a mailbox, a forwarder or the account's own
// mailbox, as Exim reads the part before "@"; an address elsewhere may be any outside address.
func TestWriteMailDomainTakesACatchAllThatNamesWhereMailGoes(t *testing.T) {
	for _, catchAll := range []string{"", ":blackhole:", "info@example.org", "Info@example.org", "team@" + alicePointer, alice + "@example.org", "nobody@elsewhere.example"} {
		job, _ := mailDomainSystem(t)
		writeReplyTexts(t, job)
		fields := aliceMail()
		fields.CatchAll = catchAll

		ask(t, job, rootapi.WriteMailDomain, fields)
	}
}

func TestWriteMailDomainRefusesNamesTheMailServerHasForOthers(t *testing.T) {
	tests := []struct {
		about   string
		prepare func(t *testing.T, job *job)
		code    string
	}{
		{"a pointer that is another account's domain", func(t *testing.T, job *job) {
			writeFile(t, job.path(recordFile(bob, alicePointer)), "")
		}, rootapi.CodeExists},
		{"a pointer that is a domain of the same account", func(t *testing.T, job *job) {
			writeFile(t, job.path(recordFile(alice, alicePointer)), "")
		}, rootapi.CodeExists},
		{"a pointer whose line points at another domain", func(t *testing.T, job *job) {
			writeFile(t, job.path(mailNamesFile), string(mailserver.NamesFile([]mailserver.NameLine{nameLine(alicePointer, bob, bobDomain)})))
		}, rootapi.CodeExists},
		{"the domain with a line of another account", func(t *testing.T, job *job) {
			writeFile(t, job.path(mailNamesFile), string(mailserver.NamesFile([]mailserver.NameLine{nameLine(aliceDomain, bob, aliceDomain)})))
		}, rootapi.CodeExists},
		{"a text that is not there", func(t *testing.T, job *job) {
			if err := os.Remove(job.path(mailTextFile(aliceDomain, rootapi.MailTextVacation, "sales"))); err != nil {
				t.Fatal(err)
			}
		}, rootapi.CodeMissing},
		{"a text that is a folder", func(t *testing.T, job *job) {
			path := job.path(mailTextFile(aliceDomain, rootapi.MailTextAutoresponder, "info"))
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o750); err != nil {
				t.Fatal(err)
			}
		}, rootapi.CodeMissing},
		{"a names file the panel did not write", func(t *testing.T, job *job) {
			writeFile(t, job.path(mailNamesFile), "example.org: user=root\n")
		}, rootapi.CodeFailed},
		{"a passwd file the panel did not write", func(t *testing.T, job *job) {
			writeFile(t, job.path(dovecotPasswdFile), "root:x:0:0::/root::\n")
		}, rootapi.CodeFailed},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, _ := mailDomainSystem(t)
			writeReplyTexts(t, job)
			test.prepare(t, job)
			before := filesOf(t, job)

			wantCode(t, job, rootapi.WriteMailDomain, aliceMail(), test.code)

			checkNothingWasDone(t, job, before)
		})
	}
}

func TestMailOperationsWithoutTheMailServerAreUnreachable(t *testing.T) {
	requests := map[rootapi.Operation]any{
		rootapi.WriteMailDomain:   emptyMail(),
		rootapi.SetMailText:       rootapi.MailTextFields{Username: alice, Domain: aliceDomain, Kind: rootapi.MailTextAutoresponder, Name: "info", Text: "Back soon."},
		rootapi.SetMailPassword:   rootapi.MailPasswordFields{Username: alice, Mailbox: alice, Password: mailPassword},
		rootapi.RemoveMailFolders: rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: []string{"old"}},
		rootapi.ReadMailUsage:     rootapi.DomainFields{Username: alice, Domain: aliceDomain},
	}
	for operation, fields := range requests {
		t.Run(string(operation), func(t *testing.T) {
			job, system := mailDomainSystem(t)
			system.paths = []string{eximProgram}
			before := filesOf(t, job)

			wantCode(t, job, operation, fields, rootapi.CodeUnreachable)

			checkNothingWasDone(t, job, before)
		})
	}
}

func TestMailOperationsWithoutTheMailServerDoNothing(t *testing.T) {
	requests := map[rootapi.Operation]any{
		rootapi.LockMainMailbox:  rootapi.LockMainMailboxFields{Username: alice, Locked: true},
		rootapi.RemoveMailDomain: rootapi.DomainFields{Username: alice, Domain: aliceDomain},
		rootapi.DeleteUser:       rootapi.UserFields{Username: "carol1"},
	}
	for operation, fields := range requests {
		t.Run(string(operation), func(t *testing.T) {
			job, system := mailDomainSystem(t)
			system.paths = []string{doveadmProgram}
			writeFile(t, job.path(dovecotPasswdFile), string(mailserver.PasswdFile([]mailserver.PasswdLine{passwdLine("carol1", "/home/carol1", 0)})))
			before := filesOf(t, job)

			ask(t, job, operation, fields)

			checkNothingWasDone(t, job, before)
		})
	}
}
