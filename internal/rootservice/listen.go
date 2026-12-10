package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

const (
	socketMode fs.FileMode = 0o660
	rootUid                = 0
	// groupOrOthersCanWrite are the mode bits that let anyone but the owner change a folder.
	groupOrOthersCanWrite fs.FileMode = 0o022
)

// Listen creates the socket at socketPath with mode 0660 and gives it to the group groupId,
// so that members of that group can connect and nobody else can.
func Listen(socketPath string, groupId int) (*net.UnixListener, error) {
	if err := removeStaleSocket(socketPath); err != nil {
		return nil, err
	}
	// The umask makes the kernel create the socket with its final mode.
	// A chmod afterwards would leave a moment in which anyone could connect.
	previousUmask := syscall.Umask(int(fs.ModePerm &^ socketMode))
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
	syscall.Umask(previousUmask)
	if err != nil {
		return nil, err
	}
	if err := os.Chown(socketPath, -1, groupId); err != nil {
		listener.Close()
		return nil, err
	}
	return listener, nil
}

// removeStaleSocket removes the socket file a panel-root that was killed left behind.
// It does so only where nobody but root can put files: in any other folder the file to remove
// could have been placed there by the web user.
func removeStaleSocket(socketPath string) error {
	socketInfo, err := os.Lstat(socketPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if socketInfo.Mode().Type() != fs.ModeSocket {
		return fmt.Errorf("%s exists and is not a socket", socketPath)
	}
	if someoneListens(socketPath) {
		return fmt.Errorf("another program is listening on %s", socketPath)
	}
	folder := filepath.Dir(socketPath)
	folderInfo, err := os.Stat(folder)
	if err != nil {
		return err
	}
	folderOwner := folderInfo.Sys().(*syscall.Stat_t).Uid
	if !onlyRootCanWrite(folderOwner, folderInfo.Mode()) {
		return fmt.Errorf("an old socket is at %s and is not removed, because others than root can write the folder %s", socketPath, folder)
	}
	return os.Remove(socketPath)
}

func someoneListens(socketPath string) bool {
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func onlyRootCanWrite(folderOwner uint32, folderMode fs.FileMode) bool {
	return folderOwner == rootUid && folderMode&groupOrOthersCanWrite == 0
}
