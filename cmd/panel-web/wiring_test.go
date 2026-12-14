package main

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"net"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// fakeRootSocket is a root service on a socket that does whatever it is asked and keeps the
// names of the operations it was asked for.
type fakeRootSocket struct {
	lock       sync.Mutex
	operations []rootapi.Operation
}

// listenAsRoot starts a fakeRootSocket at path until the test ends.
func listenAsRoot(t *testing.T, path string) *fakeRootSocket {
	t.Helper()
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	root := &fakeRootSocket{}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			root.answer(conn)
		}
	}()
	return root
}

func (root *fakeRootSocket) answer(conn net.Conn) {
	defer conn.Close()
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return
	}
	var request rootapi.Request
	if err := json.Unmarshal(line, &request); err != nil {
		return
	}
	root.lock.Lock()
	root.operations = append(root.operations, request.Operation)
	root.lock.Unlock()
	conn.Write([]byte(`{"ok":true}` + "\n"))
}

// askedSince returns the operations asked for after the first so many.
func (root *fakeRootSocket) askedSince(soFar int) (asked []rootapi.Operation, all int) {
	root.lock.Lock()
	defer root.lock.Unlock()
	return slices.Clone(root.operations[soFar:]), len(root.operations)
}

// Rule: the panel that main starts lets the server follow its accounts. A change of an account
// writes its sites again and then locks its FTP accounts and ends its processes, and a deleted
// account first loses its FTP accounts, then its sites, then its address, which is free again.
func TestServedPanelLetsTheServerFollowTheAccounts(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	socketPath := filepath.Join(data.folder, "root.sock")
	root := listenAsRoot(t, socketPath)
	service := accounts.NewService(data.store, rootapi.Client{SocketPath: socketPath}, rootapi.ValidUsername, time.Now)
	where := places{socketPath: socketPath, setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	panel, err := newServer(ctx, data.database, data.store, service, data.settings, where)
	if err != nil {
		t.Fatal(err)
	}
	boss, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"})
	if err != nil {
		t.Fatal(err)
	}
	webadm, err := service.CreateAdmin(ctx, boss, accounts.NewAccount{Username: "webadm", Email: "webadm@example.com", Password: "the password of webadm"})
	if err != nil {
		t.Fatal(err)
	}
	const address = "203.0.113.20"
	if _, err := data.database.ExecContext(ctx, "INSERT INTO ips (address, netmask, status, reseller) VALUES (?, '255.255.255.0', 'owned', 'boss')", address); err != nil {
		t.Fatal(err)
	}
	if _, err := data.database.ExecContext(ctx, "INSERT INTO account_ips (username, address) VALUES ('webadm', ?)", address); err != nil {
		t.Fatal(err)
	}
	if err := panel.sites.Add(ctx, webadm, "webadm.example.org", nil); err != nil {
		t.Fatal(err)
	}
	_, soFar := root.askedSince(0)

	if err := service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"webadm"}); err != nil {
		t.Fatal(err)
	}
	asked, soFar := root.askedSince(soFar)
	writeSite, lock, end := slices.Index(asked, rootapi.WriteSite), slices.Index(asked, rootapi.LockFTP), slices.Index(asked, rootapi.EndAccountProcesses)
	if writeSite < 0 || writeSite > lock || lock > end {
		t.Errorf("a suspension asked the root service for %q, want the sites written again, then the FTP accounts locked, then the processes ended", asked)
	}

	if err := service.Delete(ctx, boss, accounts.LevelAdmin, []string{"webadm"}); err != nil {
		t.Fatal(err)
	}
	asked, _ = root.askedSince(soFar)
	removeFTP, removeSite, deleteUser := slices.Index(asked, rootapi.RemoveAllFTP), slices.Index(asked, rootapi.RemoveSite), slices.Index(asked, rootapi.DeleteUser)
	if removeFTP < 0 || removeFTP > removeSite || removeSite > deleteUser {
		t.Errorf("a deletion asked the root service for %q, want the FTP accounts removed, then the site, then the user", asked)
	}
	var status string
	if err := data.database.QueryRowContext(ctx, "SELECT status FROM ips WHERE address = ?", address).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "free" {
		t.Errorf("after the deletion the address is %s, want free", status)
	}
}
