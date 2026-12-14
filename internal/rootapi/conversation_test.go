package rootapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestLinesTakeALineOfExactlyTheCapAndNoMore(t *testing.T) {
	fits := `{"data":"` + strings.Repeat("A", MaxLineBytes-12) + "\"}\n"
	var line Line
	if err := NewLines(strings.NewReader(fits), nil).Read(&line); err != nil || len(line.Data) == 0 {
		t.Errorf("a line of %d bytes: got error %v, want it read", len(fits), err)
	}
	tooLong := `{"data":"` + strings.Repeat("A", MaxLineBytes-11) + "\"}\n"
	if err := NewLines(strings.NewReader(tooLong), nil).Read(&line); !errors.Is(err, errLineTooLong) {
		t.Errorf("a line of %d bytes: got error %v, want it refused", len(tooLong), err)
	}
	var written bytes.Buffer
	if err := NewLines(nil, &written).Write(Line{Data: make([]byte, MaxLineBytes)}); !errors.Is(err, errLineTooLong) || written.Len() != 0 {
		t.Errorf("writing a line over the cap: got error %v and %d bytes written", err, written.Len())
	}
	if err := NewLines(nil, &written).Write(Line{Data: make([]byte, MaxPieceBytes)}); err != nil {
		t.Errorf("writing the largest piece: got error %v", err)
	}
}

func TestLinesAreReadStrictly(t *testing.T) {
	for _, text := range []string{
		`{"data":"YQ==","shell":"x"}`,
		`{"data":"YQ==","data":"Yg=="}`,
		`{"Data":"YQ=="}`,
		`{"data":"not base64!"}`,
		`{"data":"YQ=="} {}`,
		`["data"]`,
	} {
		var line Line
		if err := NewLines(strings.NewReader(text+"\n"), nil).Read(&line); err == nil {
			t.Errorf("%s: read as %+v, want it refused", text, line)
		}
	}
}

func TestWhatALineIs(t *testing.T) {
	tests := []struct {
		line                                Line
		isPiece, isEntries, isEnd, isAnswer bool
	}{
		{Line{Data: []byte("a")}, true, false, false, false},
		{Line{Data: []byte{}}, false, false, false, false},
		{Line{Data: []byte("a"), End: true}, false, false, false, false},
		{Line{Entries: []Entry{{Name: "a"}}}, false, true, false, false},
		{Line{Entries: []Entry{{Name: "a"}}, OK: true}, false, false, false, false},
		{Line{End: true}, false, false, true, true},
		{Line{End: true, OK: true}, false, false, false, true},
		{Line{OK: true}, false, false, false, true},
		{Line{Error: "missing"}, false, false, false, true},
		{Line{Bandwidth: []BandwidthEntry{{Source: SourceWeb}}, Data: []byte("a")}, false, false, false, false},
		{Line{Bandwidth: []BandwidthEntry{{Source: SourceWeb}}, End: true}, false, false, false, false},
	}
	for _, test := range tests {
		if test.line.IsPiece() != test.isPiece || test.line.IsEntries() != test.isEntries || test.line.IsEnd() != test.isEnd || test.line.IsAnswer() != test.isAnswer {
			t.Errorf("%+v: piece %v, entries %v, end %v, answer %v; want %v %v %v %v", test.line,
				test.line.IsPiece(), test.line.IsEntries(), test.line.IsEnd(), test.line.IsAnswer(),
				test.isPiece, test.isEntries, test.isEnd, test.isAnswer)
		}
	}
}

func TestWhatALineOfBandwidthIs(t *testing.T) {
	entries := []BandwidthEntry{{Source: SourceWeb, Domain: "example.org", Bytes: 1}}
	isBandwidth := map[bool][]Line{
		true:  {{Bandwidth: entries}},
		false: {{Bandwidth: []BandwidthEntry{}}, {Bandwidth: entries, OK: true}, {Bandwidth: entries, Data: []byte("a")}, {Bandwidth: entries, Entries: []Entry{{Name: "a"}}}, {OK: true}},
	}
	for want, lines := range isBandwidth {
		for _, line := range lines {
			if line.IsBandwidth() != want || line.IsPiece() || line.IsEntries() || line.IsProgress() {
				t.Errorf("%+v: bandwidth %v, want %v and no other kind", line, line.IsBandwidth(), want)
			}
		}
	}
}

func TestReadBandwidthGathersTheLinesUpToTheEnd(t *testing.T) {
	client := startConversation(t, func(lines *Lines, _ net.Conn) {
		lines.Write(Answer{OK: true})
		lines.Write(Line{Bandwidth: []BandwidthEntry{{Source: SourceFTP, Username: "alice1", Bytes: 6}}})
		lines.Write(Line{Bandwidth: []BandwidthEntry{{Source: SourceWeb, Domain: "example.org", Bytes: 7}}})
		lines.Write(Answer{OK: true, End: true, Result: []byte(`{"skipped_lines":2,"dropped_bytes":50}`)})
	})

	bandwidth, err := client.ReadBandwidth(context.Background(), BandwidthFields{Day: "2026-12-10"})

	want := Bandwidth{
		Entries:      []BandwidthEntry{{Source: SourceFTP, Username: "alice1", Bytes: 6}, {Source: SourceWeb, Domain: "example.org", Bytes: 7}},
		BandwidthEnd: BandwidthEnd{SkippedLines: 2, DroppedBytes: 50},
	}
	if err != nil || !reflect.DeepEqual(bandwidth, want) {
		t.Errorf("read %+v, %v; want %+v", bandwidth, err, want)
	}
}

func TestReadBandwidthCutOffBeforeTheEndIsAnError(t *testing.T) {
	client := startConversation(t, func(lines *Lines, _ net.Conn) {
		lines.Write(Answer{OK: true})
		lines.Write(Line{Bandwidth: []BandwidthEntry{{Source: SourceFTP, Username: "alice1", Bytes: 6}}})
		lines.Write(Answer{Error: CodeFailed})
	})
	if _, err := client.ReadBandwidth(context.Background(), BandwidthFields{Day: "2026-12-10"}); err == nil {
		t.Error("read a count that ended in a refusal")
	}
}

// startConversation listens on a socket and has talk hold the conversation of the one caller.
func startConversation(t *testing.T, talk func(lines *Lines, conn net.Conn)) Client {
	t.Helper()
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		lines := NewLines(conn, conn)
		var request Request
		if lines.Read(&request) != nil {
			return
		}
		talk(lines, conn)
	}()
	return Client{SocketPath: socketPath, answerWait: 5 * time.Second}
}

func TestReadFileHandsOverThePiecesAndTheEnd(t *testing.T) {
	client := startConversation(t, func(lines *Lines, _ net.Conn) {
		lines.Write(Answer{OK: true, Result: []byte(`{"size":6,"mode":"640"}`)})
		lines.Write(Line{Data: []byte("abc")})
		lines.Write(Line{Data: []byte("def")})
		lines.Write(Answer{OK: true, End: true})
	})
	header, reader, err := client.ReadFile(context.Background(), ReadFileFields{Username: "alice1", Path: "a", IdleSeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	content, err := io.ReadAll(reader)
	if err != nil || string(content) != "abcdef" || header.Size != 6 || header.Mode != "640" {
		t.Errorf("read %q of %+v, %v; want abcdef of size 6 and mode 640", content, header, err)
	}
}

func TestReadFileEndsInTheRefusalOfAFileThatChanged(t *testing.T) {
	client := startConversation(t, func(lines *Lines, _ net.Conn) {
		lines.Write(Answer{OK: true, Result: []byte(`{"size":6,"mode":"644"}`)})
		lines.Write(Line{Data: []byte("abc")})
		lines.Write(Answer{Error: CodeChanged})
	})
	_, reader, err := client.ReadFile(context.Background(), ReadFileFields{Username: "alice1", Path: "a", IdleSeconds: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	_, err = io.ReadAll(reader)
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Reason != CodeChanged {
		t.Errorf("got error %v, want the refusal %q", err, CodeChanged)
	}
}

func TestARefusedConversationIsARefusal(t *testing.T) {
	client := startConversation(t, func(lines *Lines, _ net.Conn) {
		lines.Write(Answer{Error: CodeBusy})
	})
	_, _, err := client.ReadFile(context.Background(), ReadFileFields{Username: "alice1", Path: "a", IdleSeconds: 1})
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Reason != CodeBusy {
		t.Errorf("got error %v, want the refusal %q", err, CodeBusy)
	}
}

func TestWriteFileSendsPiecesWithinTheCapAndTheEnd(t *testing.T) {
	received := make(chan []Line, 1)
	client := startConversation(t, func(lines *Lines, _ net.Conn) {
		lines.Write(Answer{OK: true})
		var got []Line
		for {
			var line Line
			if lines.Read(&line) != nil {
				break
			}
			got = append(got, line)
			if line.IsEnd() {
				break
			}
		}
		received <- got
		lines.Write(Answer{OK: true})
	})
	content := bytes.Repeat([]byte("x"), 2*MaxPieceBytes+10)
	if err := client.WriteFile(context.Background(), WriteFileFields{Username: "alice1", Name: "a", MaxBytes: 1 << 20, IdleSeconds: 1}, bytes.NewReader(content)); err != nil {
		t.Fatal(err)
	}
	got := <-received
	var sent []byte
	for _, line := range got[:len(got)-1] {
		if !line.IsPiece() || len(line.Data) > MaxPieceBytes {
			t.Fatalf("sent %d bytes in a line that is no piece within the cap", len(line.Data))
		}
		sent = append(sent, line.Data...)
	}
	if !bytes.Equal(sent, content) || !got[len(got)-1].IsEnd() {
		t.Errorf("sent %d bytes and %+v last, want the content and the end", len(sent), got[len(got)-1])
	}
}

// The root service answers why and closes when it takes no more: the client reports that reason.
func TestWriteFileReportsWhyTheRootServiceStopped(t *testing.T) {
	client := startConversation(t, func(lines *Lines, conn net.Conn) {
		lines.Write(Answer{OK: true})
		var line Line
		lines.Read(&line)
		lines.Write(Answer{Error: CodeTooLarge})
	})
	content := io.MultiReader(bytes.NewReader(make([]byte, 10)), slowReader{}, bytes.NewReader(make([]byte, 10)))
	err := client.WriteFile(context.Background(), WriteFileFields{Username: "alice1", Name: "a", MaxBytes: 5, IdleSeconds: 1}, content)
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Reason != CodeTooLarge {
		t.Errorf("got error %v, want the refusal %q", err, CodeTooLarge)
	}
}

// slowReader gives the root service the time to answer and close before the next piece goes.
type slowReader struct{}

func (slowReader) Read([]byte) (int, error) {
	time.Sleep(100 * time.Millisecond)
	return 0, io.EOF
}

func TestListFolderGathersTheEntries(t *testing.T) {
	client := startConversation(t, func(lines *Lines, _ net.Conn) {
		lines.Write(Answer{OK: true})
		lines.Write(Line{Entries: []Entry{{Name: "a", Kind: KindFile, Mode: "644"}}})
		lines.Write(Line{Entries: []Entry{{Name: "b", Kind: KindFolder, Mode: "755"}}})
		lines.Write(Answer{OK: true, End: true, Result: []byte(`{"more":true,"unshown":2}`)})
	})
	listing, err := client.ListFolder(context.Background(), PathFields{Username: "alice1"})
	if err != nil || len(listing.Entries) != 2 || listing.Entries[1].Name != "b" || !listing.More || listing.Unshown != 2 {
		t.Errorf("ListFolder = %+v, %v; want two entries, more and two unshown", listing, err)
	}
}

func TestLinesWriteRefusesALineWhoseNewlineBringsItOverTheCap(t *testing.T) {
	// A string marshals to its length plus the two quotes, so the line is MaxLineBytes-1 bytes long
	// and its newline makes MaxLineBytes.
	var written bytes.Buffer
	if err := NewLines(nil, &written).Write(strings.Repeat("A", MaxLineBytes-3)); err != nil || written.Len() != MaxLineBytes {
		t.Errorf("a line of %d bytes with its newline: got error %v and %d bytes written", MaxLineBytes, err, written.Len())
	}
	written.Reset()
	if err := NewLines(nil, &written).Write(strings.Repeat("A", MaxLineBytes-2)); !errors.Is(err, errLineTooLong) || written.Len() != 0 {
		t.Errorf("a line of %d bytes with its newline: got error %v and %d bytes written", MaxLineBytes+1, err, written.Len())
	}
}
