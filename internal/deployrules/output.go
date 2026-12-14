package deployrules

import (
	"slices"
	"strings"
)

// What a deployment keeps of what its programs wrote, and of a commit's message. Both are text
// from outside: every byte outside 0x20 to 0x7E is written '?', so a page shows them as plain
// ASCII, escaped like every text.

const (
	// MaxOutputBytes is how much of a deployment's output is kept, and MaxLineBytes how much of
	// one line of it.
	MaxOutputBytes = 65536
	MaxLineBytes   = 400
	// maxMessageBytes is how much of the first line of a commit's message is kept.
	maxMessageBytes = 200
	// bytesInJSON is what a quote, a backslash and a line feed take inside a JSON string.
	bytesInJSON = 2
)

// The steps of a deployment, by the names its result gives the one that failed.
const (
	StepPrepare  = "prepare"
	StepFetch    = "fetch"
	StepCheckout = "checkout"
	StepMessage  = "message"
	StepScript   = "script"
)

var steps = []string{StepPrepare, StepFetch, StepCheckout, StepMessage, StepScript}

// IsStep says whether a text names a step of a deployment.
func IsStep(step string) bool {
	return slices.Contains(steps, step)
}

// Output keeps what the steps of a deployment wrote, line by line: each byte outside 0x20 to
// 0x7E as '?', a line cut after 400 bytes, and the whole cut after 65536 bytes, of which a quote,
// a backslash and a line feed count as two, as JSON writes them, so that the kept output always
// fits the root service's one line of answer. What comes after the cut is read and dropped.
type Output struct {
	kept      strings.Builder
	keptBytes int
	lineBytes int
	isFull    bool
	// afterCarriageReturn is set when the last byte was a carriage return, already kept as a line
	// break, so that a line feed right after it is dropped: CRLF is one line break.
	afterCarriageReturn bool
}

// Write keeps what it can of the bytes and never fails, so a program that writes into it is
// never stopped by it.
func (output *Output) Write(written []byte) (int, error) {
	for _, character := range written {
		output.keep(character)
	}
	return len(written), nil
}

// Line keeps a line of the deployment's own.
func (output *Output) Line(text string) {
	output.Write([]byte(text + "\n"))
}

func (output *Output) keep(character byte) {
	skipsLineFeed := output.afterCarriageReturn && character == '\n'
	output.afterCarriageReturn = character == '\r'
	if skipsLineFeed {
		return
	}
	if character == '\r' {
		character = '\n'
	}
	if output.isFull {
		return
	}
	if character == '\n' {
		output.lineBytes = 0
	} else {
		if output.lineBytes == MaxLineBytes {
			return
		}
		output.lineBytes++
		character = printable(character)
	}
	size := 1
	if character == '"' || character == '\\' || character == '\n' {
		size = bytesInJSON
	}
	if output.keptBytes+size > MaxOutputBytes {
		output.isFull = true
		return
	}
	output.keptBytes += size
	output.kept.WriteByte(character)
}

// String is the kept output.
func (output *Output) String() string {
	return output.kept.String()
}

// KeepOutput is the kept form of a text, as Output keeps it.
func KeepOutput(text string) string {
	var output Output
	output.Write([]byte(text))
	return output.String()
}

// CutMessage is what a deployment keeps of a commit's message: its first line, at most 200
// bytes, each byte outside 0x20 to 0x7E written '?'.
func CutMessage(message string) string {
	firstLine, _, _ := strings.Cut(message, "\n")
	firstLine = strings.TrimSuffix(firstLine, "\r")
	shown := []byte(firstLine)
	for position, character := range shown {
		shown[position] = printable(character)
	}
	return string(shown[:min(len(shown), maxMessageBytes)])
}

func printable(character byte) byte {
	if character < 0x20 || character > 0x7e {
		return '?'
	}
	return character
}
