package rootservice

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

func jobWithPasswordFile(t *testing.T) (*job, *fakeSystem, string) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	file := job.path(passwordFile(aliceDomain, 7))
	writeFile(t, file, "")
	return job, system, file
}

// The password reaches htpasswd on its standard input and in no argument, which every process
// of the machine could read.
func TestSetDirectoryUserHandsThePasswordToHtpasswdOnItsInput(t *testing.T) {
	job, system, file := jobWithPasswordFile(t)
	password := `correct "horse" \ battery`

	ask(t, job, rootapi.SetDirectoryUser, rootapi.DirectoryUserFields{Username: alice, Domain: aliceDomain, Number: 7, Name: "anna", Password: password})

	want := []string{"/usr/bin/htpasswd", "-i", "-B", "-C", "10", file, "anna"}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], want) {
		t.Errorf("ran %q, want only %q", commands, want)
	}
	if system.inputs[0] != password+"\n" {
		t.Errorf("htpasswd got %q on its input, want the password and a line feed", system.inputs[0])
	}
}

func TestRemoveDirectoryUsersRunsHtpasswdForEachName(t *testing.T) {
	job, system, file := jobWithPasswordFile(t)

	ask(t, job, rootapi.RemoveDirectoryUsers, rootapi.DirectoryUsersFields{Username: alice, Domain: aliceDomain, Number: 7, Names: []string{"anna", "ben"}})

	want := [][]string{{"/usr/bin/htpasswd", "-D", file, "anna"}, {"/usr/bin/htpasswd", "-D", file, "ben"}}
	commands := system.commandsRun()
	if len(commands) != 2 || !slices.Equal(commands[0], want[0]) || !slices.Equal(commands[1], want[1]) {
		t.Errorf("ran %q, want %q", commands, want)
	}
}

func TestDirectoryUsersNeedThePasswordFileWriteSiteMade(t *testing.T) {
	job, system, _ := jobWithPasswordFile(t)
	// Where the file of number 8 would be stands a folder.
	if err := mkdir(job.path(passwordFile(aliceDomain, 8))); err != nil {
		t.Fatal(err)
	}
	for _, number := range []int{8, 9} {
		err := refused(t, job, rootapi.SetDirectoryUser, rootapi.DirectoryUserFields{Username: alice, Domain: aliceDomain, Number: number, Name: "anna", Password: "correct horse"})
		if !strings.Contains(err.Error(), "not protected") {
			t.Errorf("number %d: got error %q, want the refusal of a folder that is not protected", number, err)
		}
	}
	err := refused(t, job, rootapi.RemoveDirectoryUsers, rootapi.DirectoryUsersFields{Username: alice, Domain: bobDomain, Number: 7, Names: []string{"anna"}})
	if !strings.Contains(err.Error(), "not protected") {
		t.Errorf("another domain: got error %q, want the refusal of a folder that is not protected", err)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no command", commands)
	}
}

// Rule: a protected folder has at most 50 users. A user the file has already still gets a new
// password at the cap.
func TestSetDirectoryUserKeepsToTheCapOfUsers(t *testing.T) {
	job, system, file := jobWithPasswordFile(t)
	var lines []string
	for number := range siterules.MaxDirectoryUsers {
		lines = append(lines, fmt.Sprintf("user%d:$2y$10$hash", number))
	}
	writeFile(t, file, strings.Join(lines, "\n")+"\n")

	err := refused(t, job, rootapi.SetDirectoryUser, rootapi.DirectoryUserFields{Username: alice, Domain: aliceDomain, Number: 7, Name: "anna", Password: "correct horse"})
	if !strings.Contains(err.Error(), "at most 50 users") {
		t.Errorf("got error %q, want the refusal of a user over the cap", err)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no command", commands)
	}
	ask(t, job, rootapi.SetDirectoryUser, rootapi.DirectoryUserFields{Username: alice, Domain: aliceDomain, Number: 7, Name: "user7", Password: "correct horse"})
}
