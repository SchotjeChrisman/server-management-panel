package logparse

import (
	"strconv"
	"strings"
	"time"
)

// WebVisit is a line of a site's access log in Apache's combined form or in the panel's form,
// which adds the microseconds the answer took (%D) as the last field: when, the status, the bytes
// sent with headers (%O), and the microseconds, 0 for a line of the combined form.
type WebVisit struct {
	Moment       time.Time
	Status       int
	Bytes        int64
	Microseconds int64
}

const (
	// webMomentLayout is Apache's %t, 28 bytes: [10/Dec/2026:11:42:07 +0100].
	webMomentLayout = "[02/Jan/2006:15:04:05 -0700]"
	webMomentBytes  = len(webMomentLayout)
	statusDigits    = 3
)

// ParseWebVisit reads a line of an access log. The first quote without an odd run of backslashes
// before it opens the request: Apache escapes a quote in what a visitor sent, so that one is the
// server's own. The 28 bytes before the space in front of it are the moment, and after the
// request's closing quote come a space, the status, a space and the bytes. What stands before
// the moment, the visitor's name among it, is never read. The microseconds are the digits after
// the last space of a line that ends in a quote of the server's own, a space and digits: Apache
// escapes every quote a visitor sent, so no browser name can end the line so.
func ParseWebVisit(line string) (WebVisit, bool) {
	if isTooLong(line) {
		return WebVisit{}, false
	}
	opening := unescapedQuote(line, 0)
	momentEnd := opening - 1
	if momentEnd < webMomentBytes || line[momentEnd] != ' ' {
		return WebVisit{}, false
	}
	moment, err := time.Parse(webMomentLayout, line[momentEnd-webMomentBytes:momentEnd])
	if err != nil {
		return WebVisit{}, false
	}
	closing := unescapedQuote(line, opening+1)
	if closing < 0 {
		return WebVisit{}, false
	}
	fields := strings.SplitN(line[closing+1:], " ", 4)
	if len(fields) < 3 || fields[0] != "" || len(fields[1]) != statusDigits || !hasOnly(fields[1], digits) {
		return WebVisit{}, false
	}
	bytes, isCount := parseCount(fields[2])
	if !isCount {
		return WebVisit{}, false
	}
	// Three digits checked above always parse.
	status, _ := strconv.Atoi(fields[1])
	return WebVisit{Moment: moment, Status: status, Bytes: bytes, Microseconds: answerMicroseconds(line)}, true
}

// answerMicroseconds returns the last field of a line in the panel's form, or 0 for a line of
// the combined form.
func answerMicroseconds(line string) int64 {
	lastSpace := strings.LastIndexByte(line, ' ')
	quoteBefore := lastSpace - 1
	if quoteBefore < 0 || line[quoteBefore] != '"' || backslashesBefore(line, quoteBefore)%2 != 0 {
		return 0
	}
	microseconds, isCount := parseCount(line[lastSpace+1:])
	if !isCount {
		return 0
	}
	return microseconds
}

// unescapedQuote returns the index of the first quote at or after from that has an even run of
// backslashes (none included) before it, or -1.
func unescapedQuote(line string, from int) int {
	for index := from; index < len(line); index++ {
		if line[index] == '"' && backslashesBefore(line, index)%2 == 0 {
			return index
		}
	}
	return -1
}

func backslashesBefore(line string, index int) int {
	count := 0
	for index > 0 && line[index-1] == '\\' {
		count++
		index--
	}
	return count
}
