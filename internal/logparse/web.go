package logparse

import (
	"strings"
	"time"
)

// WebVisit is a line of a site's access log in Apache's combined form: when, and the bytes sent
// with headers (%O).
type WebVisit struct {
	Moment time.Time
	Bytes  int64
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
// the moment, the visitor's name among it, is never read.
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
	return WebVisit{Moment: moment, Bytes: bytes}, true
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
