package rootapi

import (
	"bufio"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
)

// Three home operations are a conversation of several lines on one connection instead of one line
// and one answer: read_file, write_file and list_folder. File contents of any size pass through
// the web part in pieces, and every line, in either direction, stays within MaxLineBytes, so
// every side keeps one reader with one cap.
//
// write_file: the request; the answer {"ok":true} or a refusal; then {"data":"<base64>"} lines and
// last {"end":true}; then the answer with the outcome.
// read_file: the request; {"ok":true,"result":<FileHeader>} or a refusal; then data lines for
// exactly FileHeader.Size bytes and {"ok":true,"end":true}, or a refusal such as "changed".
// list_folder: the request; {"ok":true} or a refusal; then {"entries":[...]} lines and
// {"ok":true,"end":true,"result":<ListingEnd>}.
//
// The account-work copy speaks the same lines with the root service, which reads each one from one
// side, checks its length and shape, counts the bytes of data itself and writes it to the other.

const (
	// MaxLineBytes bounds every line of a conversation, its newline included.
	MaxLineBytes = MaxRequestBytes
	// MaxPieceBytes bounds the content one data line carries: 87384 characters of base64.
	MaxPieceBytes = 65536
)

var errLineTooLong = fmt.Errorf("a line is longer than %d bytes", MaxLineBytes)

// Line is any line of a conversation after the request, read into one struct so that a reader that
// does not know what comes next can tell what it got: a piece of content, a part of a listing, or
// an answer. Answers are written as Answer, which always holds "ok".
type Line struct {
	OK       bool            `json:"ok,omitzero"`
	Error    string          `json:"error,omitzero"`
	Output   []string        `json:"output,omitzero"`
	End      bool            `json:"end,omitzero"`
	Result   jsontext.Value  `json:"result,omitzero"`
	Data     []byte          `json:"data,omitzero"`
	Entries  []Entry         `json:"entries,omitzero"`
	Progress *BackupProgress `json:"progress,omitzero"`
	// Bandwidth is a part of what read_bandwidth counted (usage.go).
	Bandwidth []BandwidthEntry `json:"bandwidth,omitzero"`
	// Processes and Messages are parts of what read_processes and read_mail_queue read
	// (monitoring.go).
	Processes []ProcessEntry  `json:"processes,omitzero"`
	Messages  []QueuedMessage `json:"messages,omitzero"`
}

// IsPiece says whether the line is a piece of content and nothing else.
func (line Line) IsPiece() bool {
	return len(line.Data) > 0 && line.contentKinds() == 1 && line.isNoAnswer()
}

// IsEntries says whether the line is a part of a listing and nothing else.
func (line Line) IsEntries() bool {
	return len(line.Entries) > 0 && line.contentKinds() == 1 && line.isNoAnswer()
}

// IsProgress says whether the line is a progress line of a long job and nothing else.
func (line Line) IsProgress() bool {
	return line.Progress != nil && line.contentKinds() == 1 && line.isNoAnswer()
}

// IsBandwidth says whether the line is a part of what read_bandwidth counted and nothing else.
func (line Line) IsBandwidth() bool {
	return len(line.Bandwidth) > 0 && line.contentKinds() == 1 && line.isNoAnswer()
}

// IsProcesses says whether the line is a part of what read_processes read and nothing else.
func (line Line) IsProcesses() bool {
	return len(line.Processes) > 0 && line.contentKinds() == 1 && line.isNoAnswer()
}

// IsMessages says whether the line is a part of what read_mail_queue read and nothing else.
func (line Line) IsMessages() bool {
	return len(line.Messages) > 0 && line.contentKinds() == 1 && line.isNoAnswer()
}

// IsEnd says whether the line is the web part's last line of write_file.
func (line Line) IsEnd() bool {
	return line.End && !line.OK && line.Error == "" && line.Output == nil && line.Result == nil && line.contentKinds() == 0
}

// IsAnswer says whether the line is an answer: it holds no content of any kind.
func (line Line) IsAnswer() bool {
	return line.contentKinds() == 0
}

// contentKinds counts the kinds of content the line holds; a line of content holds one.
func (line Line) contentKinds() int {
	kinds := 0
	for _, isHeld := range []bool{
		line.Data != nil, line.Entries != nil, line.Progress != nil, line.Bandwidth != nil, line.Processes != nil, line.Messages != nil,
	} {
		if isHeld {
			kinds++
		}
	}
	return kinds
}

func (line Line) isNoAnswer() bool {
	return !line.OK && line.Error == "" && line.Output == nil && !line.End && line.Result == nil
}

// Lines reads and writes the lines of a conversation: each one JSON value and a newline, at most
// MaxLineBytes together.
type Lines struct {
	reader *bufio.Reader
	writer io.Writer
}

func NewLines(reader io.Reader, writer io.Writer) *Lines {
	return &Lines{reader: bufio.NewReaderSize(reader, MaxLineBytes), writer: writer}
}

// Read reads the next line into what into points to, as strictly as the root service reads a
// request: an unknown member, a member twice or one in other capitals is refused. A deadline
// that passed is returned as it is, so the caller can tell it from a line that broke the rules.
func (lines *Lines) Read(into any) error {
	line, err := lines.reader.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return errLineTooLong
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(line, into, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("a line is not valid: %w", err)
	}
	return nil
}

// Write writes one value as a line; one that would not fit is not written.
func (lines *Lines) Write(value any) error {
	line, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(line)+1 > MaxLineBytes {
		return errLineTooLong
	}
	_, err = lines.writer.Write(append(line, '\n'))
	return err
}
