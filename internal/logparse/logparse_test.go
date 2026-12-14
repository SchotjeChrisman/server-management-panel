package logparse

import (
	"strings"
	"testing"
)

// padded builds a line of exactly that length, filling the padding with the filler.
func padded(length int, filler string, build func(padding string) string) string {
	return build(strings.Repeat(filler, length-len(build(""))))
}

// Rule: a line of more than 65536 bytes is skipped by every parser; one of 65536 is read.
func TestLongLines(t *testing.T) {
	parsers := map[string]struct {
		filler string
		build  func(padding string) string
		parse  func(line string) bool
	}{
		"web visit": {"a", func(padding string) string {
			return `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 512 "-" "` + padding + `"`
		}, func(line string) bool { _, isVisit := ParseWebVisit(line); return isVisit }},
		"FTP transfer": {"a", func(padding string) string {
			return "Fri Dec 11 02:47:32 2026 0 10.0.0.146 6 /home/carol/f b _ o a " + padding + " ftp 0 * c"
		}, func(line string) bool { _, isTransfer := ParseFTPTransfer(line, serverZone); return isTransfer }},
		"mail arrival": {"a", func(padding string) string {
			return "2026-12-11 02:44:32 1tKxAB-000123-AB <= alice@host H=" + padding + " U=alice P=local S=311"
		}, func(line string) bool { _, isArrival := ParseMailArrival(line, serverZone); return isArrival }},
		"failed FTP sign-in": {"a", func(padding string) string {
			return "2026-12-11 02:46:03,077 server proftpd[3286] 10.0.0.146 (10.0.0.146[10.0.0.146]): USER web (Login failed): " + padding
		}, func(line string) bool { _, isFailure := ParseFTPSignInFailure(line, serverZone); return isFailure }},
		"accepted key": {"a", func(padding string) string {
			return "1796956946.1 host sshd-session[1]: Accepted publickey for root from 127.0.0.1 port 2 ssh2: ED25519 SHA256:uvDbb9QMrGDYFQ9/Q2xQGw33taRZByymH//aR+wmal8 " + padding
		}, func(line string) bool { _, isKey := ParseAcceptedKey(line); return isKey }},
		"Inst line": {" ", func(padding string) string {
			return "Inst tar [1] (2 Ubuntu:26.04/resolute-updates [amd64]) [libc6" + padding + "]"
		}, func(line string) bool { _, isUpdate := ParseInstLine(line); return isUpdate }},
		"df row": {"a", func(padding string) string {
			return "/dev/sda1 ext4 100 50 50 10 5 /" + padding
		}, func(line string) bool { _, isRow := ParseDFRow(line); return isRow }},
	}
	for name, parser := range parsers {
		longest := padded(MaxLineBytes, parser.filler, parser.build)
		if !parser.parse(longest) {
			t.Errorf("%s: a line of %d bytes is skipped, want it read", name, len(longest))
		}
		tooLong := padded(MaxLineBytes+1, parser.filler, parser.build)
		if parser.parse(tooLong) {
			t.Errorf("%s: a line of %d bytes is read, want it skipped", name, len(tooLong))
		}
	}
}
