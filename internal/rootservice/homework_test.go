package rootservice

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// The home operations against the server on a real socket. The copy is either this test program
// running the real account work as whoever runs the tests, or a stand-in made of a shell script.

const (
	shortHomeWorkLimit = 400 * time.Millisecond
	shortKillGrace     = 300 * time.Millisecond
)

// lockedLog is the server's log, read by the test while the server may still write.
type lockedLog struct {
	lock    sync.Mutex
	written bytes.Buffer
}

func (logged *lockedLog) Write(line []byte) (int, error) {
	logged.lock.Lock()
	defer logged.lock.Unlock()
	return logged.written.Write(line)
}

func (logged *lockedLog) String() string {
	logged.lock.Lock()
	defer logged.lock.Unlock()
	return logged.written.String()
}

// homeMachine is a server with the given accounts, each with a home folder that belongs to whoever
// runs the tests, listening on a socket in a temporary folder.
type homeMachine struct {
	server *Server
	system *fakeSystem
	client rootapi.Client
	logged *lockedLog
	socket string
}

func newHomeMachine(t *testing.T, usernames ...string) *homeMachine {
	t.Helper()
	if os.Getuid() == 0 || os.Getuid() < minAccountUid {
		t.Skipf("the tests run as uid %d, which the account work does not take", os.Getuid())
	}
	if len(usernames) == 0 {
		usernames = []string{alice}
	}
	system := &fakeSystem{callerUid: webUid, groupsOf: map[string][]string{}, accounts: map[string]Account{}}
	machine := &homeMachine{system: system, logged: &lockedLog{}}
	machine.server = NewServer(webUid, system, log.New(machine.logged, "", 0))
	machine.server.requestTimeout = shortTimeout
	machine.server.fileRoot = newFileRoot(t)
	machine.server.homeWorkLimit = shortHomeWorkLimit
	machine.server.killGrace = shortKillGrace
	for _, username := range usernames {
		system.groupsOf[username] = []string{username, rootapi.AccountsGroup}
		system.accounts[username] = Account{Uid: uint32(os.Getuid()), Gid: uint32(os.Getgid()), Home: homeFolders + username}
		if err := os.Mkdir(machine.home(username), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	machine.socket = filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: machine.socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go machine.server.Serve(listener)
	machine.client = rootapi.Client{SocketPath: machine.socket}
	return machine
}

func (machine *homeMachine) home(username string) string {
	return machine.server.fileRoot + homeFolders + username
}

// dial opens a connection on which the test speaks the protocol by hand.
func (machine *homeMachine) dial(t *testing.T) (net.Conn, *rootapi.Lines) {
	t.Helper()
	conn, err := net.Dial("unix", machine.socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	return conn, rootapi.NewLines(conn, conn)
}

// ask sends a request by hand and returns the first line of the answer.
func (machine *homeMachine) ask(t *testing.T, operation rootapi.Operation, fields any) (*rootapi.Lines, rootapi.Line) {
	t.Helper()
	_, lines := machine.dial(t)
	if err := lines.Write(rootapi.Request{Operation: operation, Fields: mustMarshal(t, fields)}); err != nil {
		t.Fatal(err)
	}
	return lines, readLine(t, lines)
}

func readLine(t *testing.T, lines *rootapi.Lines) rootapi.Line {
	t.Helper()
	var line rootapi.Line
	if err := lines.Read(&line); err != nil {
		t.Fatalf("read a line: %v", err)
	}
	return line
}

func mustMarshal(t *testing.T, value any) []byte {
	t.Helper()
	return requestFor(t, "", value).Fields
}

// temporaryFilesIn names the .panel-*.tmp files left in a folder.
func temporaryFilesIn(t *testing.T, folder string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(folder, ".panel-*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// standIn makes the copy a shell script. It gets the task on its input as the real copy does.
func standIn(script string) func(Account) (*HomeCopy, error) {
	return func(Account) (*HomeCopy, error) {
		return startHomeCopy(exec.Command("/bin/sh", "-c", script))
	}
}

// scriptedCopy is a stand-in that reads the task, writes these lines and then waits for its input
// to close, as the real copy does. A stand-in keeps its output open while it waits: its end would
// be an answer of its own.
func scriptedCopy(t *testing.T, lines ...string) func(Account) (*HomeCopy, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "lines")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "")), 0o644); err != nil {
		t.Fatal(err)
	}
	return standIn("read task; cat " + file + "; cat >/dev/null")
}

// startRealHomeCopy starts this test program as the real copy, but for the ids: only root can
// start a program as someone else. A copy built with the race detector would wait a second at its
// end, longer than the tests' grace.
func startRealHomeCopy() (*HomeCopy, error) {
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	process := exec.Command(program, HomeWorkArgument)
	process.Env = []string{"GORACE=atexit_sleep_ms=0"}
	process.Dir = "/"
	return startHomeCopy(process)
}

func writeFields(name string, maxBytes int64) rootapi.WriteFileFields {
	return rootapi.WriteFileFields{Username: alice, Folder: "", Name: name, MaxBytes: maxBytes, IdleSeconds: 1}
}

func TestAFileGoesUpAndComesDownWithTheRealCopy(t *testing.T) {
	machine := newHomeMachine(t)
	ctx := context.Background()
	content := bytes.Repeat([]byte("0123456789abcdef"), 3*rootapi.MaxPieceBytes/16+5)

	if err := machine.client.WriteFile(ctx, writeFields("big.bin", int64(len(content))), bytes.NewReader(content)); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	header, reader, err := machine.client.ReadFile(ctx, rootapi.ReadFileFields{Username: alice, Path: "big.bin", IdleSeconds: 1})
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	defer reader.Close()
	read, err := io.ReadAll(reader)
	if err != nil || !bytes.Equal(read, content) || header.Size != int64(len(content)) || header.Mode != "644" {
		t.Errorf("read %d bytes of size %d and mode %s, %v; want the %d bytes written, mode 644", len(read), header.Size, header.Mode, err, len(content))
	}
	listing, err := machine.client.ListFolder(ctx, rootapi.PathFields{Username: alice})
	if err != nil || len(listing.Entries) != 1 || listing.Entries[0].Name != "big.bin" || listing.Entries[0].Kind != rootapi.KindFile {
		t.Errorf("ListFolder = %+v, %v; want the one file", listing, err)
	}
	if strings.Contains(machine.logged.String(), "0123") {
		t.Errorf("logged %q, want no content", machine.logged.String())
	}
	if want := `"write_file" "alice1" "big.bin": ok` + "\n"; machine.logged.String() != want {
		t.Errorf("logged %q, want only the line of the write %q", machine.logged.String(), want)
	}
}

func TestEveryHomeOperationIsDoneWithTheRealCopy(t *testing.T) {
	machine := newHomeMachine(t)
	ctx := context.Background()
	home := machine.home(alice)
	writeFile(t, home+"/site/index.html", "<p>hello</p>\n")
	writeFile(t, home+"/domains/"+aliceDomain+"/public_html/index.html", "")
	if err := os.Mkdir(home+"/copies", 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, machine.server.fileRoot+recordFile(alice, aliceDomain), "")

	steps := []struct {
		about string
		do    func() error
	}{
		{"make_folder", func() error {
			return machine.client.MakeFolder(ctx, rootapi.EntryFields{Username: alice, Folder: "site", Name: "images"})
		}},
		{"make_file", func() error {
			return machine.client.MakeFile(ctx, rootapi.MakeFileFields{Username: alice, Folder: "site", Name: "new.html", Template: true})
		}},
		{"duplicate_file", func() error {
			return machine.client.DuplicateFile(ctx, rootapi.EntryFields{Username: alice, Folder: "site", Name: "index.html"})
		}},
		{"rename_entry", func() error {
			return machine.client.RenameEntry(ctx, rootapi.RenameFields{Username: alice, Folder: "site", Name: "new.html", NewName: "about.html"})
		}},
		{"copy_entries", outcomeStep(func() (rootapi.Outcome, error) {
			return machine.client.CopyEntries(ctx, rootapi.TransferFields{Username: alice, Folder: "site", Names: []string{"index.html", "images"}, To: "copies"})
		})},
		{"set_permission", outcomeStep(func() (rootapi.Outcome, error) {
			return machine.client.SetPermission(ctx, rootapi.PermissionFields{Username: alice, Folder: "copies", Names: []string{"index.html"}, Mode: "600"})
		})},
		{"move_entries", outcomeStep(func() (rootapi.Outcome, error) {
			return machine.client.MoveEntries(ctx, rootapi.TransferFields{Username: alice, Folder: "site", Names: []string{"about.html"}, To: "copies"})
		})},
		{"delete_entries", outcomeStep(func() (rootapi.Outcome, error) {
			return machine.client.DeleteEntries(ctx, rootapi.EntriesFields{Username: alice, Folder: "copies", Names: []string{"images"}})
		})},
		{"remove_empty_folder", func() error {
			return machine.client.RemoveEmptyFolder(ctx, rootapi.PathFields{Username: alice, Path: "site/images"})
		}},
		{"make_anonymous_folders", func() error {
			return machine.client.MakeAnonymousFolders(ctx, rootapi.AnonymousFoldersFields{Username: alice, Domain: aliceDomain, Upload: true})
		}},
	}
	for _, step := range steps {
		if err := step.do(); err != nil {
			t.Fatalf("%s: got error %v, want none", step.about, err)
		}
	}
	want := []string{
		"", "/copies", "/copies/about.html", "/copies/index.html", "/domains", "/domains/example.org",
		"/domains/example.org/public_ftp", "/domains/example.org/public_ftp/incoming", "/domains/example.org/public_html",
		"/domains/example.org/public_html/index.html", "/site", "/site/copy-of-index.html", "/site/index.html",
	}
	if got := treeOf(t, home); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("the home holds %q, want %q", got, want)
	}
	if mode := modeOf(t, home+"/copies/index.html"); mode != 0o600 {
		t.Errorf("the copy has mode %v, want 0600", mode)
	}
	if template := readFile(t, home+"/copies/about.html"); !strings.HasPrefix(template, "<!doctype html>\n") {
		t.Errorf("the new file holds %q, want the template", template)
	}
}

func outcomeStep(do func() (rootapi.Outcome, error)) func() error {
	return func() error {
		outcome, err := do()
		if err == nil && len(outcome.NotDone) > 0 {
			return fmt.Errorf("not done: %+v", outcome.NotDone)
		}
		return err
	}
}

func TestARefusalOfTheCopyIsItsCode(t *testing.T) {
	machine := newHomeMachine(t)
	err := machine.client.MakeFolder(context.Background(), rootapi.EntryFields{Username: alice, Folder: "missing", Name: "x"})
	var refused *rootapi.RefusedError
	if !errors.As(err, &refused) || refused.Reason != rootapi.CodeMissing {
		t.Errorf("got error %v, want the code missing", err)
	}
	if want := `"make_folder" "alice1" "missing/x": failed: "missing"` + "\n"; machine.logged.String() != want {
		t.Errorf("logged %q, want %q", machine.logged.String(), want)
	}
}

func TestAnInterruptedWriteLeavesNoTemporaryFile(t *testing.T) {
	piece := func(size int) rootapi.Line { return rootapi.Line{Data: bytes.Repeat([]byte("x"), size)} }
	tests := []struct {
		about    string
		maxBytes int64
		send     func(conn net.Conn, lines *rootapi.Lines)
		want     string // a part of the last answer, or "" when the test sends nothing more
	}{
		{"a line of 131073 bytes", 1 << 20, func(conn net.Conn, lines *rootapi.Lines) {
			conn.Write([]byte(`{"data":"` + strings.Repeat("A", rootapi.MaxLineBytes-11) + "\"}\n"))
		}, "longer than 131072 bytes"},
		{"a piece of 65537 bytes", 1 << 20, func(conn net.Conn, lines *rootapi.Lines) {
			lines.Write(piece(rootapi.MaxPieceBytes + 1))
		}, "more than 65536 bytes"},
		{"one byte more than the request's cap", 10, func(conn net.Conn, lines *rootapi.Lines) {
			lines.Write(piece(6))
			lines.Write(piece(5))
		}, `"error":"too_large"`},
		{"a line that is neither data nor end", 1 << 20, func(conn net.Conn, lines *rootapi.Lines) {
			lines.Write(rootapi.Answer{OK: true})
		}, "neither a piece"},
		{"data and end in one line", 1 << 20, func(conn net.Conn, lines *rootapi.Lines) {
			lines.Write(rootapi.Line{Data: []byte("x"), End: true})
		}, "neither a piece"},
		{"an empty piece", 1 << 20, func(conn net.Conn, lines *rootapi.Lines) {
			conn.Write([]byte(`{"data":""}` + "\n"))
		}, "neither a piece"},
		{"the connection closed in the middle", 1 << 20, func(conn net.Conn, lines *rootapi.Lines) {
			lines.Write(piece(100))
			conn.Close()
		}, ""},
		{"no line for the idle time", 1 << 20, func(conn net.Conn, lines *rootapi.Lines) {
			lines.Write(piece(100))
		}, `"error":"stopped"`},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newHomeMachine(t)
			writeFile(t, machine.home(alice)+"/page.html", "as it was")
			conn, lines := machine.dial(t)
			lines.Write(rootapi.Request{Operation: rootapi.WriteFile, Fields: mustMarshal(t, writeFields("page.html", test.maxBytes))})
			if first := readLine(t, lines); !first.OK {
				t.Fatalf("first answer %+v, want ok", first)
			}

			test.send(conn, lines)
			if test.want != "" {
				answer, _ := bufio.NewReader(conn).ReadString('\n')
				if !strings.Contains(answer, test.want) {
					t.Errorf("answered %q, want %q in it", answer, test.want)
				}
			}
			waitUntilRoomIsEmpty(t, machine.server)
			if left := temporaryFilesIn(t, machine.home(alice)); len(left) != 0 {
				t.Errorf("left %q, want no temporary file", left)
			}
			if content := readFile(t, machine.home(alice)+"/page.html"); content != "as it was" {
				t.Errorf("the file holds %q, want it as it was", content)
			}
		})
	}
}

// waitUntilRoomIsEmpty waits until every copy has ended: the room is given back after that.
func waitUntilRoomIsEmpty(t *testing.T, server *Server) {
	t.Helper()
	waitFor(t, "every copy to end", func() bool {
		server.room.lock.Lock()
		defer server.room.lock.Unlock()
		return server.room.total == 0
	})
}

func waitFor(t *testing.T, what string, isDone func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if isDone() {
			return
		}
	}
	t.Fatalf("waited in vain for %s", what)
}

func TestTheServerTakesNothingOnTrustFromTheCopy(t *testing.T) {
	bigPiece := fmt.Sprintf(`{"data":"%s"}`+"\n", strings.Repeat("A", (rootapi.MaxPieceBytes+3)/3*4))
	header := func(size int) string { return fmt.Sprintf(`{"ok":true,"result":{"size":%d,"mode":"644"}}`+"\n", size) }
	readFields := rootapi.ReadFileFields{Username: alice, Path: "x", MaxBytes: 1000000, IdleSeconds: 1}
	makeFolder := rootapi.EntryFields{Username: alice, Folder: "", Name: "x"}
	deleteRows := rootapi.EntriesFields{Username: alice, Folder: "", Names: []string{"a", "b"}}
	tests := []struct {
		about     string
		copy      []string
		operation rootapi.Operation
		fields    any
		want      string // the error of the last answer
	}{
		{"words that are no answer", []string{"done\n"}, rootapi.MakeFolder, makeFolder, rootapi.CodeFailed},
		{"a sentence instead of a code", []string{`{"ok":false,"error":"Permission denied"}` + "\n"}, rootapi.MakeFolder, makeFolder, rootapi.CodeFailed},
		{"a code it may not answer with", []string{`{"ok":false,"error":"busy"}` + "\n"}, rootapi.MakeFolder, makeFolder, rootapi.CodeFailed},
		{"a code", []string{`{"ok":false,"error":"exists"}` + "\n"}, rootapi.MakeFolder, makeFolder, rootapi.CodeExists},
		{"a member that is no answer's", []string{`{"ok":true,"output":["x"]}` + "\n"}, rootapi.MakeFolder, makeFolder, rootapi.CodeFailed},
		{"a result where none belongs", []string{`{"ok":true,"result":{}}` + "\n"}, rootapi.MakeFolder, makeFolder, rootapi.CodeFailed},
		{"a line of 131073 bytes", []string{`{"ok":false,"error":"` + strings.Repeat("x", rootapi.MaxLineBytes) + "\"}\n"}, rootapi.MakeFolder, makeFolder, rootapi.CodeFailed},
		{"no answer, and an end", []string{}, rootapi.MakeFolder, makeFolder, rootapi.CodeStopped},
		{"an outcome with a row not ticked", []string{`{"ok":true,"result":{"done":1,"not_done":[{"name":"c","code":"missing"}],"skipped":0}}` + "\n"}, rootapi.DeleteEntries, deleteRows, rootapi.CodeFailed},
		{"an outcome with a row twice", []string{`{"ok":true,"result":{"done":0,"not_done":[{"name":"a","code":"missing"},{"name":"a","code":"missing"}],"skipped":0}}` + "\n"}, rootapi.DeleteEntries, deleteRows, rootapi.CodeFailed},
		{"an outcome with more rows than ticked", []string{`{"ok":true,"result":{"done":3,"not_done":[],"skipped":0}}` + "\n"}, rootapi.DeleteEntries, deleteRows, rootapi.CodeFailed},
		{"an outcome with a sentence", []string{`{"ok":true,"result":{"done":1,"not_done":[{"name":"a","code":"No such file"}],"skipped":0}}` + "\n"}, rootapi.DeleteEntries, deleteRows, rootapi.CodeFailed},
		{"a delete that skipped", []string{`{"ok":true,"result":{"done":2,"not_done":[],"skipped":1}}` + "\n"}, rootapi.DeleteEntries, deleteRows, rootapi.CodeFailed},
		{"a header over the request's cap", []string{header(1000001)}, rootapi.ReadFile, readFields, rootapi.CodeFailed},
		{"a header with a mode the panel does not write", []string{`{"ok":true,"result":{"size":1,"mode":"0644"}}` + "\n"}, rootapi.ReadFile, readFields, rootapi.CodeFailed},
		{"more bytes than the header said", []string{header(3), `{"data":"YWJjZA=="}` + "\n", `{"ok":true,"end":true}` + "\n"}, rootapi.ReadFile, readFields, rootapi.CodeFailed},
		{"fewer bytes than the header said", []string{header(5), `{"data":"YWJjZA=="}` + "\n", `{"ok":true,"end":true}` + "\n"}, rootapi.ReadFile, readFields, rootapi.CodeChanged},
		{"a piece of 65537 bytes", []string{header(200000), bigPiece}, rootapi.ReadFile, readFields, rootapi.CodeFailed},
		{"data that is no base64", []string{header(3), `{"data":"!!!"}` + "\n"}, rootapi.ReadFile, readFields, rootapi.CodeFailed},
		{"no line for the idle time", []string{header(3)}, rootapi.ReadFile, readFields, rootapi.CodeStopped},
		{"an entry with a name the panel cannot show", []string{`{"ok":true}` + "\n", `{"entries":[{"name":"a\nb","kind":"file","size":1,"mode":"644","modified_unix":0}]}` + "\n"}, rootapi.ListFolder, rootapi.PathFields{Username: alice}, rootapi.CodeFailed},
		{"an entry of an unknown kind", []string{`{"ok":true}` + "\n", `{"entries":[{"name":"a","kind":"door","size":1,"mode":"644","modified_unix":0}]}` + "\n"}, rootapi.ListFolder, rootapi.PathFields{Username: alice}, rootapi.CodeFailed},
		{"a listing end that counts more than may be listed", []string{`{"ok":true}` + "\n", `{"ok":true,"end":true,"result":{"more":true,"unshown":10001}}` + "\n"}, rootapi.ListFolder, rootapi.PathFields{Username: alice}, rootapi.CodeFailed},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newHomeMachine(t)
			machine.system.startHome = scriptedCopy(t, test.copy...)
			lines, line := machine.ask(t, test.operation, test.fields)
			isConversation := test.operation == rootapi.ReadFile || test.operation == rootapi.ListFolder
			for isConversation && (!line.IsAnswer() || (line.OK && !line.End)) {
				line = readLine(t, lines)
			}
			if line.OK || line.Error != test.want {
				t.Errorf("answered %+v, want the error %q", line, test.want)
			}
		})
	}
}

func TestACopyThatAnswersNeverIsStoppedAndKilledOnlyWhenItStays(t *testing.T) {
	tests := []struct {
		about      string
		script     string
		wantKilled bool
	}{
		{"a copy that ends when its input closes", "read task; cat >/dev/null", false},
		{"a copy that stays", "read task; exec sleep 30", true},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newHomeMachine(t)
			machine.system.startHome = standIn(test.script)
			started := time.Now()

			err := machine.client.MakeFolder(context.Background(), rootapi.EntryFields{Username: alice, Name: "x"})
			var refused *rootapi.RefusedError
			if !errors.As(err, &refused) || refused.Reason != rootapi.CodeStopped {
				t.Errorf("got error %v, want %q", err, rootapi.CodeStopped)
			}
			took := time.Since(started)
			if took < shortHomeWorkLimit {
				t.Errorf("answered after %s, want it after the limit of %s", took, shortHomeWorkLimit)
			}
			if test.wantKilled && took < shortHomeWorkLimit+shortKillGrace {
				t.Errorf("answered after %s, want it after the limit and the grace", took)
			}
			if wasKilled := strings.Contains(machine.logged.String(), "was killed"); wasKilled != test.wantKilled {
				t.Errorf("logged %q; want the copy killed: %v", machine.logged.String(), test.wantKilled)
			}
		})
	}
}

// heldWriteIdleSeconds is long enough for the test to fill the room before the first place is free.
const heldWriteIdleSeconds = 3

// holdWrite opens a write_file whose stand-in is ready and then waits, and sends nothing more.
func holdWrite(t *testing.T, machine *homeMachine, username string) rootapi.Line {
	t.Helper()
	fields := writeFields("held", 100)
	fields.Username = username
	fields.IdleSeconds = heldWriteIdleSeconds
	_, first := machine.ask(t, rootapi.WriteFile, fields)
	return first
}

func TestTheRoomHoldsFourOperationsOfAnAccountAndThirtyTwoOfTheServer(t *testing.T) {
	var usernames []string
	for number := range 9 {
		usernames = append(usernames, fmt.Sprintf("user%d", number+1))
	}
	machine := newHomeMachine(t, usernames...)
	machine.system.startHome = scriptedCopy(t, `{"ok":true}`+"\n")

	for range 4 {
		if first := holdWrite(t, machine, "user1"); !first.OK {
			t.Fatalf("a write of user1 within the room: answered %+v", first)
		}
	}
	if first := holdWrite(t, machine, "user1"); first.OK || first.Error != rootapi.CodeBusy {
		t.Errorf("the fifth write of one account: answered %+v, want busy", first)
	}
	for _, username := range usernames[1:8] {
		for range 4 {
			if first := holdWrite(t, machine, username); !first.OK {
				t.Fatalf("a write of %s within the room: answered %+v", username, first)
			}
		}
	}
	started := time.Now()
	if first := holdWrite(t, machine, "user9"); first.OK || first.Error != rootapi.CodeBusy {
		t.Errorf("the thirty-third write of the server: answered %+v, want busy", first)
	}
	if !strings.Contains(machine.logged.String(), `"write_file" "user9" "held": refused: "busy"`) {
		t.Errorf("logged %q, want the refused account named", machine.logged.String())
	}

	// The writes that stand still give their places back after the idle time and the grace.
	waitFor(t, "a place for user9", func() bool { return holdWrite(t, machine, "user9").OK })
	if waited := time.Since(started); waited > heldWriteIdleSeconds*time.Second+shortKillGrace+2*time.Second {
		t.Errorf("user9 got a place after %s, want it soon after the idle time of %ds", waited, heldWriteIdleSeconds)
	}
}

func TestAHomeOperationRunsWhileAnotherOperationHoldsTheLock(t *testing.T) {
	machine := newHomeMachine(t)
	content, writeContent := io.Pipe()
	written := make(chan error, 1)
	go func() {
		written <- machine.client.WriteFile(context.Background(), writeFields("page.html", 100), content)
	}()
	waitFor(t, "the write to start", func() bool {
		machine.server.room.lock.Lock()
		defer machine.server.room.lock.Unlock()
		return machine.server.room.total == 1
	})
	holding, release := make(chan bool), make(chan bool)
	machine.system.whileRunning = func() {
		holding <- true
		<-release
	}
	created := make(chan error, 1)
	go func() { created <- machine.client.CreateUser(context.Background(), "carol1") }()
	<-holding

	writeContent.Write([]byte("written while the lock is held"))
	writeContent.Close()
	if err := <-written; err != nil {
		t.Errorf("WriteFile: got error %v, want none", err)
	}
	close(release)
	if err := <-created; err != nil {
		t.Errorf("CreateUser: got error %v, want none", err)
	}
	if content := readFile(t, machine.home(alice)+"/page.html"); content != "written while the lock is held" {
		t.Errorf("the file holds %q", content)
	}
}

func TestDeleteUserWaitsForNoHomeOperation(t *testing.T) {
	machine := newHomeMachine(t)
	machine.server.homeWorkLimit = 10 * time.Second
	machine.system.startHome = standIn("read task; cat >/dev/null")
	go machine.client.MakeFolder(context.Background(), rootapi.EntryFields{Username: alice, Name: "x"})
	waitFor(t, "the home operation to start", func() bool {
		machine.server.room.lock.Lock()
		defer machine.server.room.lock.Unlock()
		return machine.server.room.total == 1
	})

	started := time.Now()
	if err := machine.client.DeleteUser(context.Background(), alice); err != nil {
		t.Errorf("DeleteUser: got error %v, want none", err)
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("DeleteUser took %s, want it at once", took)
	}
}

func TestTheCopyGetsTheCheckedTaskAndTheAccountsHome(t *testing.T) {
	machine := newHomeMachine(t)
	taskFile := filepath.Join(t.TempDir(), "task")
	machine.system.startHome = standIn("read task; printf '%s' \"$task\" > " + taskFile + `; echo '{"ok":true}'; cat >/dev/null`)

	if err := machine.client.MakeFolder(context.Background(), rootapi.EntryFields{Username: alice, Folder: "a b", Name: "-x"}); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf(`{"uid":%d,"home":%q,"operation":"make_folder","fields":{"username":"alice1","folder":"a b","name":"-x"}}`, os.Getuid(), machine.home(alice))
	if task := readFile(t, taskFile); task != want {
		t.Errorf("the copy got %s, want %s", task, want)
	}
}

// acceptedHomeFields are fields of each home operation the root service's checks take. The test
// below breaks them one member at a time.
var acceptedHomeFields = map[rootapi.Operation]fields{
	rootapi.ListFolder:           {"username": alice, "path": "site"},
	rootapi.ReadFile:             {"username": alice, "path": "site/index.html", "max_bytes": 0, "idle_seconds": 60},
	rootapi.WriteFile:            {"username": alice, "folder": "site", "name": "new.html", "max_bytes": 2147483647, "idle_seconds": 1},
	rootapi.MakeFolder:           {"username": alice, "folder": "site", "name": "images"},
	rootapi.MakeFile:             {"username": alice, "folder": "site", "name": "new.html", "template": true},
	rootapi.RenameEntry:          {"username": alice, "folder": "site", "name": "index.html", "new_name": "home.html", "overwrite": false},
	rootapi.DuplicateFile:        {"username": alice, "folder": "site", "name": "index.html"},
	rootapi.CopyEntries:          {"username": alice, "folder": "site", "names": []string{"index.html"}, "to": "site2"},
	rootapi.MoveEntries:          {"username": alice, "folder": "site", "names": []string{"index.html"}, "to": "sites/site"},
	rootapi.DeleteEntries:        {"username": alice, "folder": "site", "names": []string{"index.html", "images"}},
	rootapi.SetPermission:        {"username": alice, "folder": "site", "names": []string{"index.html"}, "mode": "600"},
	rootapi.RemoveEmptyFolder:    {"username": alice, "path": "site/images"},
	rootapi.MakeAnonymousFolders: {"username": alice, "domain": aliceDomain, "upload": true},
	rootapi.ReadBackupManifest:   {"username": alice, "file": "backup-Dec-12-2026-1.tar.gz"},
}

func TestHomeOperationsRefuseFieldsThatBreakARule(t *testing.T) {
	if len(acceptedHomeFields) != len(homeChecks) {
		t.Fatalf("%d operations have accepted fields here, want all %d home operations", len(acceptedHomeFields), len(homeChecks))
	}
	list := func(length int, name func(number int) string) []string {
		names := make([]string, length)
		for index := range names {
			names[index] = name(index)
		}
		return names
	}
	type refusal struct {
		operation rootapi.Operation
		member    string
		value     any
	}
	var tests []refusal
	for operation, accepted := range acceptedHomeFields {
		for _, username := range []any{"", "Alice1", "root", "alice1/..", "carol1", 7} {
			tests = append(tests, refusal{operation, "username", username})
		}
		for _, member := range []string{"path", "folder", "to"} {
			if _, has := accepted[member]; !has {
				continue
			}
			for _, path := range []any{"/site", "../bob12", "site/../..", "site//x", "site/", ".", "a\nb", strings.Repeat("a/", 32) + "a", strings.Repeat("a", 2049)} {
				tests = append(tests, refusal{operation, member, path})
			}
		}
		for _, member := range []string{"name", "new_name"} {
			if _, has := accepted[member]; !has {
				continue
			}
			for _, name := range []any{"", ".", "..", "a/b", "a\x00b", "a\nb", "a\u0085b", strings.Repeat("n", 256)} {
				tests = append(tests, refusal{operation, member, name})
			}
		}
		if _, has := accepted["names"]; has {
			for _, names := range []any{[]string{}, []string{"a", "a"}, []string{"a/b"}, []string{".."}, list(101, func(number int) string { return fmt.Sprint(number) }), "index.html"} {
				tests = append(tests, refusal{operation, "names", names})
			}
		}
		if _, has := accepted["idle_seconds"]; has {
			for _, seconds := range []any{0, 61, -1, "1"} {
				tests = append(tests, refusal{operation, "idle_seconds", seconds})
			}
		}
		tests = append(tests, refusal{operation, "shell", "/bin/bash"})
	}
	tests = append(tests, []refusal{
		{rootapi.ReadFile, "max_bytes", -1},
		{rootapi.ReadFile, "max_bytes", 2147483648},
		{rootapi.WriteFile, "max_bytes", 0},
		{rootapi.WriteFile, "max_bytes", 2147483648},
		{rootapi.DuplicateFile, "name", strings.Repeat("n", 248)},
		{rootapi.CopyEntries, "to", "site/index.html"},
		{rootapi.CopyEntries, "to", "site/index.html/deeper"},
		{rootapi.MoveEntries, "to", "site/index.html"},
		{rootapi.SetPermission, "mode", "0644"},
		{rootapi.SetPermission, "mode", "4755"},
		{rootapi.SetPermission, "mode", "888"},
		{rootapi.RemoveEmptyFolder, "path", ""},
		{rootapi.MakeAnonymousFolders, "domain", bobDomain},
		{rootapi.MakeAnonymousFolders, "domain", "example.net"},
		{rootapi.MakeAnonymousFolders, "domain", "../example.org"},
		{rootapi.MakeAnonymousFolders, "upload", "yes"},
		{rootapi.ReadBackupManifest, "file", ""},
		{rootapi.ReadBackupManifest, "file", "notes.txt"},
		{rootapi.ReadBackupManifest, "file", "../backup-Dec-12-2026-1.tar.gz"},
		{rootapi.ReadBackupManifest, "file", "backup-Dec-12-2026-1.tar.gz/x"},
	}...)

	for _, test := range tests {
		about := string(test.operation) + " with " + test.member + " " + strings.ReplaceAll(cutAfter(fmt.Sprint(test.value), 40), "/", "|")
		t.Run(about, func(t *testing.T) {
			machine := newHomeMachine(t, alice, bob)
			writeFile(t, machine.server.fileRoot+recordFile(alice, aliceDomain), "")
			writeFile(t, machine.server.fileRoot+recordFile(bob, bobDomain), "")
			machine.system.startHome = func(Account) (*HomeCopy, error) {
				t.Error("a copy was started")
				return nil, errors.New("no copy in this test")
			}
			broken := maps.Clone(acceptedHomeFields[test.operation])
			broken[test.member] = test.value

			if _, line := machine.ask(t, test.operation, broken); line.OK {
				t.Errorf("answered %+v, want a refusal", line)
			}
		})
	}
}

// Every accepted request is let through to the copy, so the refusals above are the rules'.
func TestHomeOperationsStartTheCopyForTheirAcceptedFields(t *testing.T) {
	for operation, accepted := range acceptedHomeFields {
		t.Run(string(operation), func(t *testing.T) {
			machine := newHomeMachine(t)
			writeFile(t, machine.server.fileRoot+recordFile(alice, aliceDomain), "")
			machine.system.startHome = scriptedCopy(t, `{"ok":false,"error":"missing"}`+"\n")
			if _, line := machine.ask(t, operation, accepted); line.Error != rootapi.CodeMissing {
				t.Errorf("answered %+v, want the stand-in's code", line)
			}
		})
	}
}

func TestHomeOperationsRefuseAnAccountWhoseHomeIsNotItsOwn(t *testing.T) {
	systems := map[string]func(machine *homeMachine){
		"a home folder of another uid": func(machine *homeMachine) {
			account := machine.system.accounts[alice]
			account.Uid++
			machine.system.accounts[alice] = account
		},
		"a home folder that is a link": func(machine *homeMachine) {
			home := machine.home(alice)
			os.Rename(home, home+"-elsewhere")
			os.Symlink(home+"-elsewhere", home)
		},
		"no home folder": func(machine *homeMachine) {
			os.Remove(machine.home(alice))
		},
		"a user outside the panel's group": func(machine *homeMachine) {
			machine.system.groupsOf[alice] = []string{alice}
		},
	}
	for about, breakIt := range systems {
		t.Run(about, func(t *testing.T) {
			machine := newHomeMachine(t)
			breakIt(machine)
			machine.system.startHome = func(Account) (*HomeCopy, error) {
				t.Error("a copy was started")
				return nil, errors.New("no copy in this test")
			}
			if _, line := machine.ask(t, rootapi.ListFolder, acceptedHomeFields[rootapi.ListFolder]); line.OK {
				t.Errorf("answered %+v, want a refusal", line)
			}
		})
	}
}

// The root service counts the bytes of a write itself: a copy that does not count cannot be made
// to take more than the request's cap.
func TestTheServerCountsTheBytesOfAWriteItself(t *testing.T) {
	machine := newHomeMachine(t)
	machine.system.startHome = scriptedCopy(t, `{"ok":true}`+"\n")
	lines, first := machine.ask(t, rootapi.WriteFile, writeFields("page.html", 10))
	if !first.OK {
		t.Fatalf("first answer %+v, want ok", first)
	}
	lines.Write(rootapi.Line{Data: []byte("0123456789")})
	lines.Write(rootapi.Line{Data: []byte("!")})
	if last := readLine(t, lines); last.OK || last.Error != rootapi.CodeTooLarge {
		t.Errorf("answered %+v, want %q", last, rootapi.CodeTooLarge)
	}
}
