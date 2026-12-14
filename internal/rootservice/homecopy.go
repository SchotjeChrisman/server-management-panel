package rootservice

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// HomeWorkArgument is the one argument that makes panel-root the account-work copy of a home
// operation (package accountwork). Unlike the copy of AccountWorkArgument it holds a conversation
// of several lines with the root service on its standard input and output while it works.
const HomeWorkArgument = "home-work"

// HomeCopy is a running account-work copy of a home operation. The root service writes lines to
// Input and reads lines from Output; the two pipes are the only way to the copy, and the root
// service's socket never reaches it.
type HomeCopy struct {
	Input  *os.File
	Output *os.File
	// ended is closed once the copy has ended.
	ended <-chan struct{}
	kill  func() error
}

// StartHomeWork starts this program again as the account, as AccountWork does, with a pipe for
// its input and one for its output.
func (Host) StartHomeWork(account Account) (*HomeCopy, error) {
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	process := exec.Command(program, HomeWorkArgument)
	process.Env = []string{}
	process.Dir = "/"
	process.SysProcAttr = &syscall.SysProcAttr{
		Credential: &syscall.Credential{Uid: account.Uid, Gid: account.Gid, Groups: []uint32{}},
	}
	return startHomeCopy(process)
}

// startHomeCopy starts the process with two pipes of its own, in a process group of its own. The
// process gets the far ends as its standard input and output and nothing else; stderr goes
// nowhere.
func startHomeCopy(process *exec.Cmd) (*HomeCopy, error) {
	if process.SysProcAttr == nil {
		process.SysProcAttr = &syscall.SysProcAttr{}
	}
	// A program the copy starts, such as a dump, is in the copy's group, so a kill of the group
	// ends it with the copy.
	process.SysProcAttr.Setpgid = true
	copyInput, input, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	output, copyOutput, err := os.Pipe()
	if err != nil {
		return nil, errors.Join(err, copyInput.Close(), input.Close())
	}
	process.Stdin = copyInput
	process.Stdout = copyOutput
	err = process.Start()
	// The copy holds its own ends now; the root service keeps only its own.
	closeErr := errors.Join(copyInput.Close(), copyOutput.Close())
	if err != nil {
		return nil, errors.Join(err, closeErr, input.Close(), output.Close())
	}
	ended := make(chan struct{})
	go func() {
		process.Wait()
		close(ended)
	}()
	group := process.Process.Pid
	kill := func() error { return syscall.Kill(-group, syscall.SIGKILL) }
	return &HomeCopy{Input: input, Output: output, ended: ended, kill: kill}, nil
}

// end stops the copy: it closes the copy's input, which the copy watches and stops on, and its
// output, so that a copy that still writes ends too. A copy that has not ended after the grace is
// killed with what it started; end says whether it had to be.
func (homeCopy *HomeCopy) end(grace time.Duration) (wasKilled bool) {
	homeCopy.Input.Close()
	homeCopy.Output.Close()
	select {
	case <-homeCopy.ended:
		return false
	case <-time.After(grace):
	}
	homeCopy.kill()
	<-homeCopy.ended
	return true
}
