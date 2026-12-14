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
// writes its sites again, then locks its FTP accounts, then its database users, then its own
// mailbox, then writes its domains' mail as suspended, then removes its crontab, then writes its
// SSH access, then locks its system user, and directly after that ends its processes; a deleted account first loses its crontab, then its FTP accounts, then its
// mail, then its sites, then its address, which is free again, and then its databases, directly
// before its system user.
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
	if _, err := data.database.ExecContext(ctx, "INSERT INTO databases (name, username, not_finished) VALUES ('webadm_shop', 'webadm', 0)"); err != nil {
		t.Fatal(err)
	}
	_, soFar := root.askedSince(0)

	if err := service.Suspend(ctx, boss, accounts.LevelAdmin, []string{"webadm"}); err != nil {
		t.Fatal(err)
	}
	asked, soFar := root.askedSince(soFar)
	writeSite, lock, end := slices.Index(asked, rootapi.WriteSite), slices.Index(asked, rootapi.LockFTP), slices.Index(asked, rootapi.EndAccountProcesses)
	lockDatabaseUsers, lockMailbox, writeMail := slices.Index(asked, rootapi.LockDatabaseUsers), slices.Index(asked, rootapi.LockMainMailbox), slices.Index(asked, rootapi.WriteMailDomain)
	removeCrontab := slices.Index(asked, rootapi.RemoveCrontab)
	writeSSHAccess, lockSystemUser := slices.Index(asked, rootapi.WriteAccountSSH), end-1
	if len(asked) == 0 || asked[0] != rootapi.LockSystemUser || !isInOrder(writeSite, lock, lockDatabaseUsers, lockMailbox, writeMail, removeCrontab, writeSSHAccess, lockSystemUser, end) || asked[lockSystemUser] != rootapi.LockSystemUser {
		t.Errorf("a suspension asked the root service for %q, want the system user locked before the mark, then the sites written again, "+
			"then the FTP accounts locked, then the database users, then the mailbox, then the mail written, then the crontab removed, "+
			"then the SSH access written, then the system user locked, directly before the processes are ended", asked)
	}

	if err := service.Delete(ctx, boss, accounts.LevelAdmin, []string{"webadm"}); err != nil {
		t.Fatal(err)
	}
	asked, _ = root.askedSince(soFar)
	removeFTP, removeSite, deleteUser := slices.Index(asked, rootapi.RemoveAllFTP), slices.Index(asked, rootapi.RemoveSite), slices.Index(asked, rootapi.DeleteUser)
	removeDatabase, removeMail := slices.Index(asked, rootapi.RemoveDatabase), slices.Index(asked, rootapi.RemoveMailDomain)
	removeCrontab = slices.Index(asked, rootapi.RemoveCrontab)
	if !isInOrder(removeCrontab, removeFTP, removeMail, removeSite, removeDatabase) || removeDatabase != deleteUser-1 {
		t.Errorf("a deletion asked the root service for %q, want the crontab removed, then the FTP accounts, then the mail, then the site, "+
			"then the database, directly before the user", asked)
	}
	var databasesLeft int
	if err := data.database.QueryRowContext(ctx, "SELECT COUNT(*) FROM databases").Scan(&databasesLeft); err != nil {
		t.Fatal(err)
	}
	if databasesLeft != 0 {
		t.Errorf("after the deletion %d database rows are left, want none", databasesLeft)
	}
	var status string
	if err := data.database.QueryRowContext(ctx, "SELECT status FROM ips WHERE address = ?", address).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "free" {
		t.Errorf("after the deletion the address is %s, want free", status)
	}
}

// isInOrder says whether every position was found and each lies before the next.
func isInOrder(positions ...int) bool {
	return !slices.Contains(positions, -1) && slices.IsSorted(positions)
}

// Rule 12 of milestone 6: the panel that main starts asks the database server whether an account
// can go before the first step of its delete.
func TestServedPanelChecksTheDatabaseServerBeforeADelete(t *testing.T) {
	ctx := context.Background()
	data := openTestData(t, t.TempDir())
	socketPath := filepath.Join(data.folder, "root.sock")
	root := listenAsRoot(t, socketPath)
	service := accounts.NewService(data.store, rootapi.Client{SocketPath: socketPath}, rootapi.ValidUsername, time.Now)
	where := places{socketPath: socketPath, setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	if _, err := newServer(ctx, data.database, data.store, service, data.settings, where); err != nil {
		t.Fatal(err)
	}
	boss, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateAdmin(ctx, boss, accounts.NewAccount{Username: "webadm", Email: "webadm@example.com", Password: "the password of webadm"}); err != nil {
		t.Fatal(err)
	}
	_, soFar := root.askedSince(0)

	if err := service.Delete(ctx, boss, accounts.LevelAdmin, []string{"webadm"}); err != nil {
		t.Fatal(err)
	}

	asked, _ := root.askedSince(soFar)
	check, deleteUser := slices.Index(asked, rootapi.CheckDatabaseLeftovers), slices.Index(asked, rootapi.DeleteUser)
	if check < 0 || check > deleteUser {
		t.Errorf("a deletion asked the root service for %q, want the database server checked before the user is deleted", asked)
	}
}

// The start of the served panel brings the database server in step: an account that is kept out
// and has a database row gets its database users locked.
func TestServedPanelBringsTheDatabaseServerInStepAtStart(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	data := openTestData(t, t.TempDir())
	socketPath := filepath.Join(data.folder, "root.sock")
	root := listenAsRoot(t, socketPath)
	service := accounts.NewService(data.store, rootapi.Client{SocketPath: socketPath}, rootapi.ValidUsername, time.Now)
	boss, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateAdmin(ctx, boss, accounts.NewAccount{Username: "second", Email: "second@example.com", Password: "the password of second"}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"UPDATE accounts SET suspended = 1 WHERE username = 'second'",
		"INSERT INTO databases (name, username, not_finished) VALUES ('second_shop', 'second', 0)",
	} {
		if _, err := data.database.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	where := places{listenAddress: "127.0.0.1:0", socketPath: socketPath, setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	served := make(chan error, 1)
	// serve returns only when its listener fails, so the goroutine ends with the test binary.
	go func() { served <- serve(ctx, data.database, data.store, service, data.settings, where) }()

	deadline := time.After(10 * time.Second)
	for {
		if asked, _ := root.askedSince(0); slices.Contains(asked, rootapi.LockDatabaseUsers) {
			return
		}
		select {
		case err := <-served:
			t.Fatalf("serve returned %v before it locked the database users", err)
		case <-deadline:
			t.Fatal("serve did not ask the root service to lock the database users of a kept-out account")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// The start of the served panel keeps the server's certificates before anything else, and brings
// the mail server in step after the database server: with a hostname set the configuration files
// are written, then the mail of every finished domain, then the own mailbox of every account is
// locked or opened.
func TestServedPanelBringsTheMailServerInStepAtStart(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	data := openTestData(t, t.TempDir())
	socketPath := filepath.Join(data.folder, "root.sock")
	root := listenAsRoot(t, socketPath)
	service := accounts.NewService(data.store, rootapi.Client{SocketPath: socketPath}, rootapi.ValidUsername, time.Now)
	if _, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"}); err != nil {
		t.Fatal(err)
	}
	if err := data.settings.SetHostname(ctx, "panel.example.com"); err != nil {
		t.Fatal(err)
	}
	where := places{listenAddress: "127.0.0.1:0", socketPath: socketPath, setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	served := make(chan error, 1)
	// serve returns only when its listener fails, so the goroutine ends with the test binary.
	go func() { served <- serve(ctx, data.database, data.store, service, data.settings, where) }()

	deadline := time.After(10 * time.Second)
	for {
		if asked, _ := root.askedSince(0); slices.Contains(asked, rootapi.LockMainMailbox) {
			writeServer, lockMailbox := slices.Index(asked, rootapi.WriteMailServer), slices.Index(asked, rootapi.LockMainMailbox)
			certificates, defaultSites := slices.Index(asked, rootapi.KeepServerCertificate), slices.Index(asked, rootapi.WriteDefaultSites)
			if !isInOrder(certificates, defaultSites, writeServer, lockMailbox) {
				t.Errorf("the start asked the root service for %q, want the certificates first, then the web server, then the mail server configuration, then the mailboxes", asked)
			}
			return
		}
		select {
		case err := <-served:
			t.Fatalf("serve returned %v before it brought the mail server in step", err)
		case <-deadline:
			t.Fatal("serve did not ask the root service to lock or open the own mailbox of an account")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Rule: the start of the served panel brings the cron jobs in step, after the mail server: the
// crontab of an account that is kept out is removed, and that of one with jobs is written.
func TestServedPanelBringsTheCronJobsInStepAtStart(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	data := openTestData(t, t.TempDir())
	socketPath := filepath.Join(data.folder, "root.sock")
	root := listenAsRoot(t, socketPath)
	service := accounts.NewService(data.store, rootapi.Client{SocketPath: socketPath}, rootapi.ValidUsername, time.Now)
	boss, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateAdmin(ctx, boss, accounts.NewAccount{Username: "second", Email: "second@example.com", Password: "the password of second"}); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"UPDATE accounts SET suspended = 1 WHERE username = 'second'",
		"INSERT INTO cron_jobs (username, minute, hour, day, month, weekday, command, added) VALUES ('boss', '0', '4', '*', '*', '*', 'date', 0)",
	} {
		if _, err := data.database.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	where := places{listenAddress: "127.0.0.1:0", socketPath: socketPath, setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	served := make(chan error, 1)
	// serve returns only when its listener fails, so the goroutine ends with the test binary.
	go func() { served <- serve(ctx, data.database, data.store, service, data.settings, where) }()

	deadline := time.After(10 * time.Second)
	for {
		if asked, _ := root.askedSince(0); slices.Contains(asked, rootapi.WriteCrontab) {
			lockMailbox, removeCrontab, writeCrontab := slices.Index(asked, rootapi.LockMainMailbox), slices.Index(asked, rootapi.RemoveCrontab), slices.Index(asked, rootapi.WriteCrontab)
			if !isInOrder(lockMailbox, removeCrontab, writeCrontab) {
				t.Errorf("the start asked the root service for %q, want the mail server first, then the kept-out crontab removed, then the other written", asked)
			}
			return
		}
		select {
		case err := <-served:
			t.Fatalf("serve returned %v before it wrote the crontabs", err)
		case <-deadline:
			t.Fatal("serve did not ask the root service to write the crontab of an account with jobs")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Rule: when panel-web starts it sends the firewall once.
func TestServedPanelBringsTheFirewallInStepAtStart(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	data := openTestData(t, t.TempDir())
	socketPath := filepath.Join(data.folder, "root.sock")
	root := listenAsRoot(t, socketPath)
	service := accounts.NewService(data.store, rootapi.Client{SocketPath: socketPath}, rootapi.ValidUsername, time.Now)
	where := places{listenAddress: "127.0.0.1:0", socketPath: socketPath, setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	served := make(chan error, 1)
	// serve returns only when its listener fails, so the goroutine ends with the test binary.
	go func() { served <- serve(ctx, data.database, data.store, service, data.settings, where) }()

	deadline := time.After(10 * time.Second)
	for {
		if asked, _ := root.askedSince(0); slices.Contains(asked, rootapi.WriteFirewall) {
			return
		}
		select {
		case err := <-served:
			t.Fatalf("serve returned %v before it wrote the firewall", err)
		case <-deadline:
			t.Fatal("serve did not ask the root service to write the firewall")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Rule: the start of the served panel brings SSH in step, after the firewall: the SSH server's
// file, root's key file, and then each account's SSH access and the lock of its system user.
func TestServedPanelBringsSSHInStepAtStart(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	data := openTestData(t, t.TempDir())
	socketPath := filepath.Join(data.folder, "root.sock")
	root := listenAsRoot(t, socketPath)
	service := accounts.NewService(data.store, rootapi.Client{SocketPath: socketPath}, rootapi.ValidUsername, time.Now)
	if _, err := service.CreateFirstAdmin(ctx, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "the password of boss"}); err != nil {
		t.Fatal(err)
	}
	where := places{listenAddress: "127.0.0.1:0", socketPath: socketPath, setupCodePath: filepath.Join(data.folder, "setup-code"), tlsFolder: filepath.Join(data.folder, "tls")}
	served := make(chan error, 1)
	// serve returns only when its listener fails, so the goroutine ends with the test binary.
	go func() { served <- serve(ctx, data.database, data.store, service, data.settings, where) }()

	deadline := time.After(10 * time.Second)
	for {
		if asked, _ := root.askedSince(0); slices.Contains(asked, rootapi.LockSystemUser) {
			writeFirewall, writeServer, writeRootKeys := slices.Index(asked, rootapi.WriteFirewall), slices.Index(asked, rootapi.WriteSSHServer), slices.Index(asked, rootapi.WriteRootKeys)
			writeAccess, lockUser := slices.Index(asked, rootapi.WriteAccountSSH), slices.Index(asked, rootapi.LockSystemUser)
			if !isInOrder(writeFirewall, writeServer, writeRootKeys, writeAccess, lockUser) {
				t.Errorf("the start asked the root service for %q, want the firewall, then the SSH server's file, then root's keys, "+
					"then the account's SSH access, then the lock of its system user", asked)
			}
			return
		}
		select {
		case err := <-served:
			t.Fatalf("serve returned %v before it brought SSH in step", err)
		case <-deadline:
			t.Fatal("serve did not ask the root service to lock or unlock the system user of an account")
		case <-time.After(20 * time.Millisecond):
		}
	}
}
