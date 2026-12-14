// Package mailserver makes the files the root service writes for Exim and Dovecot: the two
// configuration files, the lookup files and texts of a domain, the lines of names and local, the
// lines of Dovecot's passwd and locked files, and the message of send_mail. Every function turns
// values into bytes, or bytes a function here made back into values. Checking the values with
// package mailrules before they come here, and writing the files, is the root service's.
//
//	configuration.go  Exim's and Dovecot's whole configuration
//	names.go          the lines of names and local
//	domain.go         the six lookup files of a domain and its text files
//	blocked.go        the pattern of blocked words
//	passwd.go         Dovecot's passwd and locked files
//	keptout.go        Exim's kept_out file
//	held.go           Exim's held file of the accounts held from sending
//	message.go        the message of send_mail
//
// A value that passed its rule holds no line break and none of the signs that mean something to
// Exim where it stands, so it is written as it is.
package mailserver

import (
	"errors"
	"strconv"
	"strings"
)

// errNotAsWritten is what a parse says of a file that holds anything this package would not
// have written.
var errNotAsWritten = errors.New("the file is not as the panel wrote it")

const lineEnd = "\n"

// joinLines makes a file of lines that each end in a line feed.
func joinLines[Line any](lines []Line, format func(Line) string) []byte {
	var content strings.Builder
	for _, line := range lines {
		content.WriteString(format(line))
	}
	return []byte(content.String())
}

// splitLines returns the lines of a file without their line feeds. A file whose last line has
// none was not written whole.
func splitLines(content []byte) ([]string, error) {
	var lines []string
	for line := range strings.Lines(string(content)) {
		text, hasLineEnd := strings.CutSuffix(line, lineEnd)
		if !hasLineEnd {
			return nil, errNotAsWritten
		}
		lines = append(lines, text)
	}
	return lines, nil
}

// parseNumber reads a number as this package writes it: decimal, without a sign or a leading zero.
func parseNumber(text string, bitSize int) (uint64, error) {
	number, err := strconv.ParseUint(text, 10, bitSize)
	if err != nil || strconv.FormatUint(number, 10) != text {
		return 0, errNotAsWritten
	}
	return number, nil
}
