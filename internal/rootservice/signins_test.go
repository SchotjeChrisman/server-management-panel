package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

const signInsSince = 1796950800000000

func journalLine(t *testing.T, momentMicro int64, message string) string {
	t.Helper()
	line, err := json.Marshal(map[string]string{"__REALTIME_TIMESTAMP": fmt.Sprint(momentMicro), "MESSAGE": message})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

// signInsJob is a machine with the SSH server and the mail server whose journalctl prints the
// journal and exits with err.
func signInsJob(t *testing.T, journal string, err error) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	installMailServer(t, job, system)
	writeFile(t, job.path(sshdProgram), "")
	system.answerCommand = func(Command) ([]byte, error) { return []byte(journal), err }
	return job, system
}

func readSignInsAnswer(t *testing.T, job *job, fields rootapi.SignInsFields) rootapi.Answer {
	t.Helper()
	server, _ := newTestServer(t, job.system)
	server.fileRoot = job.fileRoot
	return server.operateBeside(requestFor(t, rootapi.ReadSignIns, fields), besideOperations[rootapi.ReadSignIns])
}

func readSignInsOf(t *testing.T, job *job, fields rootapi.SignInsFields) rootapi.SignIns {
	t.Helper()
	answer := readSignInsAnswer(t, job, fields)
	wantAnswerOK(t, answer)
	if len(answer.Result) > 104000 {
		t.Errorf("the result takes %d bytes", len(answer.Result))
	}
	var signIns rootapi.SignIns
	if err := json.Unmarshal(answer.Result, &signIns); err != nil {
		t.Fatal(err)
	}
	return signIns
}

func TestReadSignInsOfSSHCountsEachFailureOnce(t *testing.T) {
	journal := journalLine(t, signInsSince, "Failed password for old from 9.9.9.9 port 1 ssh2") +
		journalLine(t, signInsSince+1, "Failed password for bobby from 127.0.0.1 port 48422 ssh2") +
		journalLine(t, signInsSince+2, "Connection closed by authenticating user bobby 127.0.0.1 port 48422 [preauth]") +
		journalLine(t, signInsSince+3, "Disconnected from invalid user Bobby 2001:db8::7 port 5 [preauth]") +
		journalLine(t, signInsSince+4, "Accepted publickey for alice1 from 127.0.0.1 port 6 ssh2")
	job, system := signInsJob(t, journal, nil)

	signIns := readSignInsOf(t, job, rootapi.SignInsFields{Service: rootapi.SignInsOfSSH, SinceMicro: signInsSince})

	want := []rootapi.SignInFailure{
		{MomentMicro: signInsSince + 1, Address: "127.0.0.1", Tries: 1, Name: "bobby"},
		{MomentMicro: signInsSince + 3, Address: "2001:db8::7", Tries: 1},
	}
	if fmt.Sprint(signIns.Failures) != fmt.Sprint(want) || len(signIns.SignedIn) != 0 || signIns.HasMore || signIns.LastMomentMicro != signInsSince+4 {
		t.Errorf("answered %+v, want the failures %+v", signIns, want)
	}
	wantCommand := []string{journalctlProgram, "--unit=ssh.service", "--since=@1796950800", "--output=json", "--output-fields=MESSAGE",
		"--no-pager", "--quiet", "--grep=^(Failed password for |Connection closed by |Disconnected from )"}
	if commands := system.commandsRun(); len(commands) != 1 || !slices.Equal(commands[0], wantCommand) {
		t.Errorf("ran %q, want %q", commands, wantCommand)
	}
}

func TestReadSignInsOfMailboxesKeepsTheNewestSignInPerName(t *testing.T) {
	journal := journalLine(t, signInsSince+1, "imap-login: Logged in: user=<info@example.org>, method=PLAIN, rip=127.0.0.1") +
		journalLine(t, signInsSince+2, "imap-login: Login aborted: Logged out (auth failed, 2 attempts in 10 secs) (auth_failed): user=<no such>, method=PLAIN, rip=2001:db8::9, lip=::1") +
		journalLine(t, signInsSince+3, "imap-login: Logged in: user=<info@example.org>, method=PLAIN, rip=127.0.0.1") +
		journalLine(t, signInsSince+4, "imap-login: Logged in: user=<Not Kept>, method=PLAIN, rip=127.0.0.1")
	job, system := signInsJob(t, journal, nil)

	signIns := readSignInsOf(t, job, rootapi.SignInsFields{Service: rootapi.SignInsOfMailboxes, SinceMicro: signInsSince})

	wantFailures := []rootapi.SignInFailure{{MomentMicro: signInsSince + 2, Address: "2001:db8::9", Tries: 2}}
	wantSignedIn := []rootapi.SignedIn{{MomentMicro: signInsSince + 3, Name: "info@example.org"}}
	if fmt.Sprint(signIns.Failures) != fmt.Sprint(wantFailures) || fmt.Sprint(signIns.SignedIn) != fmt.Sprint(wantSignedIn) {
		t.Errorf("answered %+v", signIns)
	}
	if command := system.commandsRun()[0]; command[1] != "--unit=dovecot.service" || command[len(command)-1] != "--grep=(auth failed, |logged in: user=)" {
		t.Errorf("ran %q", command)
	}
}

// Rule: a read stays under one answer and never stops between two lines of one moment; the next
// read from the last moment taken takes the rest, every line once.
func TestReadSignInsGoesOnFromTheLastMomentTaken(t *testing.T) {
	var journal strings.Builder
	for number := range 2001 {
		moment := int64(signInsSince + 1 + number/3)
		message := fmt.Sprintf("Failed password for %s from 2001:db8:ffff:ffff:ffff:ffff:ffff:%x port 22 ssh2", strings.Repeat("n", 64), number)
		journal.WriteString(journalLine(t, moment, message))
	}
	job, _ := signInsJob(t, journal.String(), nil)
	fields := rootapi.SignInsFields{Service: rootapi.SignInsOfSSH, SinceMicro: signInsSince}

	var failures, reads int
	for {
		signIns := readSignInsOf(t, job, fields)
		failures += len(signIns.Failures)
		reads++
		if len(signIns.Failures)%3 != 0 || len(signIns.Failures) > rootapi.MaxSignInEntries {
			t.Fatalf("a read took %d failures, which splits a moment", len(signIns.Failures))
		}
		if !signIns.HasMore {
			break
		}
		fields.SinceMicro = signIns.LastMomentMicro
	}
	if failures != 2001 || reads < 5 {
		t.Errorf("counted %d failures in %d reads, want 2001 in several", failures, reads)
	}
}

func TestReadSignInsOfAJournalThatMatchesNothingIsEmpty(t *testing.T) {
	job, _ := signInsJob(t, "", exitedWith(1))
	signIns := readSignInsOf(t, job, rootapi.SignInsFields{Service: rootapi.SignInsOfSSH, SinceMicro: signInsSince})
	if len(signIns.Failures) != 0 || signIns.HasMore || signIns.LastMomentMicro != signInsSince {
		t.Errorf("answered %+v", signIns)
	}
}

func TestReadSignInsFailsOnALineThatIsNotJSON(t *testing.T) {
	job, _ := signInsJob(t, "-- No entries --\n", nil)
	answer := readSignInsAnswer(t, job, rootapi.SignInsFields{Service: rootapi.SignInsOfSSH, SinceMicro: signInsSince})
	if answer.OK || answer.Error != rootapi.CodeFailed {
		t.Errorf("answered %+v, want failed", answer)
	}
}

func TestReadSignInsRefusesWhatIsOutsideItsRule(t *testing.T) {
	job, system := signInsJob(t, "", nil)
	for _, fields := range []jsontext.Value{
		jsontext.Value(`{"service":"ftp","since":0}`),
		jsontext.Value(`{"service":"SSH","since":0}`),
		jsontext.Value(`{"service":"ssh","since":-1}`),
		jsontext.Value(`{"service":"ssh","since":"0; rm"}`),
		jsontext.Value(`{"service":"ssh"}`),
	} {
		server, _ := newTestServer(t, system)
		server.fileRoot = job.fileRoot
		answer := server.operateBeside(rootapi.Request{Operation: rootapi.ReadSignIns, Fields: fields}, besideOperations[rootapi.ReadSignIns])
		if answer.Error != rootapi.CodeInvalid {
			t.Errorf("%s: answered %+v, want invalid", fields, answer)
		}
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q", commands)
	}
}

func TestReadSignInsOfAServiceThatIsNotInstalledIsUnreachable(t *testing.T) {
	job := newJob(t, twoAccounts())
	for _, service := range []string{rootapi.SignInsOfSSH, rootapi.SignInsOfMailboxes} {
		if answer := readSignInsAnswer(t, job, rootapi.SignInsFields{Service: service}); answer.Error != rootapi.CodeUnreachable {
			t.Errorf("%s: answered %+v", service, answer)
		}
	}
}

func TestReadSignInJournalReadsTheFirstWholeLinesOfALongOutput(t *testing.T) {
	line := journalLine(t, signInsSince+1, strings.Repeat("x", 900))
	job, _ := signInsJob(t, strings.Repeat(line, maxJournalBytes/len(line)+2), nil)
	journal, isCut, err := job.readSignInJournal(sshServerUnit, sshSignInsPattern, signInsSince)
	if err != nil || !isCut || len(journal)%len(line) != 0 || len(journal) > maxJournalBytes {
		t.Errorf("read %d bytes, cut %v, %v", len(journal), isCut, err)
	}
}

// Rule: of a journal that was cut, the last moment is not taken, since its other lines may be
// in the part that was cut.
func TestSignInsOfACutJournalLeaveTheLastMoment(t *testing.T) {
	failure := func(moment int64) string {
		return journalLine(t, moment, "Failed password for bobby from 127.0.0.1 port 48422 ssh2")
	}
	journal := []byte(failure(signInsSince+1) + failure(signInsSince+2) + failure(signInsSince+2))
	signIns, err := signInsOf(journal, true, rootapi.SignInsOfSSH, signInsSince)
	if err != nil || len(signIns.Failures) != 1 || !signIns.HasMore || signIns.LastMomentMicro != signInsSince+1 {
		t.Errorf("answered %+v, %v; want the first moment alone and more", signIns, err)
	}
}
