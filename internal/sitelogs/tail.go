package sitelogs

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// How much of a log is read and shown.
const (
	// MaxBytes is how much of the end of a log is read.
	MaxBytes = 1 << 20
	// MaxLines is how many lines are shown: the last ones that pass the filter.
	MaxLines = 500
	// MaxLineBytes is where a longer line is cut.
	MaxLineBytes = 2000
)

// Filter narrows the lines of a log.
type Filter struct {
	// Since keeps the lines written at this moment or later, and none whose moment cannot be
	// read. The zero time keeps every line.
	Since time.Time
	// Contains keeps the lines that hold this text, ASCII letters compared without case;
	// empty: every line.
	Contains string
}

// Tail returns the last lines of a log that pass the filter, oldest first: at most MaxLines,
// out of the last MaxBytes of the file, each cut at MaxLineBytes and with bytes that are not
// UTF-8 replaced. A log that does not exist yet has no lines.
func (folder Folder) Tail(log Log, filter Filter) ([]string, error) {
	end, err := readEnd(filepath.Join(folder.of(log.Domain), log.fileName()))
	if err != nil {
		return nil, err
	}
	wanted := lowerASCII([]byte(filter.Contains))
	var kept [][]byte
	for line := range bytes.Lines(end) {
		line = bytes.TrimRight(line, "\r\n")
		if len(line) > 0 && filter.keeps(line, wanted, log.Kind, folder.Zone) {
			kept = append(kept, line)
		}
	}
	kept = kept[max(0, len(kept)-MaxLines):]
	lines := make([]string, len(kept))
	for position, line := range kept {
		lines[position] = strings.ToValidUTF8(string(line[:min(len(line), MaxLineBytes)]), string(replacement))
	}
	return lines, nil
}

// replacement stands where a line held bytes that are no UTF-8.
const replacement = '�'

// readEnd returns the last MaxBytes of a file from its first whole line on. Where the file is
// longer the read begins in the middle of a line, and what is left of that line is dropped.
func readEnd(path string) ([]byte, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	start := max(0, info.Size()-MaxBytes)
	end, err := io.ReadAll(io.NewSectionReader(file, start, MaxBytes))
	if err != nil {
		return nil, err
	}
	if start > 0 {
		_, end, _ = bytes.Cut(end, []byte("\n"))
	}
	return end, nil
}

// keeps says whether a line passes the filter. wanted is the filter's text in lower case.
func (filter Filter) keeps(line, wanted []byte, kind Kind, zone *time.Location) bool {
	if len(wanted) > 0 && !bytes.Contains(lowerASCII(line), wanted) {
		return false
	}
	if filter.Since.IsZero() {
		return true
	}
	written, hasMoment := kind.moment(line, zone)
	return hasMoment && !written.Before(filter.Since)
}

// lowerASCII returns a copy of text with its ASCII letters in lower case and every other
// byte as it is, bytes that are no UTF-8 included.
func lowerASCII(text []byte) []byte {
	lowered := bytes.Clone(text)
	for position, character := range lowered {
		if character >= 'A' && character <= 'Z' {
			lowered[position] = character + ('a' - 'A')
		}
	}
	return lowered
}

// How the web server writes the moment of a line, between the line's first square brackets:
// "[10/Dec/2026:11:42:07 +0100]" in the access log and "[Thu Dec 10 19:33:27.429463 2026]" in
// the error log. Parsing takes the fraction of the seconds without the layout naming it.
const (
	visitMomentLayout = "02/Jan/2006:15:04:05 -0700"
	errorMomentLayout = "Mon Jan 02 15:04:05 2006"
)

// moment reads when a line was written. hasMoment is false for a line that does not say so in
// the way its log does, such as the further lines of an error that takes several.
func (kind Kind) moment(line []byte, zone *time.Location) (written time.Time, hasMoment bool) {
	_, fromBracket, isOpened := bytes.Cut(line, []byte("["))
	text, _, isClosed := bytes.Cut(fromBracket, []byte("]"))
	if !isOpened || !isClosed {
		return time.Time{}, false
	}
	layout := visitMomentLayout
	if kind == Errors {
		layout = errorMomentLayout
	}
	written, err := time.ParseInLocation(layout, string(text), zone)
	return written, err == nil
}
