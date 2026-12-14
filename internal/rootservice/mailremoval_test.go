package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

func TestRemoveMailFoldersHasTheCopyRemoveTheFolders(t *testing.T) {
	job, system := mailboxSystem(t)

	ask(t, job, rootapi.RemoveMailFolders, rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: []string{"old", "older"}})

	want := []AccountTask{{Operation: rootapi.RemoveMailFolders, Paths: []string{"domains/example.org/mail/old", "domains/example.org/mail/older"}}}
	if tasks := system.tasksGiven(); len(tasks) != 1 || !reflect.DeepEqual(tasks[0].Paths, want[0].Paths) || tasks[0].Operation != want[0].Operation {
		t.Errorf("gave the account work %+v, want %+v", tasks, want)
	}
}

// A name that is no longer a mailbox is the one remove_mail_folders is for, and a folder that is
// not there is fine; the answer names the folders rather than counting mailboxes it removed.
func TestRemoveMailFoldersAnswersWithTheNamesOfTheFolders(t *testing.T) {
	job, _ := mailboxSystem(t)

	ask(t, job, rootapi.RemoveMailFolders, rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: []string{"zzz9", "old"}})

	const want = "removed the mail folders zzz9, old of example.org, where they were"
	if said := job.output[len(job.output)-1]; said != want {
		t.Errorf("answered %q, want %q", said, want)
	}
}

func TestRemoveMailFoldersRefusesFieldsThatBreakARule(t *testing.T) {
	names := func(count int) []string {
		listed := make([]string, count)
		for index := range listed {
			listed[index] = fmt.Sprintf("old%d", index)
		}
		return listed
	}
	tests := []struct {
		about  string
		fields rootapi.MailFoldersFields
		code   string
	}{
		{"no name", rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: nil}, rootapi.CodeInvalid},
		{"101 names", rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: names(101)}, rootapi.CodeInvalid},
		{"a name twice", rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: []string{"old", "old"}}, rootapi.CodeInvalid},
		{"a name with a path", rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: []string{"../../public_html"}}, rootapi.CodeInvalid},
		{"the account's own name", rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: []string{alice}}, rootapi.CodeInvalid},
		{"another account's domain", rootapi.MailFoldersFields{Username: alice, Domain: bobDomain, Names: []string{"old"}}, rootapi.CodeInvalid},
		{"a mailbox that is still listed", rootapi.MailFoldersFields{Username: alice, Domain: aliceDomain, Names: []string{"old", "sales"}}, rootapi.CodeExists},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, _ := mailboxSystem(t)
			before := filesOf(t, job)

			wantCode(t, job, rootapi.RemoveMailFolders, test.fields, test.code)

			checkNothingWasDone(t, job, before)
		})
	}
}

func TestRemoveMailDomainTakesTheLinesOutBeforeTheFolders(t *testing.T) {
	job, system := mailboxSystem(t)
	bobsLine := nameLine(bobDomain, bob, bobDomain)
	writeFile(t, job.path(mailNamesFile), readFile(t, job.path(mailNamesFile))+bobsLine.String())
	writeFile(t, job.path(dovecotPasswdFile), string(mailserver.PasswdFile([]mailserver.PasswdLine{
		aliceMailboxLine("info", 100), passwdLine(alice, "/home/alice1", 0), aliceMailboxLine("sales", 0),
	})))
	writeFile(t, job.path(dovecotLockedFile), "info@example.org\nbob12\n")
	system.answerCommand = func(Command) ([]byte, error) {
		if isThere, _ := exists(job.path(mailDomainFolder(aliceDomain))); !isThere {
			t.Error("the domain's folder went before its mailboxes were kicked")
		}
		return nil, nil
	}

	ask(t, job, rootapi.RemoveMailDomain, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	if names := readFile(t, job.path(mailNamesFile)); names != bobsLine.String() {
		t.Errorf("names holds %q, want bob's line alone", names)
	}
	if local := readFile(t, job.path(mailLocalFile)); local != "" {
		t.Errorf("local holds %q", local)
	}
	if passwd, want := readFile(t, job.path(dovecotPasswdFile)), passwdLine(alice, "/home/alice1", 0).String(); passwd != want {
		t.Errorf("passwd holds %q, want the account's own mailbox alone", passwd)
	}
	if locked := readFile(t, job.path(dovecotLockedFile)); locked != "bob12\n" {
		t.Errorf("locked holds %q", locked)
	}
	if commands, want := system.commandsRun(), [][]string{kick("info@example.org"), kick("sales@example.org")}; !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, want)
	}
	wantOrder := []string{mailNamesFile, mailLocalFile, dovecotPasswdFile, dovecotLockedFile}
	var order []string
	for _, set := range system.groupsSet {
		for _, file := range wantOrder {
			if set == job.path(file)+".new "+eximGroup || set == job.path(file)+".new "+dovecotGroup {
				order = append(order, file)
			}
		}
	}
	if !slices.Equal(order, wantOrder) {
		t.Errorf("wrote %q, want %q", order, wantOrder)
	}
	for _, folder := range []string{mailDomainFolder(aliceDomain), mailNotesFolderOf(aliceDomain)} {
		if isThere, _ := exists(job.path(folder)); isThere {
			t.Errorf("%s is still there", folder)
		}
	}
	before := filesOf(t, job)
	system.commands, system.groupsSet = nil, nil

	ask(t, job, rootapi.RemoveMailDomain, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	checkNothingWasDone(t, job, before)
}

func TestRemoveMailDomainRefusesADomainOfAnotherAccount(t *testing.T) {
	tests := map[string]func(t *testing.T, job *job){
		"by the records": func(t *testing.T, job *job) {},
		"by names": func(t *testing.T, job *job) {
			if err := os.Remove(job.path(recordFile(bob, bobDomain))); err != nil {
				t.Fatal(err)
			}
			writeFile(t, job.path(mailNamesFile), nameLine(bobDomain, bob, bobDomain).String())
		},
	}
	for about, prepare := range tests {
		t.Run(about, func(t *testing.T) {
			job, _ := mailDomainSystem(t)
			prepare(t, job)
			before := filesOf(t, job)

			wantCode(t, job, rootapi.RemoveMailDomain, rootapi.DomainFields{Username: alice, Domain: bobDomain}, rootapi.CodeExists)

			checkNothingWasDone(t, job, before)
		})
	}
}

func TestReadMailUsageAnswersPerMailboxWhatTheCopyCounted(t *testing.T) {
	job, system := mailboxSystem(t)
	system.doWork = func(task AccountTask) (jsontext.Value, error) {
		// The copy gives no entry for a file that is not as Exim writes it.
		return jsontext.Value(`{"":2048,"domains/example.org/mail/info":700}`), nil
	}

	result := ask(t, job, rootapi.ReadMailUsage, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	var usage rootapi.MailUsage
	if err := json.Unmarshal(result, &usage); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int64{alice: 2048, "info": 700}; !reflect.DeepEqual(usage.Bytes, want) {
		t.Errorf("got %v, want %v", usage.Bytes, want)
	}
	tasks := system.tasksGiven()
	if len(tasks) != 1 || tasks[0].Operation != rootapi.ReadMailUsage {
		t.Fatalf("gave the account work %+v", tasks)
	}
	paths := slices.Sorted(slices.Values(tasks[0].Paths))
	if want := []string{"", "domains/example.org/mail/info", "domains/example.org/mail/sales"}; !slices.Equal(paths, want) {
		t.Errorf("had the copy read %q, want %q", paths, want)
	}
}

func TestReadMailUsageOfADomainWithoutItsFilesIsMissing(t *testing.T) {
	job, _ := mailDomainSystem(t)
	before := filesOf(t, job)

	wantCode(t, job, rootapi.ReadMailUsage, rootapi.DomainFields{Username: alice, Domain: aliceDomain}, rootapi.CodeMissing)

	checkNothingWasDone(t, job, before)
}

// accountWithoutDomains is mailDomainSystem after alice1's domain was deleted.
func accountWithoutDomains(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	job, system := mailDomainSystem(t)
	if err := job.removeRecord(alice, aliceDomain); err != nil {
		t.Fatal(err)
	}
	return job, system
}

func TestDeleteUserRefusesWhileNamesHasADomainOfTheUser(t *testing.T) {
	job, system := accountWithoutDomains(t)
	writeFile(t, job.path(mailNamesFile), nameLine("old.example", alice, "old.example").String())
	before := filesOf(t, job)

	wantCode(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice}, rootapi.CodeExists)

	checkNothingWasDone(t, job, before)
	if len(system.tasksGiven()) != 0 {
		t.Error("ended the account's processes")
	}
}

func TestDeleteUserTakesTheOwnMailboxOutOfDovecotsFilesAndKeptOutAndKicksIt(t *testing.T) {
	job, system := accountWithoutDomains(t)
	writeFile(t, job.path(mailNamesFile), nameLine(bobDomain, bob, bobDomain).String())
	writeFile(t, job.path(dovecotPasswdFile), string(mailserver.PasswdFile([]mailserver.PasswdLine{passwdLine(alice, "/home/alice1", 0), passwdLine(bob, "/home/bob12", 0)})))
	writeFile(t, job.path(dovecotLockedFile), "alice1\nbob12\n")
	writeFile(t, job.path(mailKeptOutFile), "1001: alice1\n1002: bob12\n")

	ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	if passwd, want := readFile(t, job.path(dovecotPasswdFile)), passwdLine(bob, "/home/bob12", 0).String(); passwd != want {
		t.Errorf("passwd holds %q, want bob's line alone", passwd)
	}
	if locked := readFile(t, job.path(dovecotLockedFile)); locked != "bob12\n" {
		t.Errorf("locked holds %q", locked)
	}
	if keptOut := readFile(t, job.path(mailKeptOutFile)); keptOut != "1002: bob12\n" {
		t.Errorf("kept_out holds %q, want bob's line alone", keptOut)
	}
	commands := system.commandsRun()
	if len(commands) < 2 || !slices.Equal(commands[0], kick(alice)) || commands[len(commands)-1][0] != userdelProgram {
		t.Errorf("ran %q, want the kick before userdel", commands)
	}
}
