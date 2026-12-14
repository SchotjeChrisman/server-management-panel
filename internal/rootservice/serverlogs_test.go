package rootservice

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

const (
	webErrorLog = "/var/log/apache2/error.log"
	mainLog     = "/var/log/exim4/mainlog"
)

type logMachine struct {
	t      *testing.T
	server *Server
	system *fakeSystem
	job    *job
}

func newLogMachine(t *testing.T) *logMachine {
	t.Helper()
	system := &fakeSystem{}
	server, _ := newTestServer(t, system)
	return &logMachine{t: t, server: server, system: system, job: server.newJob()}
}

func (machine *logMachine) read(fields rootapi.LogFields) rootapi.Answer {
	machine.t.Helper()
	return machine.server.operateBeside(requestFor(machine.t, rootapi.ReadLog, fields), besideOperations[rootapi.ReadLog])
}

func (machine *logMachine) lines(fields rootapi.LogFields) rootapi.LogLines {
	machine.t.Helper()
	answer := machine.read(fields)
	wantAnswerOK(machine.t, answer)
	var lines rootapi.LogLines
	if err := json.Unmarshal(answer.Result, &lines); err != nil {
		machine.t.Fatal(err)
	}
	return lines
}

// webErrorLine is a line of Apache's error log at the moment.
func webErrorLine(moment time.Time, text string) string {
	return "[" + moment.Format("Mon Jan _2 15:04:05.000000 2006") + "] [core:error] [pid 1] " + text + "\n"
}

func TestReadLogAnswersTheLinesThatHoldTheTextWithoutCase(t *testing.T) {
	machine := newLogMachine(t)
	now := time.Now()
	writeFile(t, machine.job.path(webErrorLog), webErrorLine(now, "File does not exist: /var/www/robots.txt")+
		webErrorLine(now, "AH01630: client denied by server configuration")+
		webErrorLine(now, "FILE DOES NOT EXIST: /favicon.ico \x1b[2J"))

	lines := machine.lines(rootapi.LogFields{Log: "web-errors", Since: 0, Contains: "file does NOT"})

	if len(lines.Lines) != 2 || !strings.Contains(lines.Lines[0], "robots.txt") || !strings.HasSuffix(lines.Lines[1], "/favicon.ico ?[2J") {
		t.Errorf("read %q, want the two lines with the text, the escape made safe", lines.Lines)
	}
}

func TestReadLogKeepsTheLinesWithinTheTimeChoice(t *testing.T) {
	machine := newLogMachine(t)
	now := time.Now()
	writeFile(t, machine.job.path(webErrorLog), webErrorLine(now.Add(-2*time.Hour), "two hours ago")+
		"a line without a moment\n"+
		webErrorLine(now.Add(-30*time.Minute), "half an hour ago"))

	if lines := machine.lines(rootapi.LogFields{Log: "web-errors", Since: 3600}); len(lines.Lines) != 1 || !strings.Contains(lines.Lines[0], "half an hour ago") {
		t.Errorf("read %q in the last hour, want the line of half an hour ago", lines.Lines)
	}
	if lines := machine.lines(rootapi.LogFields{Log: "web-errors", Since: 0}); len(lines.Lines) != 3 {
		t.Errorf("read %q of everything, want 3 lines", lines.Lines)
	}
}

func TestReadLogReadsTheLastMegabyteOfALargeLog(t *testing.T) {
	machine := newLogMachine(t)
	oldLine := "2026-12-11 02:00:00 old line " + strings.Repeat("x", 100) + "\n"
	writeFile(t, machine.job.path(mainLog), strings.Repeat(oldLine, 2*1048576/len(oldLine))+"2026-12-12 02:00:00 the newest line\n")

	lines := machine.lines(rootapi.LogFields{Log: "mail", Since: 0})

	if lines.Lines[len(lines.Lines)-1] != "2026-12-12 02:00:00 the newest line" || !lines.HasMore {
		t.Errorf("ends with %q and more %v, want the newest line and more", lines.Lines[len(lines.Lines)-1], lines.HasMore)
	}
	for _, line := range lines.Lines {
		if !strings.HasPrefix(line, "2026-12-1") {
			t.Fatalf("read the cut line %q", line)
		}
	}
}

func TestReadLogAnswersWithinItsCaps(t *testing.T) {
	tests := map[string]string{
		"many short lines": strings.Repeat("2026-12-12 02:00:00 a short line\n", 1000),
		"long lines":       strings.Repeat("2026-12-12 02:00:00 "+strings.Repeat("\x01", 5000)+"\n", 200),
	}
	for about, content := range tests {
		t.Run(about, func(t *testing.T) {
			machine := newLogMachine(t)
			writeFile(t, machine.job.path(mainLog), content)

			answer := machine.read(rootapi.LogFields{Log: "mail", Since: 0})

			encoded, _ := json.Marshal(answer)
			var lines rootapi.LogLines
			if err := json.Unmarshal(answer.Result, &lines); err != nil {
				t.Fatal(err)
			}
			if len(encoded) > rootapi.MaxAnswerBytes || len(lines.Lines) > 300 || !lines.HasMore {
				t.Errorf("answered %d bytes and %d lines, more %v; want at most %d bytes and 300 lines, and more", len(encoded), len(lines.Lines), lines.HasMore, rootapi.MaxAnswerBytes)
			}
			for _, line := range lines.Lines {
				if len(line) > 1000 {
					t.Fatalf("a line of %d bytes, want at most 1000", len(line))
				}
			}
		})
	}
}

func TestReadLogRefusals(t *testing.T) {
	tests := []struct {
		about  string
		fields rootapi.LogFields
		code   string
	}{
		{"a key outside the list", rootapi.LogFields{Log: "/etc/shadow"}, rootapi.CodeInvalid},
		{"another time choice", rootapi.LogFields{Log: "mail", Since: 60}, rootapi.CodeInvalid},
		{"a line feed in the search", rootapi.LogFields{Log: "mail", Contains: "a\nb"}, rootapi.CodeInvalid},
		{"a log the server does not have", rootapi.LogFields{Log: "mail-rejected"}, rootapi.CodeMissing},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newLogMachine(t)
			wantRefusal(t, machine.read(test.fields), test.code)
			if commands := machine.system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q, want nothing", commands)
			}
		})
	}
}

func TestReadLogRefusesALinkInPlaceOfTheLog(t *testing.T) {
	machine := newLogMachine(t)
	writeFile(t, machine.job.path("/etc/shadow"), "root:secret\n")
	if err := os.MkdirAll(machine.job.path("/var/log/exim4"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(machine.job.path("/etc/shadow"), machine.job.path(mainLog)); err != nil {
		t.Fatal(err)
	}

	answer := machine.read(rootapi.LogFields{Log: "mail"})

	wantRefusal(t, answer, rootapi.CodeFailed)
	if strings.Contains(fmt.Sprint(answer), "secret") {
		t.Errorf("answered %+v, which holds the file linked to", answer)
	}
}

func TestReadLogReadsAUnitsJournal(t *testing.T) {
	machine := newLogMachine(t)
	machine.system.answerCommand = func(command Command) ([]byte, error) {
		if command.Program == systemctlProgram {
			return []byte("LoadState=loaded\n"), nil
		}
		return []byte("2026-12-12T02:00:00+0000 host named[1]: zone example.org/IN: loaded serial 3\n"), nil
	}
	before := time.Now().Unix()

	lines := machine.lines(rootapi.LogFields{Log: "dns", Since: 86400})

	if len(lines.Lines) != 1 {
		t.Errorf("read %q, want the journal's line", lines.Lines)
	}
	journal := machine.system.commandsRun()[1]
	wantStart := []string{"/usr/bin/journalctl", "--unit=named.service", "--output=short-iso", "--no-pager", "--quiet", "--lines=2000"}
	if !slices.Equal(journal[:len(wantStart)], wantStart) || len(journal) != len(wantStart)+1 {
		t.Fatalf("ran %q, want %q and a since", journal, wantStart)
	}
	var since int64
	if _, err := fmt.Sscanf(journal[len(wantStart)], "--since=@%d", &since); err != nil || since < before-86400 || since > before-86400+5 {
		t.Errorf("gave %q, want a day before now", journal[len(wantStart)])
	}
}

func TestReadLogOfAUnitTheServerDoesNotHaveIsMissing(t *testing.T) {
	machine := newLogMachine(t)
	machine.system.commandOutput = "LoadState=not-found\n"

	wantRefusal(t, machine.read(rootapi.LogFields{Log: "databases"}), rootapi.CodeMissing)

	if commands := machine.system.commandsRun(); len(commands) != 1 {
		t.Errorf("ran %q, want systemctl show alone", commands)
	}
}

func TestReadLogOfTheSystemReadsFromItsPriorityUp(t *testing.T) {
	machine := newLogMachine(t)

	machine.lines(rootapi.LogFields{Log: "system"})

	want := [][]string{{"/usr/bin/journalctl", "--priority=warning", "--output=short-iso", "--no-pager", "--quiet", "--lines=2000"}}
	if commands := machine.system.commandsRun(); !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, want)
	}
}

func TestReadsBesideTheOthersHaveTheirPlaces(t *testing.T) {
	machine := newLogMachine(t)
	writeFile(t, machine.job.path(mainLog), "2026-12-12 02:00:00 a line\n")
	var releases []func()
	for range 2 {
		release, err := machine.server.takePlaceBeside(rootapi.ReadLog)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, release)
	}

	wantRefusal(t, machine.read(rootapi.LogFields{Log: "mail"}), rootapi.CodeBusy)

	releases[0]()
	wantAnswerOK(t, machine.read(rootapi.LogFields{Log: "mail"}))
	releases[1]()
}
