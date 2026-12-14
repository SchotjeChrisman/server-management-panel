package rootservice

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// mailLogMoment is the moment of every line of these logs.
var mailLogMoment = time.Date(2026, time.December, 11, 2, 0, 0, 0, time.Local)

func eximLine(id, rest string) string {
	return mailLogMoment.Format("2006-01-02 15:04:05") + " " + id + " " + rest + "\n"
}

func signedInArrival(id, domain string) string {
	return eximLine(id, "<= web@"+domain+" H=(laptop) [203.0.113.9] P=esmtpsa A=dovecot_plain:web@"+domain+" S=1024 for x@elsewhere.example y@elsewhere.example")
}

func smtpFailure(address, name string) string {
	return mailLogMoment.Format("2006-01-02 15:04:05") + " dovecot_plain authenticator failed for H=(x) [" + address + "]: 535 Incorrect authentication data (set_id=" + name + ")\n"
}

func inodeOf(t *testing.T, path string) uint64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Sys().(*syscall.Stat_t).Ino
}

// mailLogJob is a machine with the mail server and its main log.
func mailLogJob(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	installMailServer(t, job, system)
	return job, system
}

func readMailLogAnswer(t *testing.T, job *job, fields rootapi.MailLogFields) rootapi.Answer {
	t.Helper()
	server, _ := newTestServer(t, job.system)
	server.fileRoot = job.fileRoot
	return server.operateBeside(requestFor(t, rootapi.ReadMailLog, fields), besideOperations[rootapi.ReadMailLog])
}

func readMailLogOf(t *testing.T, job *job, fields rootapi.MailLogFields) rootapi.MailLog {
	t.Helper()
	answer := readMailLogAnswer(t, job, fields)
	wantAnswerOK(t, answer)
	if len(answer.Result) > 104000 {
		t.Errorf("the result takes %d bytes", len(answer.Result))
	}
	var mailLog rootapi.MailLog
	if err := json.Unmarshal(answer.Result, &mailLog); err != nil {
		t.Fatal(err)
	}
	return mailLog
}

func TestReadMailLogWithInodeZeroAnswersTheEnd(t *testing.T) {
	job, _ := mailLogJob(t)
	content := eximLine(frozenID, "** nobody@example.org : Unrouteable address")
	writeFile(t, job.path(mailMainLog), content)

	mailLog := readMailLogOf(t, job, rootapi.MailLogFields{})

	if mailLog.Inode != inodeOf(t, job.path(mailMainLog)) || mailLog.Offset != int64(len(content)) || len(mailLog.Bounces) != 0 || mailLog.HasMore {
		t.Errorf("answered %+v", mailLog)
	}
}

func TestReadMailLogReadsTheAccountsLinesUpToTheLastWholeLine(t *testing.T) {
	job, _ := mailLogJob(t)
	whole := signedInArrival(waitingID, "example.org") +
		eximLine(noAnswerID, "<= alice1@host U=alice1 P=local S=311 for a@example.net") +
		eximLine(tryLaterID, "<= <> R=1tKxAB-000127-AB U=Debian-exim P=local S=1900 for alice@example.org") +
		eximLine(notTriedID, "<= bob@outside.example H=mx [198.51.100.7] P=esmtp S=500 for a@example.org") +
		signedInArrival(unreadableID, strings.Repeat("a", 63)+"."+strings.Repeat("b", 63)+".example") +
		eximLine(frozenID, "** nobody@example.org : Unrouteable address") +
		eximLine("not-a-number", "** nobody@example.org : Unrouteable address") +
		smtpFailure("::ffff:127.0.0.1", "info@example.org") + smtpFailure("2001:db8::1", "Info@Example.org") +
		strings.Repeat("x", 200000) + "\n"
	writeFile(t, job.path(mailMainLog), whole+signedInArrival(frozenBounceID, "example.org")[:30])
	inode := inodeOf(t, job.path(mailMainLog))

	mailLog := readMailLogOf(t, job, rootapi.MailLogFields{Inode: inode, Offset: 0})

	moment := mailLogMoment.Unix()
	wantArrivals := []rootapi.MailSent{
		{MomentUnix: moment, Message: waitingID, Key: "example.org", Recipients: 2},
		{MomentUnix: moment, Message: noAnswerID, Key: alice, Recipients: 1},
	}
	wantFailures := []rootapi.SignInFailure{
		{MomentMicro: mailLogMoment.UnixMicro(), Address: "127.0.0.1", Tries: 1, Name: "info@example.org"},
		{MomentMicro: mailLogMoment.UnixMicro(), Address: "2001:db8::1", Tries: 1},
	}
	if fmt.Sprint(mailLog.Arrivals) != fmt.Sprint(wantArrivals) {
		t.Errorf("arrivals %+v, want %+v", mailLog.Arrivals, wantArrivals)
	}
	if fmt.Sprint(mailLog.Bounces) != fmt.Sprint([]rootapi.MailBounce{{MomentUnix: moment, Message: frozenID}}) {
		t.Errorf("bounces %+v", mailLog.Bounces)
	}
	if fmt.Sprint(mailLog.SignInFailures) != fmt.Sprint(wantFailures) {
		t.Errorf("failures %+v, want %+v", mailLog.SignInFailures, wantFailures)
	}
	if mailLog.Inode != inode || mailLog.Offset != int64(len(whole)) || mailLog.HasMore {
		t.Errorf("stopped at %d of inode %d, more %v; want %d of %d", mailLog.Offset, mailLog.Inode, mailLog.HasMore, len(whole), inode)
	}
}

// Rule: an arrival counts at most MaxRecipientsCounted recipients, however many its line names.
func TestReadMailLogCountsAtMostTheCapOfRecipients(t *testing.T) {
	job, _ := mailLogJob(t)
	recipients := strings.Repeat("x@e.example ", rootapi.MaxRecipientsCounted+5)
	writeFile(t, job.path(mailMainLog), eximLine(waitingID, "<= web@example.org H=(laptop) [203.0.113.9] P=esmtpsa A=dovecot_plain:web@example.org S=1024 for "+recipients))

	mailLog := readMailLogOf(t, job, rootapi.MailLogFields{Inode: inodeOf(t, job.path(mailMainLog))})

	if len(mailLog.Arrivals) != 1 || mailLog.Arrivals[0].Recipients != rootapi.MaxRecipientsCounted {
		t.Errorf("arrivals %+v, want one that counts %d recipients", mailLog.Arrivals, rootapi.MaxRecipientsCounted)
	}
}

func TestReadMailLogReadsTheRestOfTheRotatedLogFirst(t *testing.T) {
	job, _ := mailLogJob(t)
	before := eximLine(frozenID, "** a@example.org : Unrouteable address") + eximLine(waitingID, "** b@example.org : Unrouteable address")
	current := eximLine(noAnswerID, "** c@example.org : Unrouteable address")
	writeFile(t, job.path(mailMainLogBefore), before)
	writeFile(t, job.path(mailMainLog), current)
	firstLine := int64(strings.Index(before, "\n") + 1)

	mailLog := readMailLogOf(t, job, rootapi.MailLogFields{Inode: inodeOf(t, job.path(mailMainLogBefore)), Offset: firstLine})

	if len(mailLog.Bounces) != 2 || mailLog.Bounces[0].Message != waitingID || mailLog.Bounces[1].Message != noAnswerID {
		t.Errorf("bounces %+v, want the rest of mainlog.1 and then mainlog", mailLog.Bounces)
	}
	if mailLog.Inode != inodeOf(t, job.path(mailMainLog)) || mailLog.Offset != int64(len(current)) {
		t.Errorf("stopped at %d of inode %d", mailLog.Offset, mailLog.Inode)
	}
}

func TestReadMailLogReadsFromTheStartOfAnUnknownPlace(t *testing.T) {
	job, _ := mailLogJob(t)
	current := eximLine(noAnswerID, "** c@example.org : Unrouteable address")
	writeFile(t, job.path(mailMainLog), current)
	inode := inodeOf(t, job.path(mailMainLog))

	for _, fields := range []rootapi.MailLogFields{{Inode: inode + 1, Offset: 3}, {Inode: inode, Offset: int64(len(current)) + 1}} {
		mailLog := readMailLogOf(t, job, fields)
		if len(mailLog.Bounces) != 1 || mailLog.Offset != int64(len(current)) {
			t.Errorf("from %+v read %+v, want mainlog from its start", fields, mailLog)
		}
	}
}

// Rule: a read stays under one answer and stops at a whole line with more left; the next reads
// from there take the rest, and every line counts once.
func TestReadMailLogGoesOnWhereTheLastReadStopped(t *testing.T) {
	job, _ := mailLogJob(t)
	longDomain := strings.Repeat("a", 63) + "." + strings.Repeat("b", 63) + "." + strings.Repeat("c", 63) + "." + strings.Repeat("d", 61)
	// keptDomain is the longest a domain of the panel may be, 80 bytes.
	keptDomain := func(number int) string { return fmt.Sprintf("x%039d.%031d.example", number, number) }
	var log strings.Builder
	for number := range 2000 {
		id := fmt.Sprintf("1xbrX5-%011d-0aaa", number)
		log.WriteString(signedInArrival(id, longDomain))
		log.WriteString(signedInArrival(id, keptDomain(number)))
		log.WriteString(eximLine(id, "** nobody@example.org : Unrouteable address"))
		log.WriteString(smtpFailure(fmt.Sprintf("2001:db8:ffff:ffff:ffff:ffff:ffff:%x", number), strings.Repeat("n", 64)))
	}
	writeFile(t, job.path(mailMainLog), log.String())
	fields := rootapi.MailLogFields{Inode: inodeOf(t, job.path(mailMainLog))}

	var arrivals, bounces, failures, reads int
	for {
		mailLog := readMailLogOf(t, job, fields)
		arrivals += len(mailLog.Arrivals)
		bounces += len(mailLog.Bounces)
		failures += len(mailLog.SignInFailures)
		reads++
		if !mailLog.HasMore {
			break
		}
		if mailLog.Offset <= fields.Offset || log.String()[mailLog.Offset-1] != '\n' {
			t.Fatalf("stopped at %d after %d, not after a whole line", mailLog.Offset, fields.Offset)
		}
		fields.Offset = mailLog.Offset
	}
	if arrivals != 2000 || bounces != 2000 || failures != 2000 || reads < 4 {
		t.Errorf("counted %d arrivals, %d bounces and %d failures in %d reads; want 2000 each in several", arrivals, bounces, failures, reads)
	}
}

func TestReadMailLogRefusesANegativeOffsetAndWithoutTheMailServer(t *testing.T) {
	job, _ := mailLogJob(t)
	if answer := readMailLogAnswer(t, job, rootapi.MailLogFields{Offset: -1}); answer.Error != rootapi.CodeInvalid {
		t.Errorf("a negative offset: %+v", answer)
	}
	without := newJob(t, twoAccounts())
	if answer := readMailLogAnswer(t, without, rootapi.MailLogFields{}); answer.Error != rootapi.CodeUnreachable {
		t.Errorf("without the mail server: %+v", answer)
	}
}

func TestTheReadsOfMonitoringAreRefusedBusyBesideAnother(t *testing.T) {
	requests := map[rootapi.Operation]any{
		rootapi.ReadMailLog:    rootapi.MailLogFields{},
		rootapi.ReadSignIns:    rootapi.SignInsFields{Service: rootapi.SignInsOfSSH},
		rootapi.ReadDiskHealth: rootapi.NoFields{},
	}
	for operation, fields := range requests {
		t.Run(string(operation), func(t *testing.T) {
			system := twoAccounts()
			server, _ := newTestServer(t, system)
			release, err := server.takePlaceBeside(operation)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			if answer := server.operateBeside(requestFor(t, operation, fields), besideOperations[operation]); answer.Error != rootapi.CodeBusy {
				t.Errorf("answered %+v, want busy", answer)
			}
			if commands := system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q", commands)
			}
		})
	}
}
