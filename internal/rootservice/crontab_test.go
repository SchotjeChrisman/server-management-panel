package rootservice

import (
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// withCron makes the files that say cron is installed under the stand-in /.
func withCron(t *testing.T, job *job) {
	t.Helper()
	writeFile(t, job.path(crontabProgram), "")
	writeFile(t, job.path(crontabsFolder+".keep"), "")
}

func aliceCrontab(jobs ...rootapi.CronJob) rootapi.CrontabFields {
	return rootapi.CrontabFields{Username: alice, Jobs: jobs}
}

func dateJob() rootapi.CronJob {
	return rootapi.CronJob{Minute: "0", Hour: "3", Day: "*", Month: "*", Weekday: "1-5", Command: "date +%F > /home/alice1/date.log"}
}

// write_crontab hands the whole file to crontab -u <username> - on its standard input, each %
// of a command written as \%.
func TestWriteCrontab(t *testing.T) {
	system := aliceInThePanelsGroup()
	job := newJob(t, system)
	withCron(t, job)
	optimize := rootapi.CronJob{Minute: "*/5", Hour: "*", Day: "*", Month: "*", Weekday: "*", Command: "wp db optimize"}

	ask(t, job, rootapi.WriteCrontab, aliceCrontab(dateJob(), optimize))

	wantCommand := []string{"/usr/bin/crontab", "-u", alice, "-"}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], wantCommand) {
		t.Fatalf("ran %q, want only %q", commands, wantCommand)
	}
	wantFile := "# Written by the server panel. A change made by hand is overwritten.\nMAILTO=\"\"\n" +
		"0 3 * * 1-5 date +\\%F > /home/alice1/date.log\n*/5 * * * * wp db optimize\n"
	if system.inputs[0] != wantFile {
		t.Errorf("crontab got\n%s\nwant\n%s", system.inputs[0], wantFile)
	}
}

// Rule: write_crontab checks the account, every value by its rule and that no job is there
// twice, and runs nothing for a request that breaks one.
func TestWriteCrontabRefusals(t *testing.T) {
	broken := func(change func(job *rootapi.CronJob)) rootapi.CronJob {
		job := dateJob()
		change(&job)
		return job
	}
	tooMany := make([]rootapi.CronJob, 51)
	for position := range tooMany {
		tooMany[position] = dateJob()
		tooMany[position].Command = strings.Repeat("a", position+1)
	}
	tests := []struct {
		about  string
		fields rootapi.CrontabFields
	}{
		{"another account's name", rootapi.CrontabFields{Username: bob, Jobs: []rootapi.CronJob{dateJob()}}},
		{"no username", rootapi.CrontabFields{Username: "", Jobs: []rootapi.CronJob{dateJob()}}},
		{"no job", aliceCrontab()},
		{"51 jobs", aliceCrontab(tooMany...)},
		{"a job twice", aliceCrontab(dateJob(), dateJob())},
		{"minute 60", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Minute = "60" }))},
		{"hour 24", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Hour = "24" }))},
		{"day 0", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Day = "0" }))},
		{"month 13", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Month = "13" }))},
		{"weekday 8", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Weekday = "8" }))},
		{"a field with a line feed", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Minute = "0\n* * * * * id" }))},
		{"a command with a line feed", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Command = "date\n* * * * * id" }))},
		{"a command with \\%", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Command = `date +\%F` }))},
		{"an empty command", aliceCrontab(broken(func(job *rootapi.CronJob) { job.Command = "" }))},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			system := twoAccounts()
			system.groupsOf[bob] = []string{bob}
			job := newJob(t, system)
			withCron(t, job)

			wantCode(t, job, rootapi.WriteCrontab, test.fields, rootapi.CodeInvalid)
			if commands := system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q, want no command", commands)
			}
		})
	}
}

func TestWriteCrontabWithoutCron(t *testing.T) {
	system := aliceInThePanelsGroup()
	job := newJob(t, system)

	wantCode(t, job, rootapi.WriteCrontab, aliceCrontab(dateJob()), rootapi.CodeUnreachable)
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no command", commands)
	}
}

// crontab refuses a file it does not like and keeps the one installed; the operation then
// answers failed.
func TestWriteCrontabThatCrontabRefuses(t *testing.T) {
	system := aliceInThePanelsGroup()
	system.commandErr = exitedWith(1)
	system.commandOutput = `"-":3: bad minute`
	job := newJob(t, system)
	withCron(t, job)

	wantCode(t, job, rootapi.WriteCrontab, aliceCrontab(dateJob()), rootapi.CodeFailed)
}

// Rule: remove_crontab runs crontab -r while the system has the user, removes the file when it
// has not, does nothing without a file, and leaves the crontab of a user the panel did not make.
func TestRemoveCrontab(t *testing.T) {
	removeAlice := []string{"/usr/bin/crontab", "-u", alice, "-r"}
	tests := []struct {
		about        string
		system       *fakeSystem
		hasFile      bool
		wantCommands [][]string
		wantFile     bool
		wantRefused  bool
	}{
		{"a panel account with a crontab", aliceInThePanelsGroup(), true, [][]string{removeAlice}, true, false},
		{"a user the system no longer has", &fakeSystem{}, true, nil, false, false},
		{"no crontab", aliceInThePanelsGroup(), false, nil, false, false},
		{"a user the panel did not make", &fakeSystem{groupsOf: map[string][]string{alice: {alice}}}, true, nil, true, true},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job := newJob(t, test.system)
			withCron(t, job)
			if test.hasFile {
				writeFile(t, job.path(crontabsFolder+alice), "* * * * * id\n")
			}

			_, err := operate(job, requestFor(t, rootapi.RemoveCrontab, rootapi.UserFields{Username: alice}))
			if (err != nil) != test.wantRefused {
				t.Fatalf("got error %v, want refused %t", err, test.wantRefused)
			}
			if commands := test.system.commandsRun(); !slices.EqualFunc(commands, test.wantCommands, slices.Equal) {
				t.Errorf("ran %q, want %q", commands, test.wantCommands)
			}
			// The stand-in crontab removes nothing, so the file stays where crontab was run.
			if hasFile, _ := exists(job.path(crontabsFolder + alice)); hasFile != test.wantFile {
				t.Errorf("the crontab file is there: %t, want %t", hasFile, test.wantFile)
			}
		})
	}
}

func TestRemoveCrontabRefusesWhatIsNoUsername(t *testing.T) {
	job := newJob(t, aliceInThePanelsGroup())
	withCron(t, job)
	writeFile(t, job.path(crontabsFolder+"root"), "* * * * * id\n")

	wantCode(t, job, rootapi.RemoveCrontab, rootapi.UserFields{Username: "root"}, rootapi.CodeInvalid)
	wantCode(t, job, rootapi.RemoveCrontab, rootapi.UserFields{Username: "../root"}, rootapi.CodeInvalid)
}

// Rule: delete_user removes the account's crontab before userdel, which leaves it behind, and
// the file of a user the system no longer has.
func TestDeleteUserRemovesTheCrontab(t *testing.T) {
	system := aliceInThePanelsGroup()
	job := newJob(t, system)
	withCron(t, job)
	writeFile(t, job.path(crontabsFolder+alice), "* * * * * id\n")

	ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	wantCommands := [][]string{{"/usr/bin/crontab", "-u", alice, "-r"}, userdelAlice}
	if commands := system.commandsRun(); !slices.EqualFunc(commands, wantCommands, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, wantCommands)
	}

	gone := &fakeSystem{}
	job = newJob(t, gone)
	withCron(t, job)
	writeFile(t, job.path(crontabsFolder+alice), "* * * * * id\n")

	ask(t, job, rootapi.DeleteUser, rootapi.UserFields{Username: alice})

	if hasFile, _ := exists(job.path(crontabsFolder + alice)); hasFile {
		t.Error("the crontab of a user the system no longer has is still there")
	}
}
