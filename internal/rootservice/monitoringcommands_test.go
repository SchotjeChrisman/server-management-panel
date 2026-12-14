package rootservice

import (
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// TestMonitoringCommandsAgainstGoldenFile holds every program the operations of monitoring start,
// with its arguments, one line per command and an argument per field.
func TestMonitoringCommandsAgainstGoldenFile(t *testing.T) {
	var commands [][]string

	queueJob, queueSystem := queuedMailJob(t)
	if _, _, err := queueJob.readMailQueue(); err != nil {
		t.Fatal(err)
	}
	ask(t, queueJob, rootapi.SendQueuedMail, rootapi.QueuedMailFields{IDs: []string{waitingID}})
	ask(t, queueJob, rootapi.RemoveQueuedMail, rootapi.QueuedMailFields{IDs: []string{waitingID, frozenID}})
	commands = append(commands, queueSystem.commandsRun()...)

	signInsMachine, signInsSystem := signInsJob(t, "", nil)
	for _, service := range []string{rootapi.SignInsOfSSH, rootapi.SignInsOfMailboxes} {
		wantAnswerOK(t, readSignInsAnswer(t, signInsMachine, rootapi.SignInsFields{Service: service, SinceMicro: signInsSince}))
	}
	commands = append(commands, signInsSystem.commandsRun()...)

	diskMachine, diskSystem := diskHealthJob(t, "sda", "nvme0n1")
	wantAnswerOK(t, readDiskHealthAnswer(t, diskMachine))
	commands = append(commands, diskSystem.commandsRun()...)

	var golden strings.Builder
	for _, command := range commands {
		golden.WriteString(strings.Join(command, "\t") + "\n")
	}
	checkGolden(t, "monitoring-commands", []byte(golden.String()))
}
