package rootservice

import (
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// leaveStaleSocket makes the socket file a killed program leaves behind: nobody listens on it.
func leaveStaleSocket(t *testing.T, socketPath string) {
	t.Helper()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	listener.Close()
}

func currentUmask() int {
	umask := syscall.Umask(0)
	syscall.Umask(umask)
	return umask
}

func TestListenCreatesTheSocketWithMode0660(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	umaskBefore := currentUmask()

	listener, err := Listen(socketPath, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	info, err := os.Lstat(socketPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Type() != fs.ModeSocket || info.Mode().Perm() != 0o660 {
		t.Errorf("mode is %v, want a socket with 0660", info.Mode())
	}
	if gid := info.Sys().(*syscall.Stat_t).Gid; gid != uint32(os.Getgid()) {
		t.Errorf("group is %d, want %d", gid, os.Getgid())
	}
	if umaskAfter := currentUmask(); umaskAfter != umaskBefore {
		t.Errorf("umask is %04o after Listen, want %04o as before", umaskAfter, umaskBefore)
	}
}

func TestListenFailsWithoutTheFolder(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "missing", "root.sock")
	umaskBefore := currentUmask()

	if _, err := Listen(socketPath, os.Getgid()); err == nil {
		t.Error("got no error, want one")
	}
	if umaskAfter := currentUmask(); umaskAfter != umaskBefore {
		t.Errorf("umask is %04o after a failed Listen, want %04o as before", umaskAfter, umaskBefore)
	}
}

func TestListenFailsWhenTheSocketCannotBeGivenToTheGroup(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can give a file to any group")
	}
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	const rootGid = 0

	if _, err := Listen(socketPath, rootGid); err == nil {
		t.Error("got no error, want one")
	}
	if _, err := os.Lstat(socketPath); err == nil {
		t.Error("the socket that nobody listens on was left behind")
	}
}

func TestListenKeepsAFileThatIsNotASocket(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	if err := os.WriteFile(socketPath, []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := Listen(socketPath, os.Getgid()); err == nil {
		t.Error("got no error, want one")
	}
	if content, _ := os.ReadFile(socketPath); string(content) != "kept" {
		t.Errorf("the file now holds %q, want it untouched", content)
	}
}

func TestListenKeepsASocketSomeoneListensOn(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	first, err := Listen(socketPath, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	if _, err := Listen(socketPath, os.Getgid()); err == nil {
		t.Error("the second Listen got no error, want one")
	}
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		t.Fatalf("the first listener cannot be reached any more: %v", err)
	}
	conn.Close()
}

func TestListenKeepsAStaleSocketInAFolderOthersCanWrite(t *testing.T) {
	folder := t.TempDir()
	if err := os.Chmod(folder, 0o777); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(folder, "root.sock")
	leaveStaleSocket(t, socketPath)

	if _, err := Listen(socketPath, os.Getgid()); err == nil {
		t.Error("got no error, want one")
	}
	if _, err := os.Lstat(socketPath); err != nil {
		t.Errorf("the stale socket is gone: %v", err)
	}
}

func TestListenKeepsAStaleSocketInAFolderThatIsNotRoots(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("as root every temporary folder is root's")
	}
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	leaveStaleSocket(t, socketPath)

	if _, err := Listen(socketPath, os.Getgid()); err == nil {
		t.Error("got no error, want one")
	}
	if _, err := os.Lstat(socketPath); err != nil {
		t.Errorf("the stale socket is gone: %v", err)
	}
}

func TestListenReplacesAStaleSocketInRootsFolder(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("needs a folder that belongs to root; run as root in the try-out container")
	}
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	leaveStaleSocket(t, socketPath)

	listener, err := Listen(socketPath, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		t.Fatalf("the new socket cannot be reached: %v", err)
	}
	conn.Close()
}

func TestOnlyRootCanWrite(t *testing.T) {
	tests := []struct {
		about string
		owner uint32
		mode  fs.FileMode
		want  bool
	}{
		{"root's folder as the units make it", 0, fs.ModeDir | 0o750, true},
		{"root's folder closed to all others", 0, fs.ModeDir | 0o700, true},
		{"root's folder open to read for all", 0, fs.ModeDir | 0o755, true},
		{"root's folder its group can write", 0, fs.ModeDir | 0o770, false},
		{"root's folder everyone can write", 0, fs.ModeDir | 0o757, false},
		{"a folder like /tmp", 0, fs.ModeDir | fs.ModeSticky | 0o777, false},
		{"the web user's own folder", 999, fs.ModeDir | 0o700, false},
	}
	for _, test := range tests {
		if got := onlyRootCanWrite(test.owner, test.mode); got != test.want {
			t.Errorf("%s: onlyRootCanWrite(%d, %v) = %v, want %v", test.about, test.owner, test.mode, got, test.want)
		}
	}
}
