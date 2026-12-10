package rootapi

import (
	"bufio"
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
)

// startRootService listens on a socket in a temporary folder and gives every caller the same answer line.
// The lines it received come out of the returned channel.
func startRootService(t *testing.T, answerLine string) (socketPath string, received chan string) {
	t.Helper()
	socketPath = filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	received = make(chan string, 1)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadString('\n')
			received <- line
			conn.Write([]byte(answerLine))
			conn.Close()
		}
	}()
	return socketPath, received
}

func TestClientSendsOneRequestLine(t *testing.T) {
	tests := []struct {
		call     func(Client) error
		wantLine string
	}{
		{
			func(client Client) error { return client.CreateUser(context.Background(), "alice1") },
			`{"operation":"create_user","username":"alice1"}` + "\n",
		},
		{
			func(client Client) error { return client.DeleteUser(context.Background(), "alice1") },
			`{"operation":"delete_user","username":"alice1"}` + "\n",
		},
	}
	for _, test := range tests {
		socketPath, received := startRootService(t, `{"ok":true}`+"\n")
		if err := test.call(Client{SocketPath: socketPath}); err != nil {
			t.Errorf("got error %v, want none", err)
		}
		if line := <-received; line != test.wantLine {
			t.Errorf("sent %q, want %q", line, test.wantLine)
		}
	}
}

func TestClientReturnsTheRootServicesErrorText(t *testing.T) {
	socketPath, _ := startRootService(t, `{"ok":false,"error":"the system already has a user of that name"}`+"\n")
	err := Client{SocketPath: socketPath}.CreateUser(context.Background(), "alice1")
	if err == nil || err.Error() != "the system already has a user of that name" {
		t.Errorf("got error %v, want the root service's text", err)
	}
	if !isRefusal(err) {
		t.Errorf("error %#v is not marked as a refusal by the root service", err)
	}
}

// isRefusal looks for a refusal the way a package that does not import rootapi does.
func isRefusal(err error) bool {
	var refused interface{ RootServiceRefused() bool }
	return errors.As(err, &refused) && refused.RootServiceRefused()
}

// Only an answer of the root service is a refusal: the account service shows a refusal next to the
// username field, and an unreachable root service is not something to fix in a form.
func TestClientErrorsThatAreNotRefusals(t *testing.T) {
	notJSON, _ := startRootService(t, "")
	answering, _ := startRootService(t, `{"ok":true}`+"\n")
	tests := []struct {
		name     string
		client   Client
		username string
	}{
		{"no root service", Client{SocketPath: filepath.Join(t.TempDir(), "missing.sock")}, "alice1"},
		{"an answer that is not JSON", Client{SocketPath: notJSON}, "alice1"},
		{"a name the client itself turns down", Client{SocketPath: answering}, "root"},
	}
	for _, test := range tests {
		err := test.client.CreateUser(context.Background(), test.username)
		if err == nil {
			t.Errorf("%s: no error", test.name)
		}
		if isRefusal(err) {
			t.Errorf("%s: error %v is marked as a refusal by the root service", test.name, err)
		}
	}
}

// A root service that refuses the caller does not read the request before it answers and closes.
func TestClientReturnsARefusalSentWithoutReadingTheRequest(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		conn.Write([]byte(`{"ok":false,"error":"caller not allowed"}` + "\n"))
		conn.Close()
	}()

	err = Client{SocketPath: socketPath}.CreateUser(context.Background(), "alice1")
	if err == nil || err.Error() != "caller not allowed" {
		t.Errorf("got error %v, want the root service's text", err)
	}
}

func TestClientChecksTheNameBeforeConnecting(t *testing.T) {
	socketPath, received := startRootService(t, `{"ok":true}`+"\n")
	client := Client{SocketPath: socketPath}
	for _, name := range []string{"root", "Alice", "abc", "alice1\n"} {
		if err := client.CreateUser(context.Background(), name); err == nil {
			t.Errorf("CreateUser(%q) = nil, want an error", name)
		}
		if err := client.DeleteUser(context.Background(), name); err == nil {
			t.Errorf("DeleteUser(%q) = nil, want an error", name)
		}
	}
	if len(received) != 0 {
		t.Errorf("the root service got a request for an invalid name: %q", <-received)
	}
}

func TestClientFailsWithoutARootService(t *testing.T) {
	client := Client{SocketPath: filepath.Join(t.TempDir(), "missing.sock")}
	if err := client.CreateUser(context.Background(), "alice1"); err == nil {
		t.Error("got no error, want one")
	}
}

func TestClientFailsOnAnAnswerThatIsNotJSON(t *testing.T) {
	socketPath, _ := startRootService(t, "")
	if err := (Client{SocketPath: socketPath}).CreateUser(context.Background(), "alice1"); err == nil {
		t.Error("got no error, want one")
	}
}

func TestClientStopsWhenTheContextEnds(t *testing.T) {
	// This root service accepts the connection and then never answers.
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	failed := make(chan error)
	go func() { failed <- Client{SocketPath: socketPath}.CreateUser(ctx, "alice1") }()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want %v", err, context.Canceled)
	}
}
