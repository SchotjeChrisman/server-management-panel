package rootservice

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// ftpFailureLine is a line of ProFTPD's log of a failed sign-in at the second of the day.
func ftpFailureLine(second int, address string) string {
	return fmt.Sprintf("2026-12-11 02:%02d:%02d,077 server proftpd[3286] %s (%s[%s]): USER web@example.org (Login failed): Incorrect password\n",
		second/60, second%60, address, address, address)
}

func ftpFailureMoment(second int) int64 {
	return time.Date(2026, time.December, 11, 2, second/60, second%60, 0, time.Local).Unix()
}

func readFTPFailures(t *testing.T, job *job, since int64) rootapi.FTPSignInFailures {
	t.Helper()
	var failures rootapi.FTPSignInFailures
	if err := json.Unmarshal(ask(t, job, rootapi.ReadFTPSignInFailures, rootapi.FTPSignInFailuresFields{Since: since}), &failures); err != nil {
		t.Fatal(err)
	}
	return failures
}

func TestReadFTPSignInFailuresReadsBothLogsOldestFirst(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	writeFile(t, job.path(ftpServerLogBefore), ftpFailureLine(1, "10.0.0.1")+ftpFailureLine(2, "10.0.0.2"))
	writeFile(t, job.path(ftpServerLog), ftpFailureLine(3, "::ffff:10.0.0.3")+
		"2026-12-11 02:00:04,000 server proftpd[3286] 10.0.0.4 (10.0.0.4[10.0.0.4]): USER web@example.org: Login successful.\n"+
		ftpFailureLine(5, "2001:db8::5"))

	failures := readFTPFailures(t, job, ftpFailureMoment(1))

	want := rootapi.FTPSignInFailures{Failures: []rootapi.FTPSignInFailure{
		{MomentUnix: ftpFailureMoment(2), Address: "10.0.0.2", Name: "web@example.org"},
		{MomentUnix: ftpFailureMoment(3), Address: "10.0.0.3", Name: "web@example.org"},
		{MomentUnix: ftpFailureMoment(5), Address: "2001:db8::5", Name: "web@example.org"},
	}}
	if !reflect.DeepEqual(failures, want) {
		t.Errorf("read %+v, want %+v", failures, want)
	}
}

// Rule: a typed name that breaks the rule for a kept name comes back empty, so what a stranger
// typed never leaves the root service.
func TestReadFTPSignInFailuresAnswersNoNameThatBreaksTheRule(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	writeFile(t, job.path(ftpServerLog), "2026-12-11 02:00:01,077 server proftpd[3286] 10.0.0.1 (10.0.0.1[10.0.0.1]): USER Evil Name\x1b[31m (Login failed): Incorrect password\n")

	failures := readFTPFailures(t, job, 0)

	want := []rootapi.FTPSignInFailure{{MomentUnix: ftpFailureMoment(1), Address: "10.0.0.1"}}
	if !reflect.DeepEqual(failures.Failures, want) {
		t.Errorf("read %+v, want %+v", failures.Failures, want)
	}
}

func TestReadFTPSignInFailuresWithoutLogsReadsNone(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	if failures := readFTPFailures(t, job, 0); len(failures.Failures) != 0 || failures.HasMore {
		t.Errorf("read %+v, want none", failures)
	}
}

func TestReadFTPSignInFailuresAnswersAtMostItsCap(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	writeFile(t, job.path(ftpServerLog), strings.Repeat(ftpFailureLine(1, "10.0.0.1"), rootapi.MaxFTPSignInFailures+1))

	failures := readFTPFailures(t, job, 0)

	if len(failures.Failures) != rootapi.MaxFTPSignInFailures || !failures.HasMore {
		t.Errorf("read %d and more %v, want %d and more", len(failures.Failures), failures.HasMore, rootapi.MaxFTPSignInFailures)
	}
}

func TestReadFTPSignInFailuresRefusesALinkAndANegativeSince(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	writeFile(t, job.path("/etc/shadow"), ftpFailureLine(1, "10.0.0.1"))
	if err := os.MkdirAll(job.path("/var/log/proftpd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(job.path("/etc/shadow"), job.path(ftpServerLog)); err != nil {
		t.Fatal(err)
	}
	wantCode(t, job, rootapi.ReadFTPSignInFailures, rootapi.FTPSignInFailuresFields{Since: 0}, rootapi.CodeFailed)
	wantCode(t, job, rootapi.ReadFTPSignInFailures, rootapi.FTPSignInFailuresFields{Since: -1}, rootapi.CodeInvalid)
}
