package rootservice

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

const (
	frozenBounceID = "1xbrX5-0000000010w-0Xh5"
	frozenID       = "1xbrX5-0000000011L-0lHE"
	noAnswerID     = "1xbrX5-0000000012a-0aaa"
	tryLaterID     = "1xbrX5-0000000013b-0bbb"
	waitingID      = "1xbrX5-0000000014c-0ccc"
	notTriedID     = "1xbrX5-0000000015d-0ddd"
	unreadableID   = "1xbrX5-0000000016e-0eee"
)

var (
	countQueueCommand = []string{eximProgram, "-bpc"}
	listQueueCommand  = []string{eximProgram, "-bp"}
)

// socketServer serves on a socket in front of the system, with its own stand-in /.
func socketServer(t *testing.T, system *fakeSystem) (*Server, rootapi.Client) {
	t.Helper()
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := Listen(socketPath, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	system.callerUid = uint32(os.Getuid())
	server := NewServer(uint32(os.Getuid()), system, log.New(&bytes.Buffer{}, "", 0))
	server.fileRoot = newFileRoot(t)
	go server.Serve(listener)
	return server, rootapi.Client{SocketPath: socketPath}
}

// installMailServer makes the job's machine one with the mail server installed.
func installMailServer(t *testing.T, job *job, system *fakeSystem) {
	t.Helper()
	system.paths = append(system.paths, eximProgram, doveadmProgram)
	for _, folder := range []string{mailFolder, dovecotFolder, eximMessageLogFolder} {
		if err := os.MkdirAll(job.path(folder), 0o750); err != nil {
			t.Fatal(err)
		}
	}
}

// eximWithQueue answers -bpc with the count, -bp with the listing, and every other command with
// nothing.
func eximWithQueue(count, listing string) func(Command) ([]byte, error) {
	return func(command Command) ([]byte, error) {
		switch {
		case command.Program == eximProgram && slices.Equal(command.Arguments, countQueueArguments):
			return []byte(count), nil
		case command.Program == eximProgram && slices.Equal(command.Arguments, listQueueArguments):
			return []byte(listing), nil
		}
		return nil, nil
	}
}

func queueEntry(id, sender string, recipients ...string) string {
	return fmt.Sprintf(" 5m   288 %s <%s>\n          %s\n\n", id, sender, strings.Join(recipients, "\n          "))
}

func frozenQueueEntry(id string) string {
	return fmt.Sprintf("25h  1.5K %s <> *** frozen ***\n          nobody@example.org\n\n", id)
}

// mailQueueServer serves a machine with the mail server and the queue of the listing.
func mailQueueServer(t *testing.T, count, listing string) (*Server, rootapi.Client, *fakeSystem, *job) {
	t.Helper()
	system := twoAccounts()
	system.answerCommand = eximWithQueue(count, listing)
	server, client := socketServer(t, system)
	job := server.newJob()
	installMailServer(t, job, system)
	return server, client, system, job
}

func TestReadMailQueueListsTheMessagesWithWhyTheyWait(t *testing.T) {
	recipients := []string{"a@example.org", "b@example.org", "c@example.org", "d@example.org", "e@example.org", "f@example.org", "g@example.org"}
	listing := frozenQueueEntry(frozenBounceID) + frozenQueueEntry(frozenID) +
		queueEntry(noAnswerID, "alice\x01@example.org", recipients...) + queueEntry(tryLaterID, "a@example.org", "x@example.org") +
		queueEntry(waitingID, "a@example.org", "x@example.org") + queueEntry(notTriedID, "a@example.org", "x@example.org") +
		queueEntry(unreadableID, "a@example.org", "x@example.org") + queueEntry("not-a-number", "a@example.org", "x@example.org")
	_, client, system, job := mailQueueServer(t, "12\n", listing)
	messageLog := func(id, text string) { writeFile(t, job.path(eximMessageLogFolder+"/"+id), text) }
	messageLog(frozenBounceID, "2026-12-11 10:00:00 *** Frozen (delivery error message)\n")
	messageLog(noAnswerID, "2026-12-11 10:00:00 x@example.org R=dnslookup T=remote_smtp defer (111): Connection refused\n")
	messageLog(tryLaterID, "2026-12-11 10:00:00 x@example.org R=dnslookup T=remote_smtp defer (-44) H=mx.example.org: SMTP error from remote mail server after RCPT TO: 451 later\n")
	messageLog(waitingID, "2026-12-11 10:00:00 x@example.org R=dnslookup T=remote_smtp defer (-53): retry time not reached for any host\n")
	messageLog(notTriedID, "2026-12-11 10:00:00 Received from a@example.org\n")
	if err := os.Symlink("/etc/shadow", job.path(eximMessageLogFolder+"/"+unreadableID)); err != nil {
		t.Fatal(err)
	}

	queue, err := client.ReadMailQueue(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	wantWhy := []string{rootapi.WhyFrozenBounce, rootapi.WhyFrozen, rootapi.WhyNoAnswer, rootapi.WhyTryLater, rootapi.WhyWaiting, rootapi.WhyNotTried, rootapi.WhyOther}
	var why []string
	for _, message := range queue.Messages {
		why = append(why, message.Why)
	}
	if !slices.Equal(why, wantWhy) || queue.Waiting != 12 {
		t.Fatalf("answered why %q of %d waiting, want %q of 12", why, queue.Waiting, wantWhy)
	}
	listed := queue.Messages[2]
	if listed.Sender != "alice?@example.org" || !slices.Equal(listed.Recipients, recipients[:rootapi.MaxListedRecipients]) || listed.RecipientCount != 7 ||
		listed.AgeMinutes != 5 || listed.SizeBytes != 288 || listed.IsFrozen || !queue.Messages[1].IsFrozen {
		t.Errorf("answered %+v", listed)
	}
	if commands := system.commandsRun(); !slices.EqualFunc(commands, [][]string{countQueueCommand, listQueueCommand}, slices.Equal) {
		t.Errorf("ran %q", commands)
	}
}

// Rule: at most 2000 messages are listed, in lines that each fit, however long their addresses.
func TestReadMailQueueListsAtMost2000MessagesInLinesThatFit(t *testing.T) {
	longAddress := strings.Repeat(`"`, 300) + "@example.org"
	var listing strings.Builder
	for number := range 2001 {
		id := fmt.Sprintf("1xbrX5-%011d-0aaa", number)
		listing.WriteString(queueEntry(id, longAddress, longAddress, longAddress, longAddress, longAddress, longAddress))
	}
	_, client, _, _ := mailQueueServer(t, "2001\n", listing.String())

	queue, err := client.ReadMailQueue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(queue.Messages) != 2000 || queue.Waiting != 2001 || len(queue.Messages[0].Sender) != rootapi.MaxAddressBytes {
		t.Errorf("listed %d of %d, the first %+v", len(queue.Messages), queue.Waiting, queue.Messages[0])
	}
}

func TestReadMailQueueWithoutTheMailServerIsUnreachable(t *testing.T) {
	system := twoAccounts()
	_, client := socketServer(t, system)
	if _, err := client.ReadMailQueue(context.Background()); !isRefusedWith(err, rootapi.CodeUnreachable) {
		t.Errorf("answered %v, want unreachable", err)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q", commands)
	}
}

func TestReadMailQueueIsRefusedBusyBesideAnother(t *testing.T) {
	server, client, _, _ := mailQueueServer(t, "0\n", "")
	release, err := server.takePlaceBeside(rootapi.ReadMailQueue)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := client.ReadMailQueue(context.Background()); !isRefusedWith(err, rootapi.CodeBusy) {
		t.Errorf("a second read: %v, want busy", err)
	}
}

// queuedMailJob is a machine with the mail server whose queue holds the two messages.
func queuedMailJob(t *testing.T) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	system.answerCommand = eximWithQueue("2\n", queueEntry(waitingID, "a@example.org", "x@example.org")+frozenQueueEntry(frozenID))
	job := newJob(t, system)
	installMailServer(t, job, system)
	return job, system
}

func TestSendQueuedMailStartsADeliveryUnitPerMessage(t *testing.T) {
	job, system := queuedMailJob(t)

	ask(t, job, rootapi.SendQueuedMail, rootapi.QueuedMailFields{IDs: []string{waitingID, frozenID}})

	want := [][]string{
		listQueueCommand,
		{systemctlProgram, "start", "--no-block", "server-panel-mail-send@" + waitingID + ".service"},
		{systemctlProgram, "start", "--no-block", "server-panel-mail-send@" + frozenID + ".service"},
	}
	if commands := system.commandsRun(); !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, want)
	}
}

func TestRemoveQueuedMailRemovesTheMessagesInOneRun(t *testing.T) {
	job, system := queuedMailJob(t)

	ask(t, job, rootapi.RemoveQueuedMail, rootapi.QueuedMailFields{IDs: []string{waitingID, frozenID}})

	want := [][]string{listQueueCommand, {eximProgram, "-Mrm", waitingID, frozenID}}
	if commands := system.commandsRun(); !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, want)
	}
}

// Rule: the actions on queued mail take 1 to 20 numbers by their rule, none twice, each in the
// queue at that moment; otherwise nothing runs for any of them.
func TestQueuedMailActionsRefuseWhatIsNotInTheQueue(t *testing.T) {
	tooMany := []string{}
	for number := range 21 {
		tooMany = append(tooMany, fmt.Sprintf("1xbrX5-%011d-0aaa", number))
	}
	tests := []struct {
		name string
		ids  []string
		code string
	}{
		{"none", []string{}, rootapi.CodeInvalid},
		{"21", tooMany, rootapi.CodeInvalid},
		{"one twice", []string{waitingID, waitingID}, rootapi.CodeInvalid},
		{"no number", []string{waitingID, "-Mrm"}, rootapi.CodeInvalid},
		{"a path", []string{"../../etc/x"}, rootapi.CodeInvalid},
		{"one not in the queue", []string{waitingID, notTriedID}, rootapi.CodeMissing},
	}
	for _, operation := range []rootapi.Operation{rootapi.SendQueuedMail, rootapi.RemoveQueuedMail} {
		for _, test := range tests {
			t.Run(string(operation)+" "+test.name, func(t *testing.T) {
				job, system := queuedMailJob(t)
				wantCode(t, job, operation, rootapi.QueuedMailFields{IDs: test.ids}, test.code)
				for _, command := range system.commandsRun() {
					if !slices.Equal(command, listQueueCommand) {
						t.Errorf("ran %q", command)
					}
				}
			})
		}
	}
}
