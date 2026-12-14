package sitelogs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const testDomain = "example.org"

// The plan's numbers, written out here so that a changed constant fails a test.
const (
	bytesRead     = 1048576
	linesShown    = 500
	lineBytesKept = 2000
)

// amsterdam is one hour ahead of UTC in December: the zone the test server writes in.
var amsterdam = time.FixedZone("CET", 3600)

// folderWith returns the log folder of a server whose one domain has these files.
func folderWith(t *testing.T, files map[string]string) Folder {
	t.Helper()
	folder := Folder{Path: t.TempDir(), Zone: amsterdam}
	if err := os.Mkdir(folder.of(testDomain), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(folder.of(testDomain), name), []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

func tailOf(t *testing.T, folder Folder, log Log, filter Filter) []string {
	t.Helper()
	lines, err := folder.Tail(log, filter)
	if err != nil {
		t.Fatal(err)
	}
	return lines
}

func wantLines(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

// Rule: the moment of a line is read from "[10/Dec/2026:11:42:07 +0100]" in the access log
// and from "[Thu Dec 10 19:33:27.429463 2026]", in the server's zone, in the error log. A time
// choice keeps the lines from its moment on; a line without a moment is shown under Everything
// only.
func TestTailKeepsTheLinesInsideTheTimeChoice(t *testing.T) {
	const (
		early    = `203.0.113.77 - - [10/Dec/2026:10:42:06 +0100] "GET /early HTTP/1.1" 200 18342 "-" "curl"`
		onTime   = `203.0.113.77 - - [10/Dec/2026:10:42:07 +0100] "GET /on-time HTTP/1.1" 200 9120 "-" "curl"`
		otherway = `203.0.113.77 - - [10/Dec/2026:09:50:00 +0000] "GET /other-zone HTTP/1.1" 200 1 "-" "curl"`
		noMoment = `a line that says nothing about when`
		badDate  = `203.0.113.77 - - [10/Dec/2026 10:59:00] "GET /bad HTTP/1.1" 200 1 "-" "curl"`

		earlyError   = `[Thu Dec 10 10:42:06.999999 2026] [proxy_fcgi:error] [pid 12:tid 34] [client 203.0.113.77:5544] AH01071: Got error 'PHP message: early'`
		onTimeError  = `[Thu Dec 10 10:42:07.429463 2026] [core:error] [pid 12:tid 34] [client 203.0.113.77:5544] AH00037: on time`
		firstOfMonth = `[Tue Dec 01 10:42:07.000001 2026] [core:error] [pid 12] the first of the month`
		secondLine   = `  the second line of an error that takes two`
	)
	folder := folderWith(t, map[string]string{
		"access.log": strings.Join([]string{early, onTime, otherway, noMoment, badDate}, "\n") + "\n",
		"error.log":  strings.Join([]string{firstOfMonth, earlyError, onTimeError, secondLine}, "\n") + "\n",
	})
	// 10:42:07 in Amsterdam, said in UTC: the choice is a moment, whatever zone it is told in.
	since := Filter{Since: time.Date(2026, time.December, 10, 9, 42, 7, 0, time.UTC)}
	visits, errorLog := Log{Domain: testDomain, Kind: Visits}, Log{Domain: testDomain, Kind: Errors}

	wantLines(t, "visits since 10:42:07", tailOf(t, folder, visits, since), onTime, otherway)
	wantLines(t, "every visit", tailOf(t, folder, visits, Filter{}), early, onTime, otherway, noMoment, badDate)
	wantLines(t, "errors since 10:42:07", tailOf(t, folder, errorLog, since), onTimeError)
	wantLines(t, "every error", tailOf(t, folder, errorLog, Filter{}), firstOfMonth, earlyError, onTimeError, secondLine)

	fromTheFirst := Filter{Since: time.Date(2026, time.December, 1, 10, 42, 7, 0, amsterdam)}
	wantLines(t, "errors since the first of the month", tailOf(t, folder, errorLog, fromTheFirst), firstOfMonth, earlyError, onTimeError)
	folder.Path = filepath.Join(folder.Path, "nowhere")
	wantLines(t, "a domain without a log folder", tailOf(t, folder, visits, Filter{}))
}

// Rule: the typed text keeps the lines that contain it, ASCII letters without case and every
// other byte as it is. The domain's log and a subdomain's are files of their own, and a log
// that is not there yet has no lines.
func TestTailKeepsTheLinesThatContainTheText(t *testing.T) {
	folder := folderWith(t, map[string]string{
		"access.log":      "GET /WP-Login.php\nGET /feed/\nGET /caf\xc3\xa9\nGET /CAF\xc3\x89\n",
		"shop.access.log": "GET /basket\n",
		"shop.error.log":  "the shop failed\n",
	})
	visits := Log{Domain: testDomain, Kind: Visits}
	wantLines(t, "wp-login", tailOf(t, folder, visits, Filter{Contains: "wp-LOGIN"}), "GET /WP-Login.php")
	wantLines(t, "a text no line holds", tailOf(t, folder, visits, Filter{Contains: "basket"}))
	wantLines(t, "letters outside ASCII keep their case", tailOf(t, folder, visits, Filter{Contains: "CAFé"}), "GET /café")
	wantLines(t, "the subdomain's visits", tailOf(t, folder, Log{Domain: testDomain, Subdomain: "shop", Kind: Visits}, Filter{}), "GET /basket")
	wantLines(t, "the subdomain's errors", tailOf(t, folder, Log{Domain: testDomain, Subdomain: "shop", Kind: Errors}, Filter{}), "the shop failed")
	wantLines(t, "a log that is not there yet", tailOf(t, folder, Log{Domain: testDomain, Kind: Errors}, Filter{}))
	wantLines(t, "a subdomain without logs", tailOf(t, folder, Log{Domain: testDomain, Subdomain: "docs", Kind: Visits}, Filter{}))
}

// Rule: the last 500 lines that pass are shown, oldest first.
func TestTailShowsTheLastLines(t *testing.T) {
	var log strings.Builder
	for number := 1; number <= linesShown+20; number++ {
		fmt.Fprintf(&log, "line %d odd=%t\n", number, number%2 == 1)
	}
	folder := folderWith(t, map[string]string{"access.log": log.String()})
	visits := Log{Domain: testDomain, Kind: Visits}

	lines := tailOf(t, folder, visits, Filter{})
	if len(lines) != 500 || lines[0] != "line 21 odd=true" || lines[499] != "line 520 odd=false" {
		t.Errorf("of 520 lines %d are shown, from %q to %q; want the last 500", len(lines), lines[0], lines[len(lines)-1])
	}
	// The filter comes first: 260 odd lines are fewer than the 500 shown.
	odd := tailOf(t, folder, visits, Filter{Contains: "odd=true"})
	if len(odd) != 260 || odd[0] != "line 1 odd=true" {
		t.Errorf("of 260 lines that pass %d are shown, from %q", len(odd), odd[0])
	}
}

// Rule: at most the last 1048576 bytes of the file are read, and the line the read begins in
// the middle of is dropped.
func TestTailDropsTheLineItBeginsInTheMiddleOf(t *testing.T) {
	const last = "the last line"
	// The cut falls 100 bytes before the end of the long line.
	longLine := strings.Repeat("x", bytesRead)
	afterCut := strings.Repeat("y", bytesRead-100-len("\n"+last+"\n")) // no newline: one line with the x's
	folder := folderWith(t, map[string]string{
		"access.log": "the first line\n" + longLine + afterCut + "\n" + last + "\n",
		"error.log":  strings.Repeat("z", bytesRead+1),
	})
	wantLines(t, "a log longer than is read", tailOf(t, folder, Log{Domain: testDomain, Kind: Visits}, Filter{}), last)
	wantLines(t, "a log that is one line longer than is read", tailOf(t, folder, Log{Domain: testDomain, Kind: Errors}, Filter{}))

	whole := strings.Repeat("a", bytesRead-len("\n"))
	folder = folderWith(t, map[string]string{"access.log": whole + "\n"})
	lines := tailOf(t, folder, Log{Domain: testDomain, Kind: Visits}, Filter{})
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "aaa") {
		t.Errorf("a log of exactly the bytes that are read lost its first line: %d lines", len(lines))
	}
}

// Rule: a line is cut at 2000 bytes, and bytes that are not UTF-8 are replaced.
func TestTailCutsLongLinesAndReplacesWhatIsNoUTF8(t *testing.T) {
	folder := folderWith(t, map[string]string{
		"access.log": strings.Repeat("a", lineBytesKept+1) + "\n" +
			strings.Repeat("b", lineBytesKept-1) + "é\n" + // the cut falls inside the two bytes of é
			"GET /\xff\xfe<script>\n" +
			"short\r\n",
	})
	lines := tailOf(t, folder, Log{Domain: testDomain, Kind: Visits}, Filter{})
	wantLines(t, "long and broken lines", lines,
		strings.Repeat("a", 2000),
		strings.Repeat("b", 1999)+"\uFFFD",
		"GET /\uFFFD<script>",
		"short",
	)
	// The text is looked for in the line as it was written, not in what is shown of it.
	wantLines(t, "a text behind the cut", tailOf(t, folder, Log{Domain: testDomain, Kind: Visits}, Filter{Contains: "é"}), strings.Repeat("b", 1999)+"\uFFFD")
}

// Rule: the backups of a domain are the regular files in its log folder named access.log,
// error.log, <label>.access.log or <label>.error.log, then ".<1 to 99>" and optionally ".gz".
func TestBackupsListsTheRotatedLogs(t *testing.T) {
	listed := []string{"access.log.1", "access.log.2.gz", "error.log.99.gz", "shop.access.log.10", "my-shop.error.log.3.gz"}
	notListed := []string{
		"access.log", "error.log", "shop.access.log", "access.log.0", "access.log.01", "access.log.100", "access.log.1.bz2",
		"access.log.1.gz.gz", "access.log.gz", "other.log.1", "access.log.1~", ".access.log.1", "-shop.access.log.1",
		"Shop.access.log.1", "a.b.access.log.1", "access.log.1.previous", "error.log.2.gz ",
	}
	files := map[string]string{}
	for _, name := range append(slices.Clone(listed), notListed...) {
		files[name] = "content of " + name
	}
	folder := folderWith(t, files)
	// What is no regular file is no backup, whatever it is called.
	if err := os.Mkdir(filepath.Join(folder.of(testDomain), "access.log.5"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(folder.of(testDomain), "error.log.4")); err != nil {
		t.Fatal(err)
	}

	backups, err := folder.Backups(testDomain)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, backup := range backups {
		names = append(names, backup.Name)
		if want := int64(len("content of " + backup.Name)); backup.Bytes != want {
			t.Errorf("%s is listed with %d bytes, want %d", backup.Name, backup.Bytes, want)
		}
		if time.Since(backup.Rotated) > time.Minute {
			t.Errorf("%s is listed as rotated at %s, want just now", backup.Name, backup.Rotated)
		}
	}
	slices.Sort(listed)
	wantLines(t, "the backups", names, listed...)

	if none, err := folder.Backups("no-logs.example.org"); err != nil || len(none) != 0 {
		t.Errorf("a domain without a log folder has the backups %v and the error %v", none, err)
	}
}

// Rule: a backup is opened only under a name the list of that domain holds.
func TestOpenBackupTakesOnlyAListedName(t *testing.T) {
	folder := folderWith(t, map[string]string{"access.log.1": "rotated visits", "access.log": "visits", "notes.txt": "notes"})
	if err := os.Mkdir(folder.of("other.example.org"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder.of("other.example.org"), "error.log.1"), []byte("of another domain"), 0o640); err != nil {
		t.Fatal(err)
	}

	file, backup, err := folder.OpenBackup(testDomain, "access.log.1")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil || string(content) != "rotated visits" || backup.Name != "access.log.1" || backup.Bytes != int64(len(content)) {
		t.Errorf("the backup was opened as %+v with the content %q and the error %v", backup, content, err)
	}

	for _, name := range []string{
		"access.log", "notes.txt", "error.log.1", "../other.example.org/error.log.1", "access.log.1/", "./access.log.1",
		"/etc/passwd", "", "access.log.2",
	} {
		if file, _, err := folder.OpenBackup(testDomain, name); !errors.Is(err, ErrNotListed) {
			t.Errorf("the name %q was answered with %v, want ErrNotListed", name, err)
			if err == nil {
				file.Close()
			}
		}
	}
}
