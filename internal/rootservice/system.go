package rootservice

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// System is everything the root service asks of the machine it runs on.
// The checks only ever see this interface, so the tests run them without root against a stand-in.
type System interface {
	PeerUid(conn *net.UnixConn) (uint32, error)
	UserExists(name string) (bool, error)
	GroupExists(name string) (bool, error)
	UserInGroup(username, groupName string) (bool, error)
	PathExists(path string) (bool, error)
	// Account returns the ids and the home folder of a system user that exists.
	Account(name string) (Account, error)
	// UserNameOf returns the name of the system user with the uid, and false when there is none.
	UserNameOf(uid uint32) (name string, isKnown bool, err error)
	// SetGroup gives a file or folder to a group; a link at the path is not followed.
	SetGroup(path, groupName string) error
	// SetOwner gives a file or folder to a system user and the user's own group; a link at the
	// path is not followed.
	SetOwner(path, username string) error
	// Run starts the program and waits for it. A program that could not be started, was stopped
	// for taking too long or ended with another exit status than 0 is an error; the status is
	// then read with exitStatus.
	Run(command Command) (output []byte, err error)
	// RunProgram is Run for package mariadb, which knows nothing of Command.
	RunProgram(program string, arguments []string, input string) (output []byte, err error)
	// AccountWork has a second copy of this program do the task as the account and returns what
	// the copy answered. Whatever the account itself could not do fails there.
	AccountWork(account Account, task AccountTask) (result jsontext.Value, err error)
	// StartHomeWork starts the account-work copy of a home operation as the account; the root
	// service then talks with it over its two pipes.
	StartHomeWork(account Account) (*HomeCopy, error)
}

// Account is a system user as the system knows it.
type Account struct {
	Uid  uint32
	Gid  uint32
	Home string
}

// Command is one program to run with its argument list. Input is what it reads on standard input.
type Command struct {
	Program   string
	Arguments []string
	Input     string
	// Timeout replaces how long the program may run, when it is not zero.
	Timeout time.Duration
}

// programTimeout is how long a program may run before it is killed.
const programTimeout = 60 * time.Second

// pipesWait is how long Run still waits for the output of a program that has ended or was killed,
// in case something it started holds the pipe open.
const pipesWait = time.Second

// commandEnvironment is all a command gets to see; nothing of panel-root's own environment reaches it.
var commandEnvironment = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}

// Host is the real machine.
type Host struct {
	// ProgramTimeout replaces programTimeout when it is not zero.
	ProgramTimeout time.Duration
}

func (host Host) programTimeout() time.Duration {
	if host.ProgramTimeout != 0 {
		return host.ProgramTimeout
	}
	return programTimeout
}

// PeerUid asks the kernel which user opened the other end of the connection.
// The caller cannot forge this, unlike anything it sends.
func (Host) PeerUid(conn *net.UnixConn) (uint32, error) {
	rawConn, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var credentials *syscall.Ucred
	var credentialsErr error
	err = rawConn.Control(func(fileDescriptor uintptr) {
		credentials, credentialsErr = syscall.GetsockoptUcred(int(fileDescriptor), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if err != nil {
		return 0, err
	}
	if credentialsErr != nil {
		return 0, credentialsErr
	}
	return credentials.Uid, nil
}

func (Host) UserExists(name string) (bool, error) {
	_, err := user.Lookup(name)
	var unknownUser user.UnknownUserError
	if errors.As(err, &unknownUser) {
		return false, nil
	}
	return err == nil, err
}

func (Host) GroupExists(name string) (bool, error) {
	_, err := user.LookupGroup(name)
	var unknownGroup user.UnknownGroupError
	if errors.As(err, &unknownGroup) {
		return false, nil
	}
	return err == nil, err
}

func (Host) UserInGroup(username, groupName string) (bool, error) {
	account, err := user.Lookup(username)
	if err != nil {
		return false, err
	}
	group, err := user.LookupGroup(groupName)
	if err != nil {
		return false, err
	}
	groupIds, err := account.GroupIds()
	if err != nil {
		return false, err
	}
	return slices.Contains(groupIds, group.Gid), nil
}

func (Host) PathExists(path string) (bool, error) {
	return exists(path)
}

// exists does not follow a symbolic link: a link at the path is something that exists there.
func exists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (Host) Account(name string) (Account, error) {
	found, err := user.Lookup(name)
	if err != nil {
		return Account{}, err
	}
	uid, err := strconv.ParseUint(found.Uid, 10, 32)
	if err != nil {
		return Account{}, fmt.Errorf("the uid of %s is not a number: %w", name, err)
	}
	gid, err := strconv.ParseUint(found.Gid, 10, 32)
	if err != nil {
		return Account{}, fmt.Errorf("the gid of %s is not a number: %w", name, err)
	}
	return Account{Uid: uint32(uid), Gid: uint32(gid), Home: found.HomeDir}, nil
}

func (Host) UserNameOf(uid uint32) (string, bool, error) {
	found, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	var unknownUser user.UnknownUserIdError
	if errors.As(err, &unknownUser) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return found.Username, true, nil
}

func (Host) SetGroup(path, groupName string) error {
	group, err := user.LookupGroup(groupName)
	if err != nil {
		return err
	}
	groupId, err := strconv.Atoi(group.Gid)
	if err != nil {
		return fmt.Errorf("the gid of the group %s is not a number: %w", groupName, err)
	}
	const keepOwner = -1
	return os.Lchown(path, keepOwner, groupId)
}

func (host Host) SetOwner(path, username string) error {
	account, err := host.Account(username)
	if err != nil {
		return err
	}
	return os.Lchown(path, int(account.Uid), int(account.Gid))
}

// Run starts the program directly, never through a shell, and waits for it.
func (host Host) Run(command Command) ([]byte, error) {
	timeout := host.programTimeout()
	if command.Timeout != 0 {
		timeout = command.Timeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	process := exec.CommandContext(ctx, command.Program, command.Arguments...)
	process.Env = commandEnvironment
	process.Stdin = strings.NewReader(command.Input)
	process.WaitDelay = pipesWait
	output, err := process.CombinedOutput()
	if ctx.Err() != nil {
		return output, fmt.Errorf("%s: stopped, it ran longer than %s", command.Program, timeout)
	}
	if err != nil {
		return output, fmt.Errorf("%s: %w", command.Program, err)
	}
	return output, nil
}

func (host Host) RunProgram(program string, arguments []string, input string) ([]byte, error) {
	return host.Run(Command{Program: program, Arguments: arguments, Input: input})
}

// exitStatus returns the exit status of a program that Run reported as failed, and false for a
// program that never ran to its end.
func exitStatus(runErr error) (status int, hasEnded bool) {
	var ended interface{ ExitCode() int }
	if !errors.As(runErr, &ended) || ended.ExitCode() < 0 {
		return 0, false
	}
	return ended.ExitCode(), true
}
