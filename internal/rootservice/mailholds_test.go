package rootservice

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// heldJob is alice1 (uid 1001) and bob12 (uid 1002) on a machine with the mail server.
func heldJob(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	job, system := processJob(t)
	installMailServer(t, job, system)
	return job, system
}

func TestWriteMailHoldsWritesTheHeldAccountsByUsername(t *testing.T) {
	job, system := heldJob(t)

	ask(t, job, rootapi.WriteMailHolds, rootapi.MailHoldsFields{Usernames: []string{bob, alice}})

	if held := readFile(t, job.path(mailHeldFile)); held != "alice1: held\nuid1001: held\nbob12: held\nuid1002: held\n" {
		t.Errorf("held holds %q", held)
	}
	if !slices.Equal(system.groupsSet, []string{job.path(mailHeldFile) + ".new " + eximGroup}) || modeOf(t, job.path(mailHeldFile)) != 0o640 {
		t.Errorf("set the groups %q and the mode %v", system.groupsSet, modeOf(t, job.path(mailHeldFile)))
	}

	ask(t, job, rootapi.WriteMailHolds, rootapi.MailHoldsFields{Usernames: []string{}})
	if held := readFile(t, job.path(mailHeldFile)); held != "" {
		t.Errorf("held holds %q after nobody was held", held)
	}
}

// Rule: write_mail_holds takes at most 10000 panel accounts, none twice, and writes nothing
// otherwise.
func TestWriteMailHoldsRefusesWhatIsNoPanelAccount(t *testing.T) {
	tooMany := []string{}
	for number := range rootapi.MaxMailHolds + 1 {
		tooMany = append(tooMany, fmt.Sprintf("user%d", number))
	}
	tests := []struct {
		name      string
		usernames []string
		code      string
	}{
		{"no panel account", []string{alice, "carol1"}, rootapi.CodeInvalid},
		{"root", []string{"root"}, rootapi.CodeInvalid},
		{"one twice", []string{alice, alice}, rootapi.CodeInvalid},
		{"too many", tooMany, rootapi.CodeInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			job, _ := heldJob(t)
			before := filesOf(t, job)
			wantCode(t, job, rootapi.WriteMailHolds, rootapi.MailHoldsFields{Usernames: test.usernames}, test.code)
			checkNothingWasDone(t, job, before)
		})
	}
}

// Rule: the cap of 10000 refuses on its own, so the names here are all panel accounts: only the
// count is wrong.
func TestWriteMailHoldsRefusesMoreAccountsThanTheCapEvenWhenAllAreAccounts(t *testing.T) {
	job, system := heldJob(t)
	var usernames []string
	for number := range rootapi.MaxMailHolds + 1 {
		username := fmt.Sprintf("ac%05d", number)
		usernames = append(usernames, username)
		system.groupsOf[username] = []string{rootapi.AccountsGroup}
	}
	before := filesOf(t, job)
	wantCode(t, job, rootapi.WriteMailHolds, rootapi.MailHoldsFields{Usernames: usernames}, rootapi.CodeInvalid)
	checkNothingWasDone(t, job, before)
}

func TestWriteMailHoldsTakesExactlyTheCap(t *testing.T) {
	job, system := heldJob(t)
	var usernames []string
	for number := range rootapi.MaxMailHolds {
		username := fmt.Sprintf("ac%05d", number)
		usernames = append(usernames, username)
		system.groupsOf[username] = []string{rootapi.AccountsGroup}
	}

	ask(t, job, rootapi.WriteMailHolds, rootapi.MailHoldsFields{Usernames: usernames})

	if held := readFile(t, job.path(mailHeldFile)); !strings.Contains(held, fmt.Sprintf("ac%05d: held\n", rootapi.MaxMailHolds-1)) {
		t.Errorf("held lacks the last of %d accounts", rootapi.MaxMailHolds)
	}
}

func TestWriteMailHoldsWithoutTheMailServerIsUnreachable(t *testing.T) {
	job, _ := processJob(t)
	wantCode(t, job, rootapi.WriteMailHolds, rootapi.MailHoldsFields{Usernames: []string{alice}}, rootapi.CodeUnreachable)
}

func TestDeleteUserTakesTheAccountOutOfHeld(t *testing.T) {
	job, _ := accountWithoutDomains(t)
	writeFile(t, job.path(mailHeldFile), "alice1: held\nuid1001: held\nbob12: held\nuid1002: held\n")

	ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	if held := readFile(t, job.path(mailHeldFile)); held != "bob12: held\nuid1002: held\n" {
		t.Errorf("held holds %q, want bob's lines alone", held)
	}
}

func TestWriteMailServerKeepsTheHeldFileThatIsThere(t *testing.T) {
	job, _ := mailSystem(t)
	writeFile(t, job.path(mailHeldFile), "bob12: held\nuid1002: held\n")

	ask(t, job, rootapi.WriteMailServer, mailServerFields())

	if held := readFile(t, job.path(mailHeldFile)); held != "bob12: held\nuid1002: held\n" {
		t.Errorf("held holds %q", held)
	}
}
