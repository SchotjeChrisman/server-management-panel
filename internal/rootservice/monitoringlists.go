package rootservice

import (
	"encoding/json/v2"
	"net"
	"strings"

	"serverpanel/internal/rootapi"
)

// The pieces the reads of monitoring share: text of strangers made printable, lists bounded by
// their bytes of JSON, and the conversation of read_processes and read_mail_queue.

// printableASCII writes every byte of the text that is not printable ASCII as "?" and cuts it
// after maxBytes. The text is a stranger's: a command line, an address, a disk's model.
func printableASCII(text string, maxBytes int) string {
	text = text[:min(len(text), maxBytes)]
	var printable strings.Builder
	for index := range len(text) {
		character := text[index]
		if character < ' ' || character > '~' {
			character = '?'
		}
		printable.WriteByte(character)
	}
	return printable.String()
}

// listRoom counts the bytes of JSON the entries of one line take, so that a line stays far below
// what one line may be.
type listRoom struct {
	bytesLeft int
}

func newListRoom() *listRoom {
	return &listRoom{bytesLeft: rootapi.MaxListBytes}
}

// take counts the entry when it fits and says whether it did.
func (room *listRoom) take(entry any) bool {
	encoded, err := json.Marshal(entry)
	// One more byte for the comma between two entries.
	if err != nil || len(encoded)+1 > room.bytesLeft {
		return false
	}
	room.bytesLeft -= len(encoded) + 1
	return true
}

// linesOfEntries cuts entries into lines of at most maxPerLine entries that take at most
// maxBytes of JSON each. An entry alone always fits: each kind is bounded far below a line.
func linesOfEntries[Entry any](entries []Entry, maxPerLine, maxBytes int) [][]Entry {
	var parts [][]Entry
	start, room := 0, &listRoom{bytesLeft: maxBytes}
	for index, entry := range entries {
		if index-start == maxPerLine || !room.take(entry) {
			parts = append(parts, entries[start:index])
			start, room = index, &listRoom{bytesLeft: maxBytes}
			room.take(entry)
		}
	}
	if start < len(entries) {
		parts = append(parts, entries[start:])
	}
	return parts
}

// listingRead is a read that answers as a conversation: its entries, and the result that ends it.
type listingRead[Entry any] func(job *job) (entries []Entry, result any, err error)

// serveListingRead checks a request without fields under the one-operation lock, reads in the
// place of its kind beside the other operations, and sends the entries in lines and the result
// last, as the conversation in rootapi's monitoring.go says.
func serveListingRead[Entry any](server *Server, conn *net.UnixConn, request rootapi.Request, read listingRead[Entry], lineOf func([]Entry) rootapi.Line) rootapi.Answer {
	job := server.newJob()
	var err error
	server.alone(func() { _, err = readFields[rootapi.NoFields](request.Fields) })
	if err != nil {
		return server.answerOf(job, request, nil, withCode(rootapi.CodeInvalid, err))
	}
	release, err := server.takePlaceBeside(request.Operation)
	if err != nil {
		return server.answerOf(job, request, nil, err)
	}
	defer release()
	lines := rootapi.NewLines(conn, conn)
	if err := server.writeLine(conn, lines, rootapi.Answer{OK: true}); err != nil {
		return server.answerOf(job, request, nil, errClientGone)
	}
	entries, result, err := read(job)
	if err != nil {
		return server.answerOf(job, request, nil, failedUnlessCoded(err))
	}
	for _, part := range linesOfEntries(entries, rootapi.MaxEntriesPerLine, rootapi.MaxListBytes) {
		if err := server.writeLine(conn, lines, lineOf(part)); err != nil {
			return server.answerOf(job, request, nil, errClientGone)
		}
	}
	encoded, err := marshalResult(result)
	answer := server.answerOf(job, request, encoded, err)
	answer.End = answer.OK
	return answer
}
