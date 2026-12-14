package logparse

import "testing"

// Rule: a stat's fields are counted from the last ")", so a process name that holds spaces and
// parentheses moves no field.
func TestParseProcessStat(t *testing.T) {
	taken := map[string]ProcessStat{
		// Seen on this machine.
		"2763 (dovecot/imap) S 2701 2763 2763 0 -1 4194560 812 0 0 0 7 3 0 0 20 0 1 0 60856858 9502720 1104 18446744073709551615 1 1 0 0 0 0 0 4096 0 0 0 0 17 1 0 0 0 0 0 0 0 0 0 0 0 0 0\n": {
			Parent: 2701, Ticks: 10, Start: 60856858, ResidentPages: 1104},
		"48213 (a) R 1 (b) S 1 2 2 0 -1 0 0 0 0 0 500 25 0 0 20 0 1 0 900 1000 7 0 0 0 0": {
			Parent: 1, Ticks: 525, Start: 900, ResidentPages: 7},
		"48214 (php-fpm8.5) Z 1 2 2 0 -1 0 0 0 0 0 5 5 0 0 20 0 1 0 900 0 0 0 0 0 0": {
			HasEnded: true, Parent: 1, Ticks: 10, Start: 900},
	}
	for text, want := range taken {
		if got, isStat := ParseProcessStat(text); !isStat || got != want {
			t.Errorf("ParseProcessStat(%q) = %+v, %v; want %+v", text, got, isStat, want)
		}
	}
	refused := map[string]string{
		"no name":               "2763 S 2701 2763 2763 0 -1 4194560 812 0 0 0 7 3 0 0 20 0 1 0 60856858 9502720 1104",
		"too few fields":        "2763 (x) S 2701 2763 2763 0 -1 4194560 812 0 0 0 7 3",
		"a negative start":      "2763 (x) S 2701 2763 2763 0 -1 4194560 812 0 0 0 7 3 0 0 20 0 1 0 -5 9502720 1104",
		"no space after name":   "2763 (x)S 2701 2763 2763 0 -1 4194560 812 0 0 0 7 3 0 0 20 0 1 0 5 9502720 1104",
		"letters for the ticks": "2763 (x) S 2701 2763 2763 0 -1 4194560 812 0 0 0 a 3 0 0 20 0 1 0 5 9502720 1104",
		"nothing":               "",
	}
	for what, text := range refused {
		if got, isStat := ParseProcessStat(text); isStat {
			t.Errorf("%s: taken as %+v", what, got)
		}
	}
}

// Rule: the real uid is the first number of the line "Uid:".
func TestParseRealUid(t *testing.T) {
	uid, isUid := ParseRealUid("Name:\tbash\nUmask:\t0022\nUid:\t1000\t1001\t1002\t1003\nGid:\t1000\t1000\t1000\t1000\n")
	if !isUid || uid != 1000 {
		t.Errorf("read uid %d, %v; want 1000", uid, isUid)
	}
	for _, status := range []string{"Name:\tbash\n", "Uid:\t-1\t0\t0\t0\n", "Uid:\n", "Uid:\t4294967296\t0\t0\t0\n"} {
		if uid, isUid := ParseRealUid(status); isUid {
			t.Errorf("ParseRealUid(%q) = %d, want none", status, uid)
		}
	}
}

func TestParseWrittenBytes(t *testing.T) {
	written, isCount := ParseWrittenBytes("rchar: 2012\nwchar: 0\nread_bytes: 0\nwrite_bytes: 4096\ncancelled_write_bytes: 0\n")
	if !isCount || written != 4096 {
		t.Errorf("read %d, %v; want 4096", written, isCount)
	}
	if _, isCount := ParseWrittenBytes("rchar: 2012\n"); isCount {
		t.Error("an io without write_bytes was read")
	}
}
