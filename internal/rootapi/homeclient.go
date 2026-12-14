package rootapi

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// One method per home operation. A refusal holds a code (homework.go) in its Reason, or, for a
// request the root service's own checks refused, its sentence.

// ListFolder lists one folder of the home: at most filerules.MaxListedEntries entries, in no order.
func (client Client) ListFolder(ctx context.Context, fields PathFields) (Listing, error) {
	talk, _, err := client.converse(ctx, ListFolder, fields)
	if err != nil {
		return Listing{}, err
	}
	defer talk.close()
	listing := Listing{Entries: []Entry{}}
	for {
		line, err := talk.read(ctx)
		if err != nil {
			return Listing{}, err
		}
		if line.IsEntries() {
			listing.Entries = append(listing.Entries, line.Entries...)
			continue
		}
		if err := endOfConversation(line); err != nil {
			return Listing{}, err
		}
		if err := json.Unmarshal(line.Result, &listing.ListingEnd); err != nil {
			return Listing{}, fmt.Errorf("read the root service's result: %w", err)
		}
		return listing, nil
	}
}

// Listing is what ListFolder found.
type Listing struct {
	Entries []Entry
	ListingEnd
}

// ReadFile opens a file of the home for reading: what the root service said of it, and its
// content, which the caller reads piece by piece as the root service sends it and closes. The
// content ends in io.EOF only after the root service said the file ended where the header said;
// a file that changed meanwhile ends in a *RefusedError.
func (client Client) ReadFile(ctx context.Context, fields ReadFileFields) (FileHeader, io.ReadCloser, error) {
	talk, first, err := client.converse(ctx, ReadFile, fields)
	if err != nil {
		return FileHeader{}, nil, err
	}
	var header FileHeader
	if err := json.Unmarshal(first.Result, &header); err != nil {
		talk.close()
		return FileHeader{}, nil, fmt.Errorf("read the root service's result: %w", err)
	}
	return header, &fileReader{ctx: ctx, talk: talk}, nil
}

// fileReader is the content of a file as read_file sends it.
type fileReader struct {
	ctx    context.Context
	talk   *conversation
	piece  []byte
	isDone bool
}

func (reader *fileReader) Read(buffer []byte) (int, error) {
	for len(reader.piece) == 0 {
		if reader.isDone {
			return 0, io.EOF
		}
		line, err := reader.talk.read(reader.ctx)
		if err != nil {
			return 0, err
		}
		if line.IsPiece() {
			reader.piece = line.Data
			continue
		}
		if err := endOfConversation(line); err != nil {
			return 0, err
		}
		reader.isDone = true
	}
	count := copy(buffer, reader.piece)
	reader.piece = reader.piece[count:]
	return count, nil
}

func (reader *fileReader) Close() error {
	reader.talk.close()
	return nil
}

// WriteFile writes the content to a file of the home, in pieces as they come from the reader.
// The file takes its name only when the whole content arrived; when the reader fails, the
// connection is closed and the root service drops what it got.
func (client Client) WriteFile(ctx context.Context, fields WriteFileFields, content io.Reader) error {
	talk, _, err := client.converse(ctx, WriteFile, fields)
	if err != nil {
		return err
	}
	defer talk.close()
	piece := make([]byte, MaxPieceBytes)
	for {
		count, readErr := content.Read(piece)
		if count > 0 {
			if err := talk.write(ctx, Line{Data: piece[:count]}); err != nil {
				return talk.reasonAfter(ctx, err)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if err := talk.write(ctx, Line{End: true}); err != nil {
		return talk.reasonAfter(ctx, err)
	}
	line, err := talk.read(ctx)
	if err != nil {
		return err
	}
	return answerOfLine(line)
}

// MakeFolder makes a folder with mode 0755; a name that exists is refused.
func (client Client) MakeFolder(ctx context.Context, fields EntryFields) error {
	_, err := client.ask(ctx, MakeFolder, fields)
	return err
}

// MakeFile makes a file with mode 0644, empty or holding the HTML template; a name that exists is
// refused.
func (client Client) MakeFile(ctx context.Context, fields MakeFileFields) error {
	_, err := client.ask(ctx, MakeFile, fields)
	return err
}

func (client Client) RenameEntry(ctx context.Context, fields RenameFields) error {
	_, err := client.ask(ctx, RenameEntry, fields)
	return err
}

// DuplicateFile copies a file to copy-of-<name> beside it; that name existing is refused.
func (client Client) DuplicateFile(ctx context.Context, fields EntryFields) error {
	_, err := client.ask(ctx, DuplicateFile, fields)
	return err
}

// CopyEntries copies the ticked rows with everything in them into another folder. Nothing there is
// replaced.
func (client Client) CopyEntries(ctx context.Context, fields TransferFields) (Outcome, error) {
	return read[Outcome](ctx, client, CopyEntries, fields)
}

// MoveEntries moves the ticked rows into another folder. Nothing there is replaced.
func (client Client) MoveEntries(ctx context.Context, fields TransferFields) (Outcome, error) {
	return read[Outcome](ctx, client, MoveEntries, fields)
}

// DeleteEntries removes the ticked rows, folders with everything in them.
func (client Client) DeleteEntries(ctx context.Context, fields EntriesFields) (Outcome, error) {
	return read[Outcome](ctx, client, DeleteEntries, fields)
}

// SetPermission sets the permission of each ticked file and folder itself; links and special
// files are left as they are and named.
func (client Client) SetPermission(ctx context.Context, fields PermissionFields) (Outcome, error) {
	return read[Outcome](ctx, client, SetPermission, fields)
}

// RemoveEmptyFolder removes a folder that is empty; one that is not, or is not there, is fine.
func (client Client) RemoveEmptyFolder(ctx context.Context, fields PathFields) error {
	_, err := client.ask(ctx, RemoveEmptyFolder, fields)
	return err
}

// MakeAnonymousFolders makes a domain's public_ftp and, with upload, its incoming folder.
func (client Client) MakeAnonymousFolders(ctx context.Context, fields AnonymousFoldersFields) error {
	_, err := client.ask(ctx, MakeAnonymousFolders, fields)
	return err
}

// conversation is an open connection to the root service for one of the three operations that
// are a conversation. Each line it reads or writes may take as long as the answer to a request.
type conversation struct {
	conn         net.Conn
	lines        *Lines
	wait         time.Duration
	stopWatching func() bool
}

// converse sends the request and reads the first answer, which opens the conversation or
// refuses it.
func (client Client) converse(ctx context.Context, operation Operation, fields any) (*conversation, Line, error) {
	request, err := requestLine(operation, fields)
	if err != nil {
		return nil, Line{}, err
	}
	var dialer net.Dialer
	dialContext, cancel := context.WithTimeout(ctx, client.wait())
	defer cancel()
	conn, err := dialer.DialContext(dialContext, "unix", client.SocketPath)
	if err != nil {
		return nil, Line{}, fmt.Errorf("reach the root service: %w", err)
	}
	talk := &conversation{conn: conn, lines: NewLines(conn, conn), wait: client.wait()}
	// A read or write that waits on the root service only returns early when the connection is closed.
	talk.stopWatching = context.AfterFunc(ctx, func() { conn.Close() })
	// A root service that refuses the caller answers without reading the request.
	conn.SetWriteDeadline(time.Now().Add(talk.wait))
	_, writeErr := conn.Write(request)
	first, err := talk.read(ctx)
	if err != nil {
		talk.close()
		return nil, first, errors.Join(writeErr, err)
	}
	if !first.IsAnswer() || !first.OK {
		talk.close()
		return nil, first, answerOfLine(first)
	}
	return talk, first, nil
}

func (talk *conversation) read(ctx context.Context) (Line, error) {
	var line Line
	talk.conn.SetReadDeadline(time.Now().Add(talk.wait))
	err := talk.lines.Read(&line)
	if err != nil && ctx.Err() != nil {
		return line, ctx.Err()
	}
	if err != nil {
		return line, fmt.Errorf("talk to the root service: %w", err)
	}
	return line, nil
}

func (talk *conversation) write(ctx context.Context, line Line) error {
	talk.conn.SetWriteDeadline(time.Now().Add(talk.wait))
	err := talk.lines.Write(line)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// reasonAfter returns why the root service stopped taking lines: it answers before it closes.
func (talk *conversation) reasonAfter(ctx context.Context, writeErr error) error {
	line, err := talk.read(ctx)
	if err != nil {
		return errors.Join(writeErr, err)
	}
	return answerOfLine(line)
}

func (talk *conversation) close() {
	talk.stopWatching()
	talk.conn.Close()
}

// endOfConversation checks the line that ends a conversation that sends content or entries.
func endOfConversation(line Line) error {
	if err := answerOfLine(line); err != nil {
		return err
	}
	if !line.End {
		return errors.New("the root service answered before the end")
	}
	return nil
}

// answerOfLine is nil for an answer that says ok, and the refusal for one that does not.
func answerOfLine(line Line) error {
	if !line.IsAnswer() {
		return errors.New("the root service sent a line that does not belong here")
	}
	if !line.OK {
		return &RefusedError{Reason: line.Error}
	}
	return nil
}
