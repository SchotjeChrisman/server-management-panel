package rootservice

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

const mailPassword = "correct-horse-battery"

var doveadmHash = []string{"/usr/bin/doveadm", "pw", "-s", "SHA512-CRYPT"}

// doveadmPrintsTheHash answers doveadm pw as doveadm does, and every other command with nothing.
func doveadmPrintsTheHash(command Command) ([]byte, error) {
	if slices.Equal(command.Arguments, doveadmHash[1:]) {
		return []byte("{SHA512-CRYPT}" + mailHash + "\n"), nil
	}
	return nil, nil
}

// mailboxSystem is mailDomainSystem after aliceMail was written.
func mailboxSystem(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	job, system := mailDomainSystem(t)
	writeReplyTexts(t, job)
	ask(t, job, rootapi.WriteMailDomain, aliceMail())
	system.answerCommand = doveadmPrintsTheHash
	system.groupsSet, system.commands, system.inputs = nil, nil, nil
	return job, system
}

func TestSetMailPasswordWritesTheLineOfTheMailboxAndKicksIt(t *testing.T) {
	tests := []struct {
		mailbox  string
		wantLine mailserver.PasswdLine
	}{
		{alice, passwdLine(alice, "/home/alice1", 0)},
		{"info@example.org", aliceMailboxLine("info", 100)},
	}
	for _, test := range tests {
		t.Run(test.mailbox, func(t *testing.T) {
			job, system := mailboxSystem(t)
			other := passwdLine(bob, "/home/bob12", 0)
			old := test.wantLine
			old.Hash = "$6$ponmlkjihgfedcba$" + strings.Repeat("B", 86)
			old.QuotaMB = 3
			writeFile(t, job.path(dovecotPasswdFile), string(mailserver.PasswdFile([]mailserver.PasswdLine{old, other})))

			ask(t, job, rootapi.SetMailPassword, rootapi.MailPasswordFields{Username: alice, Mailbox: test.mailbox, Password: mailPassword})

			want := mailserver.PasswdFile([]mailserver.PasswdLine{test.wantLine, other})
			if passwd := readFile(t, job.path(dovecotPasswdFile)); passwd != string(want) {
				t.Errorf("passwd holds\n%s\nwant\n%s", passwd, want)
			}
			if mode := modeOf(t, job.path(dovecotPasswdFile)); mode != 0o640 {
				t.Errorf("passwd has mode %v", mode)
			}
			if want := job.path(dovecotPasswdFile) + ".new dovecot"; !slices.Equal(system.groupsSet, []string{want}) {
				t.Errorf("set the groups %q, want %q", system.groupsSet, want)
			}
			if commands, want := system.commandsRun(), [][]string{doveadmHash, kick(test.mailbox)}; !slices.EqualFunc(commands, want, slices.Equal) {
				t.Errorf("ran %q, want %q", commands, want)
			}
			if input := system.inputs[0]; input != mailPassword+"\n"+mailPassword+"\n" {
				t.Errorf("doveadm read %q, want the password twice", input)
			}
			for _, command := range system.commandsRun() {
				if slices.ContainsFunc(command, func(argument string) bool { return strings.Contains(argument, mailPassword) }) {
					t.Errorf("the password is an argument of %q", command)
				}
			}
			if output := strings.Join(job.output, "\n"); strings.Contains(output, mailPassword) || strings.Contains(output, mailHash) {
				t.Errorf("the output has the password or the hash: %q", job.output)
			}
		})
	}
}

func TestSetMailPasswordRefusesWhatDoveadmDidNotMakeAHashOf(t *testing.T) {
	answers := map[string]func(Command) ([]byte, error){
		"doveadm failed": func(Command) ([]byte, error) { return []byte("Passwords don't match!\n"), exitedWith(1) },
		"no scheme":      func(Command) ([]byte, error) { return []byte(mailHash + "\n"), nil },
		"another scheme": func(Command) ([]byte, error) {
			return []byte("{SHA256-CRYPT}$5$abcdefghijklmnop$" + strings.Repeat("A", 43) + "\n"), nil
		},
		"two lines": func(Command) ([]byte, error) { return []byte("{SHA512-CRYPT}" + mailHash + "\n:0:0::/root\n"), nil },
		"a short digest": func(Command) ([]byte, error) {
			return []byte("{SHA512-CRYPT}" + mailHash[:len(mailHash)-1] + "\n"), nil
		},
	}
	for about, answer := range answers {
		t.Run(about, func(t *testing.T) {
			job, system := mailboxSystem(t)
			system.answerCommand = answer
			before := readFile(t, job.path(dovecotPasswdFile))

			wantCode(t, job, rootapi.SetMailPassword, rootapi.MailPasswordFields{Username: alice, Mailbox: alice, Password: mailPassword}, rootapi.CodeFailed)

			if passwd := readFile(t, job.path(dovecotPasswdFile)); passwd != before {
				t.Errorf("passwd holds %q, want it as it was", passwd)
			}
			if commands := system.commandsRun(); len(commands) != 1 {
				t.Errorf("ran %q, want doveadm pw alone", commands)
			}
		})
	}
}

func TestSetMailPasswordRefusesFieldsThatBreakARule(t *testing.T) {
	tests := []struct {
		about  string
		fields rootapi.MailPasswordFields
		code   string
	}{
		{"a short password", rootapi.MailPasswordFields{Username: alice, Mailbox: alice, Password: "elevenbytes"}, rootapi.CodeInvalid},
		{"a password with a line break", rootapi.MailPasswordFields{Username: alice, Mailbox: alice, Password: mailPassword + "\n" + mailPassword}, rootapi.CodeInvalid},
		{"a password with a space", rootapi.MailPasswordFields{Username: alice, Mailbox: alice, Password: "correct horse battery"}, rootapi.CodeInvalid},
		{"no account of the panel", rootapi.MailPasswordFields{Username: "carol1", Mailbox: "carol1", Password: mailPassword}, rootapi.CodeInvalid},
		{"another account's own mailbox", rootapi.MailPasswordFields{Username: alice, Mailbox: bob, Password: mailPassword}, rootapi.CodeInvalid},
		{"a mailbox of another account's domain", rootapi.MailPasswordFields{Username: alice, Mailbox: "info@bob.example", Password: mailPassword}, rootapi.CodeInvalid},
		{"a mailbox name that breaks its rule", rootapi.MailPasswordFields{Username: alice, Mailbox: "../info@example.org", Password: mailPassword}, rootapi.CodeInvalid},
		{"a domain that breaks its rule", rootapi.MailPasswordFields{Username: alice, Mailbox: "info@../../etc", Password: mailPassword}, rootapi.CodeInvalid},
		{"a mailbox the domain does not have", rootapi.MailPasswordFields{Username: alice, Mailbox: "team@example.org", Password: mailPassword}, rootapi.CodeMissing},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, _ := mailboxSystem(t)
			before := filesOf(t, job)

			wantCode(t, job, rootapi.SetMailPassword, test.fields, test.code)

			checkNothingWasDone(t, job, before)
		})
	}
}

func TestAKickThatFailsWhileDovecotDoesNotRunIsFine(t *testing.T) {
	tests := []struct {
		about       string
		isActiveErr error
		wantRefused bool
	}{
		{"Dovecot does not run", exitedWith(3), false},
		{"Dovecot runs", nil, true},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system := mailboxSystem(t)
			system.answerCommand = func(command Command) ([]byte, error) {
				switch {
				case slices.Contains(command.Arguments, "kick"):
					return []byte("Error: Couldn't connect to anvil\n"), exitedWith(75)
				case slices.Contains(command.Arguments, "is-active"):
					return nil, test.isActiveErr
				}
				return doveadmPrintsTheHash(command)
			}
			fields := rootapi.MailPasswordFields{Username: alice, Mailbox: alice, Password: mailPassword}

			if test.wantRefused {
				wantCode(t, job, rootapi.SetMailPassword, fields, rootapi.CodeFailed)
			} else {
				ask(t, job, rootapi.SetMailPassword, fields)
			}

			if commands, want := system.commandsRun(), [][]string{doveadmHash, kick(alice), dovecotIsActive}; !slices.EqualFunc(commands, want, slices.Equal) {
				t.Errorf("ran %q, want %q", commands, want)
			}
		})
	}
}

func TestLockMainMailboxPutsTheUsernameIntoLockedAndKeptOutAndKicksIt(t *testing.T) {
	job, system := mailDomainSystem(t)
	writeFile(t, job.path(dovecotLockedFile), "bob12\n")
	writeFile(t, job.path(mailKeptOutFile), "1002: bob12\n")

	ask(t, job, rootapi.LockMainMailbox, rootapi.LockMainMailboxFields{Username: alice, Locked: true})
	ask(t, job, rootapi.LockMainMailbox, rootapi.LockMainMailboxFields{Username: alice, Locked: true})

	if locked := readFile(t, job.path(dovecotLockedFile)); locked != "bob12\nalice1\n" {
		t.Errorf("locked holds %q", locked)
	}
	if keptOut, want := readFile(t, job.path(mailKeptOutFile)), fmt.Sprintf("1002: bob12\n%d: alice1\n", uidOfFakeAccounts); keptOut != want {
		t.Errorf("kept_out holds %q, want %q", keptOut, want)
	}
	if mode := modeOf(t, job.path(mailKeptOutFile)); mode != 0o640 {
		t.Errorf("kept_out has mode %v, want 0640", mode)
	}
	if want := job.path(mailKeptOutFile) + newFileSuffix + " " + eximGroup; !slices.Contains(system.groupsSet, want) {
		t.Errorf("gave %q, want kept_out to Exim's group as a new file", system.groupsSet)
	}
	if commands, want := system.commandsRun(), [][]string{kick(alice), kick(alice)}; !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, want)
	}
	system.commands = nil

	ask(t, job, rootapi.LockMainMailbox, rootapi.LockMainMailboxFields{Username: alice, Locked: false})

	if locked := readFile(t, job.path(dovecotLockedFile)); locked != "bob12\n" {
		t.Errorf("unlocked, locked holds %q", locked)
	}
	if keptOut := readFile(t, job.path(mailKeptOutFile)); keptOut != "1002: bob12\n" {
		t.Errorf("unlocked, kept_out holds %q", keptOut)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("unlocking ran %q", commands)
	}
}

// Rule: an account without a domain, such as an admin, has no mailbox yet and is locked all the
// same, as the start-up run locks every account that is kept out.
func TestLockMainMailboxLocksAnAccountWithoutADomain(t *testing.T) {
	job, _ := accountWithoutDomains(t)

	ask(t, job, rootapi.LockMainMailbox, rootapi.LockMainMailboxFields{Username: alice, Locked: true})

	if locked := readFile(t, job.path(dovecotLockedFile)); locked != "alice1\n" {
		t.Errorf("locked holds %q", locked)
	}
	if keptOut, want := readFile(t, job.path(mailKeptOutFile)), fmt.Sprintf("%d: alice1\n", uidOfFakeAccounts); keptOut != want {
		t.Errorf("kept_out holds %q, want %q", keptOut, want)
	}
}

func TestLockMainMailboxRefusesANameThatIsNoPanelAccount(t *testing.T) {
	for _, username := range []string{"", "Alice1", "alice1\nroot", "info@example.org", "root", "nobody1", "ubuntu"} {
		job, system := mailDomainSystem(t)
		system.groupsOf["ubuntu"] = []string{"ubuntu"}
		before := filesOf(t, job)

		for _, isLocked := range []bool{true, false} {
			wantCode(t, job, rootapi.LockMainMailbox, rootapi.LockMainMailboxFields{Username: username, Locked: isLocked}, rootapi.CodeInvalid)
		}

		checkNothingWasDone(t, job, before)
		if commands := system.commandsRun(); len(commands) != 0 {
			t.Errorf("%q: ran %q", username, commands)
		}
	}
}

func TestSetMailTextWritesTheTextAsANewFileWithItsGroup(t *testing.T) {
	job, system := mailboxSystem(t)

	ask(t, job, rootapi.SetMailText, rootapi.MailTextFields{Username: alice, Domain: aliceDomain, Kind: rootapi.MailTextVacation, Name: alice, Text: "Away\r\nuntil Monday."})

	file := mailTextFile(aliceDomain, rootapi.MailTextVacation, alice)
	if text := readFile(t, job.path(file)); text != "Away\nuntil Monday.\n" {
		t.Errorf("%s holds %q", file, text)
	}
	if mode := modeOf(t, job.path(file)); mode != 0o640 {
		t.Errorf("%s has mode %v", file, mode)
	}
	want := []string{job.path(mailTextFolder(aliceDomain, rootapi.MailTextVacation)) + " Debian-exim", job.path(file) + ".new Debian-exim"}
	if !slices.Equal(system.groupsSet, want) {
		t.Errorf("set the groups %q, want %q", system.groupsSet, want)
	}
}

func TestSetMailTextRefusesFieldsThatBreakARule(t *testing.T) {
	text := func(change func(fields *rootapi.MailTextFields)) rootapi.MailTextFields {
		fields := rootapi.MailTextFields{Username: alice, Domain: aliceDomain, Kind: rootapi.MailTextAutoresponder, Name: "info", Text: "Back soon."}
		change(&fields)
		return fields
	}
	tests := []struct {
		about  string
		fields rootapi.MailTextFields
		code   string
	}{
		{"another kind", text(func(fields *rootapi.MailTextFields) { fields.Kind = "forwarder" }), rootapi.CodeInvalid},
		{"a name with a path", text(func(fields *rootapi.MailTextFields) { fields.Name = "../../names" }), rootapi.CodeInvalid},
		{"no text", text(func(fields *rootapi.MailTextFields) { fields.Text = "" }), rootapi.CodeInvalid},
		{"a text of 4097 bytes", text(func(fields *rootapi.MailTextFields) { fields.Text = strings.Repeat("a", 4097) }), rootapi.CodeInvalid},
		{"a text with a control character", text(func(fields *rootapi.MailTextFields) { fields.Text = "Back\x00soon." }), rootapi.CodeInvalid},
		{"another account's domain", text(func(fields *rootapi.MailTextFields) { fields.Domain = bobDomain }), rootapi.CodeInvalid},
		{"a domain without its folder", text(func(fields *rootapi.MailTextFields) {}), rootapi.CodeMissing},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, _ := mailDomainSystem(t)
			before := filesOf(t, job)

			wantCode(t, job, rootapi.SetMailText, test.fields, test.code)

			checkNothingWasDone(t, job, before)
		})
	}
}

func TestSetMailTextWritesAVacationOnlyForAMailboxOfTheDomain(t *testing.T) {
	vacation := func(name string) rootapi.MailTextFields {
		return rootapi.MailTextFields{Username: alice, Domain: aliceDomain, Kind: rootapi.MailTextVacation, Name: name, Text: "Away."}
	}
	t.Run("a name that is no mailbox", func(t *testing.T) {
		job, _ := mailboxSystem(t)
		before := filesOf(t, job)

		wantCode(t, job, rootapi.SetMailText, vacation("zzz9"), rootapi.CodeMissing)

		checkNothingWasDone(t, job, before)
	})
	for _, name := range []string{"info", alice} {
		t.Run(name, func(t *testing.T) {
			job, _ := mailboxSystem(t)

			ask(t, job, rootapi.SetMailText, vacation(name))

			if text := readFile(t, job.path(mailTextFile(aliceDomain, rootapi.MailTextVacation, name))); text != "Away.\n" {
				t.Errorf("the vacation of %s holds %q", name, text)
			}
		})
	}
}

func TestServerLogsNoMailPasswordAndNoMailText(t *testing.T) {
	const secret = "s3cret-horse-battery"
	requests := []string{
		`{"operation":"set_mail_password","fields":{"username":"alice1","mailbox":"alice1","password":"` + secret + `"}}`,
		`{"operation":"set_mail_password","fields":{"username":"alice1","mailbox":"alice1","password":"` + secret + ` "}}`,
		`{"operation":"set_mail_text","fields":{"username":"alice1","domain":"example.org","kind":"vacation","name":"alice1","text":"` + secret + `"}}`,
	}
	for _, request := range requests {
		system := &fakeSystem{callerUid: webUid, groupsOf: twoAccounts().groupsOf, paths: []string{eximProgram, doveadmProgram}, answerCommand: doveadmPrintsTheHash}
		server, logged := newTestServer(t, system)
		mailJob := &job{system: system, fileRoot: server.fileRoot}
		for _, folder := range []string{mailDomainFolder(aliceDomain), dovecotFolder} {
			writeFile(t, mailJob.path(folder+"/.keep"), "")
		}
		for _, file := range []string{mailNamesFile, mailLocalFile, dovecotPasswdFile, dovecotLockedFile, recordFile(alice, aliceDomain)} {
			writeFile(t, mailJob.path(file), "")
		}

		line := answerLine(t, server, write(request+"\n"))

		if !strings.HasPrefix(logged.String(), `"set_mail_`) || strings.Count(logged.String(), "\n") != 1 {
			t.Errorf("logged %q, want one line", logged.String())
		}
		if strings.Contains(logged.String(), secret) || strings.Contains(logged.String(), mailHash) {
			t.Errorf("the log has the password, the hash or the text: %q", logged.String())
		}
		if strings.Contains(line, secret) || strings.Contains(line, mailHash) {
			t.Errorf("the answer has the password, the hash or the text: %q", line)
		}
	}
}
