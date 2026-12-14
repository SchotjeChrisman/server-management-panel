package rootservice

import (
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"time"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// A home operation is checked and its copy started under the one-operation lock; the copy then
// runs beside other operations. A home operation touches nothing the root service owns, and
// starting under the lock keeps delete_user whole: no copy starts while it ends the account's
// processes.

const (
	// homeWorkLimit is how long an operation that sends no content may take.
	homeWorkLimit = 60 * time.Second
	// killGrace is how long a copy whose input was closed has to remove its temporary file before
	// it is killed.
	killGrace = 5 * time.Second
)

var (
	errBusy          = errors.New(rootapi.CodeBusy)
	errCopyLine      = errors.New("the copy sent a line that does not belong here")
	errCopyCode      = errors.New("the copy answered with what is no code")
	errCopyResult    = errors.New("the copy answered with a result that does not fit the request")
	errCopyTooMuch   = errors.New("the copy sent more than the file's size")
	errNoPiece       = errors.New("a line is neither a piece of content nor the end")
	errPieceTooLarge = fmt.Errorf("a piece holds more than %d bytes", rootapi.MaxPieceBytes)
)

// serveHomeOperation checks the request and starts the copy, holds the conversation, ends the copy
// and returns the last answer, which handle writes.
func (server *Server) serveHomeOperation(conn *net.UnixConn, request rootapi.Request, check homeCheck) rootapi.Answer {
	checked, homeCopy, err := server.startHomeOperation(request, check)
	if err != nil {
		server.logger.Printf("%q %q %q: refused: %q", request.Operation, checked.username, checked.path, err)
		return refusal(err)
	}
	defer server.room.give(checked.username)
	talk := &relay{
		conn: conn, client: rootapi.NewLines(conn, conn),
		homeCopy: homeCopy, copyLines: rootapi.NewLines(homeCopy.Output, homeCopy.Input),
		request: checked, deadline: time.Now().Add(server.homeWorkLimit),
	}
	answer := talk.converse()
	if homeCopy.end(server.killGrace) {
		server.logger.Printf("%q %q %q: the copy did not end when its input closed and was killed", checked.operation, checked.username, checked.path)
	}
	server.logHomeOperation(checked, answer, talk.problem)
	return answer
}

// startHomeOperation checks the request and starts its copy under the lock, after it took a place
// in the room.
func (server *Server) startHomeOperation(request rootapi.Request, check homeCheck) (homeRequest, *HomeCopy, error) {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	job := &job{system: server.system, fileRoot: server.fileRoot}
	checked, err := check(job, request.Fields)
	checked.operation = request.Operation
	if err != nil {
		return checked, nil, err
	}
	checked.home = job.path(checked.account.Home)
	if !server.room.take(checked.username) {
		return checked, nil, errBusy
	}
	homeCopy, err := server.system.StartHomeWork(checked.account)
	if err != nil {
		server.room.give(checked.username)
		return checked, nil, fmt.Errorf("start the account-work copy: %w", err)
	}
	return checked, homeCopy, nil
}

// logHomeOperation writes the line of an operation that changes something, and of a listing or
// reading only when it was refused or failed. The path is quoted; no content is ever logged.
func (server *Server) logHomeOperation(checked homeRequest, answer rootapi.Answer, problem error) {
	isReading := checked.operation == rootapi.ListFolder || checked.operation == rootapi.ReadFile || checked.operation == rootapi.ReadBackupManifest
	if answer.OK && isReading {
		return
	}
	outcome := "ok"
	if !answer.OK {
		outcome = fmt.Sprintf("failed: %q", answer.Error)
	}
	if problem != nil {
		outcome += fmt.Sprintf(" (%q)", problem)
	}
	server.logger.Printf("%q %q %q: %s", checked.operation, checked.username, checked.path, outcome)
}

// relay holds the conversation of one home operation between the web part and the copy. It reads
// each line from one side, checks its length and shape and, for content, counts the bytes itself,
// and writes it to the other side.
type relay struct {
	conn      *net.UnixConn
	client    *rootapi.Lines
	homeCopy  *HomeCopy
	copyLines *rootapi.Lines
	request   homeRequest
	// deadline is when an operation that sends no content is ended. One that sends content is
	// ended when nothing moved for its idle time.
	deadline time.Time
	// problem is why the operation failed, for the log line, when the answer does not say it.
	problem error
}

func (talk *relay) converse() rootapi.Answer {
	task := rootapi.HomeTask{
		Uid: talk.request.account.Uid, Home: talk.request.home, Operation: talk.request.operation, Fields: talk.request.fields,
	}
	if err := talk.writeCopy(task); err != nil {
		return talk.copyFailed(err)
	}
	switch talk.request.operation {
	case rootapi.WriteFile:
		return talk.writeFile()
	case rootapi.ReadFile, rootapi.ReadBackupManifest:
		return talk.readFile()
	case rootapi.ListFolder:
		return talk.listFolder()
	}
	return talk.oneLine()
}

// oneLine relays the one answer of an operation that is not a conversation.
func (talk *relay) oneLine() rootapi.Answer {
	answer, err := talk.readCopyAnswer()
	if err != nil {
		return talk.copyFailed(err)
	}
	if !answer.OK {
		return answer
	}
	if answer.End {
		return talk.copyFailed(errCopyLine)
	}
	// Only the work on ticked rows answers with a result: its outcome.
	if talk.request.names == nil {
		if answer.Result != nil {
			return talk.copyFailed(errCopyResult)
		}
		return answer
	}
	answer.Result, err = checkOutcome(answer.Result, talk.request)
	if err != nil {
		return talk.copyFailed(err)
	}
	return answer
}

// writeFile relays write_file: the copy says it is ready, the web part's pieces go to the copy as
// they come, counted here against the request's cap, and the copy has the last word.
func (talk *relay) writeFile() rootapi.Answer {
	ready, err := talk.readCopyAnswer()
	if err != nil {
		return talk.copyFailed(err)
	}
	if !ready.OK {
		return ready
	}
	if ready.End || ready.Result != nil {
		return talk.copyFailed(errCopyLine)
	}
	if err := talk.writeClient(rootapi.Answer{OK: true}); err != nil {
		return talk.clientFailed(err)
	}
	var received int64
	for {
		line, err := talk.readClient()
		if err != nil {
			return talk.clientFailed(err)
		}
		if line.IsEnd() {
			break
		}
		if !line.IsPiece() {
			return talk.clientFailed(errNoPiece)
		}
		if len(line.Data) > rootapi.MaxPieceBytes {
			return talk.clientFailed(errPieceTooLarge)
		}
		received += int64(len(line.Data))
		if received > talk.request.maxBytes {
			return rootapi.Answer{Error: rootapi.CodeTooLarge}
		}
		if err := talk.writeCopy(rootapi.Line{Data: line.Data}); err != nil {
			return talk.copyStopped(err)
		}
	}
	if err := talk.writeCopy(rootapi.Line{End: true}); err != nil {
		return talk.copyStopped(err)
	}
	return talk.lastAnswer()
}

// copyStopped answers when the copy took no more: it ended, and said why before it did, or it
// stood still.
func (talk *relay) copyStopped(writeErr error) rootapi.Answer {
	if errors.Is(writeErr, os.ErrDeadlineExceeded) {
		return talk.copyFailed(writeErr)
	}
	return talk.lastAnswer()
}

// lastAnswer relays the copy's answer that ends write_file.
func (talk *relay) lastAnswer() rootapi.Answer {
	answer, err := talk.readCopyAnswer()
	if err != nil {
		return talk.copyFailed(err)
	}
	if answer.OK && (answer.End || answer.Result != nil) {
		return talk.copyFailed(errCopyLine)
	}
	return answer
}

// readFile relays read_file: the copy's header, then its pieces, counted here, for exactly the size
// the header said.
func (talk *relay) readFile() rootapi.Answer {
	first, err := talk.readCopyAnswer()
	if err != nil {
		return talk.copyFailed(err)
	}
	if !first.OK {
		return first
	}
	header, err := checkFileHeader(first, talk.request.maxBytes)
	if err != nil {
		return talk.copyFailed(err)
	}
	if err := talk.writeClient(answerWithResult(header)); err != nil {
		return talk.clientFailed(err)
	}
	var sent int64
	var line rootapi.Line
	for {
		line, err = talk.readCopy()
		if err != nil {
			return talk.copyFailed(err)
		}
		if !line.IsPiece() {
			break
		}
		if len(line.Data) > rootapi.MaxPieceBytes || sent+int64(len(line.Data)) > header.Size {
			return talk.copyFailed(errCopyTooMuch)
		}
		sent += int64(len(line.Data))
		if err := talk.writeClient(rootapi.Line{Data: line.Data}); err != nil {
			return talk.clientFailed(err)
		}
	}
	end, err := copyAnswerOf(line)
	if err != nil {
		return talk.copyFailed(err)
	}
	if !end.OK {
		return end
	}
	if !end.End || end.Result != nil {
		return talk.copyFailed(errCopyLine)
	}
	if sent != header.Size {
		return rootapi.Answer{Error: rootapi.CodeChanged}
	}
	return end
}

// listFolder relays list_folder: the copy's answer that the folder is there, its lines of
// entries, each entry checked, and its end.
func (talk *relay) listFolder() rootapi.Answer {
	first, err := talk.readCopyAnswer()
	if err != nil {
		return talk.copyFailed(err)
	}
	if !first.OK {
		return first
	}
	if first.End || first.Result != nil {
		return talk.copyFailed(errCopyLine)
	}
	if err := talk.writeClient(rootapi.Answer{OK: true}); err != nil {
		return talk.clientFailed(err)
	}
	listed := 0
	var line rootapi.Line
	for {
		line, err = talk.readCopy()
		if err != nil {
			return talk.copyFailed(err)
		}
		if !line.IsEntries() {
			break
		}
		listed += len(line.Entries)
		if listed > filerules.MaxListedEntries || slices.ContainsFunc(line.Entries, isUnfitEntry) {
			return talk.copyFailed(errCopyResult)
		}
		if err := talk.writeClient(rootapi.Line{Entries: line.Entries}); err != nil {
			return talk.clientFailed(err)
		}
	}
	end, err := copyAnswerOf(line)
	if err != nil {
		return talk.copyFailed(err)
	}
	if !end.OK {
		return end
	}
	if !end.End {
		return talk.copyFailed(errCopyLine)
	}
	end.Result, err = checkListingEnd(end.Result, listed)
	if err != nil {
		return talk.copyFailed(err)
	}
	return end
}

// nextDeadline is by when the next line must have moved.
func (talk *relay) nextDeadline() time.Time {
	if talk.request.idle == 0 {
		return talk.deadline
	}
	return time.Now().Add(talk.request.idle)
}

func (talk *relay) readCopy() (rootapi.Line, error) {
	var line rootapi.Line
	talk.homeCopy.Output.SetReadDeadline(talk.nextDeadline())
	err := talk.copyLines.Read(&line)
	return line, err
}

// readCopyAnswer reads a line of the copy that must be an answer.
func (talk *relay) readCopyAnswer() (rootapi.Answer, error) {
	line, err := talk.readCopy()
	if err != nil {
		return rootapi.Answer{}, err
	}
	return copyAnswerOf(line)
}

func (talk *relay) writeCopy(value any) error {
	talk.homeCopy.Input.SetWriteDeadline(talk.nextDeadline())
	return talk.copyLines.Write(value)
}

func (talk *relay) readClient() (rootapi.Line, error) {
	var line rootapi.Line
	talk.conn.SetReadDeadline(talk.nextDeadline())
	err := talk.client.Read(&line)
	return line, err
}

func (talk *relay) writeClient(value any) error {
	talk.conn.SetWriteDeadline(talk.nextDeadline())
	return talk.client.Write(value)
}

// copyFailed is the answer when the copy broke the conversation, said what it may not, or stood
// still for longer than the operation may.
func (talk *relay) copyFailed(err error) rootapi.Answer {
	talk.problem = err
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return rootapi.Answer{Error: rootapi.CodeStopped}
	}
	return rootapi.Answer{Error: rootapi.CodeFailed}
}

// clientFailed is the answer when the web part broke the conversation or stood still.
func (talk *relay) clientFailed(err error) rootapi.Answer {
	talk.problem = err
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return rootapi.Answer{Error: rootapi.CodeStopped}
	}
	return refusal(err)
}
