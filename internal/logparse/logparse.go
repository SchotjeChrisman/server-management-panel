// Package logparse holds pure functions from one line of a log or of a program's output to its
// values: a web visit, an FTP transfer, a mail arrival and a bounce, a failed FTP, SSH, mailbox
// or SMTP sign-in, an accepted SSH key, a waiting update of apt, a row of df, the blocks of
// systemctl show, a process's stat, status and io, Exim's queue and a message's own log, a line of
// the journal, smartctl's report of a disk, Apache's status answer and its limit of workers, and
// the machine's counters in /proc/stat, /proc/diskstats and /proc/meminfo. The root service and the look of panel-web read with them;
// it uses nothing of the panel.
//
// Every line is text from outside: what visitors, FTP clients, senders and accounts typed stands
// in it. Each function reads only the fields the server wrote itself and takes a line that does
// not fit its form as no line at all. Names a line holds (a username, a domain, a login) come back
// as the line has them, and the caller checks them by their rules.
package logparse

import (
	"strconv"
	"strings"
)

// MaxLineBytes is the longest line any of the functions takes; a longer one is skipped.
const MaxLineBytes = 65536

const (
	digits         = "0123456789"
	maxCountDigits = 18
)

func isTooLong(line string) bool {
	return len(line) > MaxLineBytes
}

func hasOnly(text, allowed string) bool {
	return !strings.ContainsFunc(text, func(character rune) bool { return !strings.ContainsRune(allowed, character) })
}

// parseCount reads a count of bytes: 1 to 18 digits, so it fits an int64 without a check.
func parseCount(text string) (int64, bool) {
	if text == "" || len(text) > maxCountDigits || !hasOnly(text, digits) {
		return 0, false
	}
	count, err := strconv.ParseInt(text, 10, 64)
	return count, err == nil
}

// splitAtSpaces splits a line at runs of spaces, as programs that pad their columns write them.
func splitAtSpaces(line string) []string {
	return strings.FieldsFunc(line, func(character rune) bool { return character == ' ' })
}
