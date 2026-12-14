package rootservice

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

func panelMessage() rootapi.MailMessageFields {
	return rootapi.MailMessageFields{To: "anna@example.net", Subject: "Reset your password", Text: "Follow the link.\n"}
}

// mailSystemWithHostname is a machine after the install step on which write_mail_server ran.
func mailSystemWithHostname(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	job, system := mailSystem(t)
	writeFile(t, job.path(mailHostnameFile), mailHostname+"\n")
	return job, system
}

func TestSendMailHandsTheWholeMessageToEximsQueue(t *testing.T) {
	job, system := mailSystemWithHostname(t)

	ask(t, job, rootapi.SendMail, panelMessage())

	want := [][]string{{"/usr/sbin/exim4", "-odq", "-oi", "-f", "noreply", "--", "anna@example.net"}}
	if commands := system.commandsRun(); !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, want)
	}
	wantInput := string(mailserver.Message(mailHostname, "anna@example.net", "Reset your password", "Follow the link.\n"))
	if !slices.Equal(system.inputs, []string{wantInput}) {
		t.Errorf("Exim read %q, want the message %q", system.inputs, wantInput)
	}
}

func TestSendMailRefusesAFieldThatBreaksItsRuleAndRunsNothing(t *testing.T) {
	tests := map[string]func(fields *rootapi.MailMessageFields){
		"a receiver that is no outside address": func(fields *rootapi.MailMessageFields) { fields.To = "anna" },
		"a receiver that begins with -":         func(fields *rootapi.MailMessageFields) { fields.To = "-oX@example.net" },
		"a receiver of Exim's own signs":        func(fields *rootapi.MailMessageFields) { fields.To = "|/bin/sh@example.net" },
		"two receivers":                         func(fields *rootapi.MailMessageFields) { fields.To = "anna@example.net,bob@example.net" },
		"an empty subject":                      func(fields *rootapi.MailMessageFields) { fields.Subject = "" },
		"a subject of two lines":                func(fields *rootapi.MailMessageFields) { fields.Subject = "Hello\nBcc: bob@example.net" },
		"a subject over 200 bytes":              func(fields *rootapi.MailMessageFields) { fields.Subject = strings.Repeat("é", 101) },
		"an empty text":                         func(fields *rootapi.MailMessageFields) { fields.Text = "" },
		"a text over 16384 bytes":               func(fields *rootapi.MailMessageFields) { fields.Text = strings.Repeat("a", 16385) },
	}
	for name, breakRule := range tests {
		t.Run(name, func(t *testing.T) {
			job, system := mailSystemWithHostname(t)
			fields := panelMessage()
			breakRule(&fields)

			wantCode(t, job, rootapi.SendMail, fields, rootapi.CodeInvalid)

			if commands := system.commandsRun(); len(commands) > 0 {
				t.Errorf("ran %q, want nothing", commands)
			}
		})
	}
}

func TestSendMailIsUnreachableWithoutTheMailServerOrItsHostname(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		job := newJob(t, twoAccounts())
		wantCode(t, job, rootapi.SendMail, panelMessage(), rootapi.CodeUnreachable)
	})
	t.Run("no hostname yet", func(t *testing.T) {
		job, system := mailSystem(t)
		wantCode(t, job, rootapi.SendMail, panelMessage(), rootapi.CodeUnreachable)
		if commands := system.commandsRun(); len(commands) > 0 {
			t.Errorf("ran %q, want nothing", commands)
		}
	})
}

func TestSendMailRefusesTheMessageAfterThePanelsMessagesOfAnHour(t *testing.T) {
	job, system := mailSystemWithHostname(t)
	now := time.Now()
	for range maxPanelMessages - 1 {
		job.panelMail.note(now)
	}

	ask(t, job, rootapi.SendMail, panelMessage())
	wantCode(t, job, rootapi.SendMail, panelMessage(), rootapi.CodeTooMany)

	if commands := system.commandsRun(); len(commands) != 1 {
		t.Errorf("ran %q, want the 300th message alone", commands)
	}
}

func TestSendMailCountsOnlyTheLastHour(t *testing.T) {
	job, _ := mailSystemWithHostname(t)
	anHourAgo := time.Now().Add(-panelMessagesCountedOver)
	for range maxPanelMessages {
		job.panelMail.note(anHourAgo)
	}

	ask(t, job, rootapi.SendMail, panelMessage())
}

func TestSendMailThatEximRefusesFailsAndDoesNotCount(t *testing.T) {
	job, system := mailSystemWithHostname(t)
	system.commandErr = exitedWith(1)

	wantCode(t, job, rootapi.SendMail, panelMessage(), rootapi.CodeFailed)

	if len(job.panelMail.moments) != 0 {
		t.Errorf("counted %d messages, want none", len(job.panelMail.moments))
	}
}

func TestSendMailFailsOnAHostnameFileItDidNotWrite(t *testing.T) {
	job, _ := mailSystem(t)
	writeFile(t, job.path(mailHostnameFile), "server.example.net\nother.example.net\n")

	err := refused(t, job, rootapi.SendMail, panelMessage())

	var coded *codedError
	if !errors.As(err, &coded) || coded.code != rootapi.CodeFailed {
		t.Errorf("got %v, want the code failed", err)
	}
}
