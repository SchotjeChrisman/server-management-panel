package rootservice

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"serverpanel/internal/rootapi"
)

// AccountWork starts this program again as the account and has that copy do the task.
func (host Host) AccountWork(account Account, task AccountTask) (jsontext.Value, error) {
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), host.programTimeout())
	defer cancel()
	process, err := accountCopy(ctx, program, account, task)
	if err != nil {
		return nil, err
	}
	return answerOfCopy(process)
}

// accountCopy prepares the copy: the account's uid and gid and no other group, no environment,
// the working folder /, and the task as the one line on its standard input.
func accountCopy(ctx context.Context, program string, account Account, task AccountTask) (*exec.Cmd, error) {
	line, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	process := exec.CommandContext(ctx, program, AccountWorkArgument)
	process.Env = []string{}
	process.Dir = "/"
	process.Stdin = bytes.NewReader(append(line, '\n'))
	process.WaitDelay = pipesWait
	process.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{Uid: account.Uid, Gid: account.Gid, Groups: []uint32{}},
	}
	return process, nil
}

// answerOfCopy runs the copy and reads its one answer line. The copy runs as the account, so
// what it writes is bounded and read as strictly as a request.
func answerOfCopy(process *exec.Cmd) (jsontext.Value, error) {
	written := &boundedBuffer{maxBytes: rootapi.MaxAnswerBytes}
	process.Stdout = written
	if err := process.Run(); err != nil {
		return nil, fmt.Errorf("account work: %w", err)
	}
	var answer accountAnswer
	if err := json.Unmarshal(written.content.Bytes(), &answer, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("account work answered what is no answer: %w", err)
	}
	if answer.Error != "" {
		return nil, errors.New(answer.Error)
	}
	return answer.Result, nil
}

// boundedBuffer keeps what is written to it and fails the write that would make it more than
// maxBytes, which ends the reading of a program's output.
type boundedBuffer struct {
	content  bytes.Buffer
	maxBytes int
}

func (buffer *boundedBuffer) Write(written []byte) (int, error) {
	if buffer.content.Len()+len(written) > buffer.maxBytes {
		return 0, fmt.Errorf("more than %d bytes were written", buffer.maxBytes)
	}
	return buffer.content.Write(written)
}
