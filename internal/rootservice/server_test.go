package rootservice

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

const (
	webUid         = 999
	createAlice    = `{"operation":"create_user","username":"alice1"}`
	shortTimeout   = 50 * time.Millisecond
	answerOK       = `{"ok":true}` + "\n"
	notAllowedLine = `{"ok":false,"error":"caller not allowed"}` + "\n"
)

// connect gives both ends of a fresh connection over a Unix socket in a temporary folder.
func connect(t *testing.T) (client, serverSide *net.UnixConn) {
	t.Helper()
	address := &net.UnixAddr{Name: filepath.Join(t.TempDir(), "root.sock"), Net: "unix"}
	listener, err := net.ListenUnix("unix", address)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	client, err = net.DialUnix("unix", nil, address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	serverSide, err = listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	return client, serverSide
}

// answerLine lets the caller send on a fresh connection, has the server handle it and returns what the server answered.
func answerLine(t *testing.T, server *Server, send func(client *net.UnixConn)) string {
	t.Helper()
	client, serverSide := connect(t)
	send(client)
	server.handle(serverSide)
	line, _ := bufio.NewReader(client).ReadString('\n')
	return line
}

func write(payload string) func(*net.UnixConn) {
	return func(client *net.UnixConn) { client.Write([]byte(payload)) }
}

func newTestServer(system System) (*Server, *bytes.Buffer) {
	logged := &bytes.Buffer{}
	server := NewServer(webUid, system, log.New(logged, "", 0))
	server.requestTimeout = shortTimeout
	return server, logged
}

func TestServerRunsARequestAndLogsIt(t *testing.T) {
	system := &fakeSystem{callerUid: webUid}
	server, logged := newTestServer(system)

	if line := answerLine(t, server, write(createAlice+"\n")); line != answerOK {
		t.Errorf("answered %q, want %q", line, answerOK)
	}
	if commands := system.commandsRun(); len(commands) != 1 {
		t.Errorf("ran %q, want one command", commands)
	}
	if want := `"create_user" "alice1": ok` + "\n"; logged.String() != want {
		t.Errorf("logged %q, want %q", logged.String(), want)
	}
}

func TestServerAnswersAndLogsAFailedOperation(t *testing.T) {
	system := &fakeSystem{callerUid: webUid, commandErr: errors.New("useradd: exit status 1: first line\nsecond line")}
	server, logged := newTestServer(system)

	want := `{"ok":false,"error":"useradd: exit status 1: first line\nsecond line"}` + "\n"
	if line := answerLine(t, server, write(createAlice+"\n")); line != want {
		t.Errorf("answered %q, want %q", line, want)
	}
	if want := `"create_user" "alice1": failed: "useradd: exit status 1: first line\nsecond line"` + "\n"; logged.String() != want {
		t.Errorf("logged %q, want %q", logged.String(), want)
	}
}

func TestServerTakesALineOfExactlyTheLimit(t *testing.T) {
	system := &fakeSystem{callerUid: webUid}
	server, _ := newTestServer(system)

	padding := strings.Repeat(" ", rootapi.MaxRequestBytes-len(createAlice)-1)
	if line := answerLine(t, server, write(createAlice+padding+"\n")); line != answerOK {
		t.Errorf("answered %q, want %q", line, answerOK)
	}
}

func TestServerRefusesHostileRequests(t *testing.T) {
	closeAfter := func(payload string) func(*net.UnixConn) {
		return func(client *net.UnixConn) {
			client.Write([]byte(payload))
			client.CloseWrite()
		}
	}
	tests := []struct {
		about     string
		send      func(*net.UnixConn)
		wantError string // a part of the error text
	}{
		{"two lines in one write", write(createAlice + "\n" + createAlice + "\n"), "more than one line"},
		{"a line and a half in one write", write(createAlice + "\n{"), "more than one line"},
		{"a line one byte over the limit", write(createAlice + strings.Repeat(" ", rootapi.MaxRequestBytes-len(createAlice)) + "\n"), "longer than 4096 bytes"},
		{"far more than the limit without a newline", write(strings.Repeat("a", 3*rootapi.MaxRequestBytes)), "longer than 4096 bytes"},
		{"a valid line hidden behind the limit", write(strings.Repeat(" ", rootapi.MaxRequestBytes+1) + createAlice + "\n"), "longer than 4096 bytes"},
		{"an unknown field", write(`{"operation":"create_user","username":"alice1","shell":"/bin/bash"}` + "\n"), "unknown"},
		{"a key given twice", write(`{"operation":"create_user","username":"root","username":"alice1"}` + "\n"), "duplicate"},
		{"the operation given twice", write(`{"operation":"delete_user","operation":"create_user","username":"alice1"}` + "\n"), "duplicate"},
		{"a key in other capitals", write(`{"operation":"create_user","Username":"alice1"}` + "\n"), "unknown"},
		{"the username as a number", write(`{"operation":"create_user","username":1234}` + "\n"), "not valid"},
		{"the username as a list", write(`{"operation":"create_user","username":["alice1"]}` + "\n"), "not valid"},
		{"the username as null", write(`{"operation":"create_user","username":null}` + "\n"), "a username has"},
		{"no username", write(`{"operation":"create_user"}` + "\n"), "a username has"},
		{"a username with an escaped newline", write(`{"operation":"create_user","username":"alice\n"}` + "\n"), "a username has"},
		{"an unknown operation", write(`{"operation":"lock_user","username":"alice1"}` + "\n"), "unknown operation"},
		{"no operation", write(`{"username":"alice1"}` + "\n"), "unknown operation"},
		{"something after the object", write(createAlice + ` {"operation":"delete_user"}` + "\n"), "not valid"},
		{"a list instead of an object", write(`["create_user","alice1"]` + "\n"), "not valid"},
		{"not JSON", write("create_user alice1\n"), "not valid"},
		{"bytes that are not UTF-8", write("{\"operation\":\"\xff\xfe\"}\n"), "not valid"},
		{"control characters outside a string", write("\x1b[2J\r{}\n"), "not valid"},
		{"an empty line", write("\n"), "not valid"},
		{"nothing sent, then closed", closeAfter(""), "does not end with a newline"},
		{"a request without its newline, then closed", closeAfter(createAlice), "does not end with a newline"},
		{"nothing sent, connection kept open", write(""), "not sent in time"},
		{"half a request, connection kept open", write(`{"operation":"create_user",`), "not sent in time"},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			system := &fakeSystem{callerUid: webUid}
			server, logged := newTestServer(system)

			line := answerLine(t, server, test.send)
			if !strings.HasPrefix(line, `{"ok":false,"error":"`) || !strings.HasSuffix(line, "\"}\n") {
				t.Errorf("answered %q, want a refusal", line)
			}
			if !strings.Contains(line, test.wantError) {
				t.Errorf("answered %q, want an error with %q", line, test.wantError)
			}
			if commands := system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q, want no command", commands)
			}
			if strings.Count(logged.String(), "\n") != 1 || strings.ContainsAny(logged.String(), "\r\x1b") {
				t.Errorf("logged %q, want exactly one line without control characters", logged.String())
			}
		})
	}
}

func TestServerKeepsHostileTextOnOneLogLine(t *testing.T) {
	server, logged := newTestServer(&fakeSystem{callerUid: webUid})

	answerLine(t, server, write(`{"operation":"x\n\"create_user\" \"alice1\": ok","username":"a\nb"}`+"\n"))
	if strings.Count(logged.String(), "\n") != 1 {
		t.Errorf("logged %q, want exactly one line", logged.String())
	}
}

func TestServerRefusesEveryCallerButTheWebUser(t *testing.T) {
	tests := []struct {
		about  string
		system *fakeSystem
	}{
		{"root", &fakeSystem{callerUid: 0}},
		{"another user", &fakeSystem{callerUid: webUid + 1}},
		{"a caller whose uid cannot be read", &fakeSystem{callerUid: webUid, peerUidErr: errors.New("no credentials")}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			server, logged := newTestServer(test.system)

			if line := answerLine(t, server, write(createAlice+"\n")); line != notAllowedLine {
				t.Errorf("answered %q, want %q", line, notAllowedLine)
			}
			if commands := test.system.commandsRun(); len(commands) != 0 {
				t.Errorf("ran %q, want no command", commands)
			}
			if !strings.Contains(logged.String(), "refused a caller") {
				t.Errorf("logged %q, want the refusal", logged.String())
			}
		})
	}
}

// A refused caller is answered at once: the server does not wait for a request it will not read.
func TestServerDoesNotReadFromARefusedCaller(t *testing.T) {
	server, _ := newTestServer(&fakeSystem{callerUid: 0})
	server.requestTimeout = time.Hour

	if line := answerLine(t, server, write("")); line != notAllowedLine {
		t.Errorf("answered %q, want %q", line, notAllowedLine)
	}
}

// realPeerSystem is the stand-in for everything but the caller's uid, which it reads from the kernel.
type realPeerSystem struct {
	*fakeSystem
}

func (realPeerSystem) PeerUid(conn *net.UnixConn) (uint32, error) {
	return Host{}.PeerUid(conn)
}

// serve starts a server on a socket in a temporary folder and returns a client for it.
func serve(t *testing.T, allowedUid uint32, system System) rootapi.Client {
	t.Helper()
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := Listen(socketPath, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	server := NewServer(allowedUid, system, log.New(&bytes.Buffer{}, "", 0))
	go server.Serve(listener)
	return rootapi.Client{SocketPath: socketPath}
}

func TestClientAndServerTogether(t *testing.T) {
	ownUid := uint32(os.Getuid())
	system := &fakeSystem{groupsOf: map[string][]string{"bob12": {"sudo"}}}
	client := serve(t, ownUid, realPeerSystem{system})

	if err := client.CreateUser(context.Background(), "alice1"); err != nil {
		t.Errorf("CreateUser: got error %v, want none", err)
	}
	if err := client.DeleteUser(context.Background(), "alice1"); err != nil {
		t.Errorf("DeleteUser of a missing user: got error %v, want none", err)
	}
	err := client.DeleteUser(context.Background(), "bob12")
	if err == nil || err.Error() != "that system user was not made by the panel" {
		t.Errorf("DeleteUser of a user outside the panel's group: got error %v", err)
	}
	if commands := system.commandsRun(); len(commands) != 1 {
		t.Errorf("ran %q, want only the one useradd", commands)
	}
}

func TestServerRefusesTheRealCallerWhenItIsNotTheWebUser(t *testing.T) {
	someoneElse := uint32(os.Getuid()) + 1
	system := &fakeSystem{}
	client := serve(t, someoneElse, realPeerSystem{system})

	err := client.CreateUser(context.Background(), "alice1")
	if err == nil || err.Error() != "caller not allowed" {
		t.Errorf("got error %v, want the refusal", err)
	}
	if commands := system.commandsRun(); len(commands) != 0 {
		t.Errorf("ran %q, want no command", commands)
	}
}

func TestServerRunsOneOperationAtATime(t *testing.T) {
	var running, mostAtOnce atomic.Int32
	system := &fakeSystem{callerUid: webUid}
	system.whileRunning = func() {
		mostAtOnce.Store(max(mostAtOnce.Load(), running.Add(1)))
		time.Sleep(5 * time.Millisecond)
		running.Add(-1)
	}
	client := serve(t, webUid, system)

	const callers = 8
	var waitGroup sync.WaitGroup
	for number := range callers {
		waitGroup.Go(func() {
			if err := client.CreateUser(context.Background(), fmt.Sprintf("user%d", number)); err != nil {
				t.Errorf("got error %v, want none", err)
			}
		})
	}
	waitGroup.Wait()
	if commands := system.commandsRun(); len(commands) != callers {
		t.Errorf("ran %d commands, want %d", len(commands), callers)
	}
	if mostAtOnce.Load() != 1 {
		t.Errorf("%d commands ran at the same time, want 1", mostAtOnce.Load())
	}
}
