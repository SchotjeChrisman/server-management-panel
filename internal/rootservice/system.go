package rootservice

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"syscall"
)

// System is everything the root service asks of the machine it runs on.
// The checks only ever see this interface, so the tests run them without root against a stand-in.
type System interface {
	PeerUid(conn *net.UnixConn) (uint32, error)
	UserExists(name string) (bool, error)
	GroupExists(name string) (bool, error)
	UserInGroup(username, groupName string) (bool, error)
	PathExists(path string) (bool, error)
	Run(program string, arguments ...string) error
}

// commandEnvironment is all a command gets to see; nothing of panel-root's own environment reaches it.
var commandEnvironment = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}

// Host is the real machine.
type Host struct{}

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

// PathExists does not follow a symbolic link: a link at the path is something that exists there.
func (Host) PathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Run starts the program directly, never through a shell, and waits for it.
func (Host) Run(program string, arguments ...string) error {
	command := exec.Command(program, arguments...)
	command.Env = commandEnvironment
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", program, err, bytes.TrimSpace(output))
	}
	return nil
}
