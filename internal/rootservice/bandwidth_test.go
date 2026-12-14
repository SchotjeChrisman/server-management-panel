package rootservice

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json/v2"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

var bandwidthDay = time.Date(2026, time.December, 10, 0, 0, 0, 0, time.Local)

// at is a moment of the day, or of a day around it.
func at(days, hour, minute int) time.Time {
	return bandwidthDay.AddDate(0, 0, days).Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

func visitLine(moment time.Time, bytes int) string {
	return fmt.Sprintf("203.0.113.9 - - %s \"GET / HTTP/1.1\" 200 %d \"-\" \"curl/8.14\"\n", moment.Format("[02/Jan/2006:15:04:05 -0700]"), bytes)
}

func transferLine(moment time.Time, bytes int, path string) string {
	return fmt.Sprintf("%s 0 10.0.0.146 %d %s b _ o r alice1 ftp 0 * c\n", moment.Format("Mon Jan 2 15:04:05 2006"), bytes, path)
}

func arrivalLine(moment time.Time, rest string) string {
	return moment.Format("2006-01-02 15:04:05") + " 1tKxAB-000123-AB <= " + rest + "\n"
}

func gzipped(t *testing.T, text string) string {
	t.Helper()
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	if _, err := writer.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return packed.String()
}

// bandwidthLogs writes the logs of four days: the day, the day after it in the newest file and
// the day before it in the second rotated file, past which a corrupt file must stay unread.
func bandwidthLogs(t *testing.T, job *job) {
	t.Helper()
	visits := siteLogsFolderOf("example.org") + "/access.log"
	writeFile(t, job.path(visits), visitLine(at(1, 0, 5), 100)+visitLine(at(0, 23, 50), 7))
	writeFile(t, job.path(visits+".1"), visitLine(at(0, 12, 0), 10)+"not a line of the access log\n"+visitLine(at(0, 13, 0), 20))
	writeFile(t, job.path(visits+".2.gz"), gzipped(t, visitLine(at(-1, 23, 59), 1000)+visitLine(at(0, 0, 10), 30)))
	writeFile(t, job.path(visits+".3.gz"), "not gzip: a file this old is never read")
	writeFile(t, job.path(siteLogsFolderOf("example.org")+"/shop.access.log"), visitLine(at(0, 9, 0), 5))
	writeFile(t, job.path(siteLogsFolderOf("example.org")+"/Bad_Label.access.log"), visitLine(at(0, 9, 0), 500000))
	writeFile(t, job.path(siteLogsFolderOf("Not_A_Domain")+"/access.log"), visitLine(at(0, 9, 0), 600000))

	writeFile(t, job.path(ftpTransferLog), transferLine(at(0, 2, 0), 6, "/home/alice1/domains/example.org/public_html/a.txt")+
		transferLine(at(0, 3, 0), 1048576, "/home/alice1/backups/backup.tar.gz")+
		transferLine(at(0, 4, 0), 50, "/home/Bad_User/file"))
	// A rotation between two opens leaves one file under two names.
	if err := os.Link(job.path(ftpTransferLog), job.path(ftpTransferLog+".1")); err != nil {
		t.Fatal(err)
	}

	writeFile(t, job.path(mailMainLog), arrivalLine(at(-1, 23, 0), "alice@host U=alice1 P=local S=99999")+
		arrivalLine(at(0, 1, 0), "alice@host U=alice1 P=local S=311")+
		at(0, 1, 1).Format("2006-01-02 15:04:05")+" 1tKxAB-000123-AB => info <info@example.org> R=local T=local\n"+
		arrivalLine(at(0, 2, 0), "bob@outside.example H=mx.outside.example [198.51.100.7] P=esmtps S=2048 for info@example.org"))
}

func TestCountBandwidthCountsTheDayInEveryLog(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	bandwidthLogs(t, job)

	bandwidth, err := job.countBandwidth(bandwidthDay, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	want := rootapi.Bandwidth{
		Entries: []rootapi.BandwidthEntry{
			{Source: rootapi.SourceFTP, Username: alice, Domain: "", Bytes: 1048576},
			{Source: rootapi.SourceFTP, Username: alice, Domain: "example.org", Bytes: 6},
			{Source: rootapi.SourceMail, Username: "", Domain: "example.org", Bytes: 2048},
			{Source: rootapi.SourceMail, Username: alice, Domain: "", Bytes: 311},
			{Source: rootapi.SourceWeb, Username: "", Domain: "example.org", Bytes: 7 + 10 + 20 + 30 + 5},
		},
		BandwidthEnd: rootapi.BandwidthEnd{SkippedLines: 1, DroppedBytes: 50},
	}
	if !reflect.DeepEqual(bandwidth, want) {
		t.Errorf("counted\n%+v\nwant\n%+v", bandwidth, want)
	}
}

// Rule: each of four days is found across the rotated files, the newest in the log itself.
func TestCountBandwidthFindsEachOfFourDays(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	visits := siteLogsFolderOf("example.org") + "/access.log"
	writeFile(t, job.path(visits), visitLine(at(0, 23, 0), 1)+visitLine(at(1, 1, 0), 10))
	writeFile(t, job.path(visits+".1"), visitLine(at(-1, 23, 0), 100)+visitLine(at(0, 1, 0), 1000))
	writeFile(t, job.path(visits+".2.gz"), gzipped(t, visitLine(at(-2, 23, 0), 10000)+visitLine(at(-1, 1, 0), 100000)))
	writeFile(t, job.path(visits+".3.gz"), gzipped(t, visitLine(at(-2, 1, 0), 1000000)))
	wantBytes := map[int]int64{1: 10, 0: 1 + 1000, -1: 100 + 100000, -2: 10000 + 1000000}
	for days, want := range wantBytes {
		bandwidth, err := job.countBandwidth(bandwidthDay.AddDate(0, 0, days), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if len(bandwidth.Entries) != 1 || bandwidth.Entries[0].Bytes != want {
			t.Errorf("counted %+v for the day %d, want %d bytes", bandwidth.Entries, days, want)
		}
	}
}

func TestCountBandwidthLeavesOutALinkAndStopsAtTheDeadline(t *testing.T) {
	job := newJob(t, &fakeSystem{})
	writeFile(t, job.path("/etc/secret"), arrivalLine(at(0, 1, 0), "a@host U=alice1 P=local S=311"))
	if err := os.MkdirAll(filepath.Dir(job.path(mailMainLog)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(job.path("/etc/secret"), job.path(mailMainLog)); err != nil {
		t.Fatal(err)
	}
	if bandwidth, err := job.countBandwidth(bandwidthDay, time.Now()); err != nil || len(bandwidth.Entries) != 0 {
		t.Errorf("counted %+v, %v; want nothing of the file linked to", bandwidth, err)
	}

	job = newJob(t, &fakeSystem{})
	bandwidthLogs(t, job)
	if _, err := job.countBandwidth(bandwidthDay, time.Now().Add(-bandwidthRunLimit-time.Second)); err == nil {
		t.Error("counted past the deadline")
	}
}

func TestCountBandwidthCapsTheKeysOfASource(t *testing.T) {
	count := &bandwidthCount{sums: map[bandwidthKey]int64{}, keysPerSource: map[string]int{rootapi.SourceMail: maxKeysPerSource}}
	count.add(bandwidthKey{source: rootapi.SourceMail, username: alice}, 10)
	count.add(bandwidthKey{source: rootapi.SourceWeb, domain: "example.org"}, 20)
	if count.end.DroppedBytes != 10 || count.sums[bandwidthKey{source: rootapi.SourceWeb, domain: "example.org"}] != 20 {
		t.Errorf("dropped %d and counted %v, want 10 dropped and the web's key counted", count.end.DroppedBytes, count.sums)
	}
}

func TestCheckBandwidthDay(t *testing.T) {
	now := time.Date(2026, time.December, 12, 15, 0, 0, 0, time.Local)
	for _, day := range []string{"2026-12-12", "2026-12-01", "2026-11-11"} {
		if _, err := checkBandwidthDay(day, now); err != nil {
			t.Errorf("checkBandwidthDay(%q) = %v", day, err)
		}
	}
	for _, day := range []string{"2026-12-13", "2026-11-10", "2026-02-30", "2026-12-1", "20261210", "2026-12-10 ", "", "2026-12-10T00:00:00"} {
		if _, err := checkBandwidthDay(day, now); err == nil {
			t.Errorf("checkBandwidthDay(%q) took it", day)
		}
	}
}

func TestBandwidthLinesHoldAtMost500EntriesThatFitALine(t *testing.T) {
	var entries []rootapi.BandwidthEntry
	for number := range 1201 {
		entries = append(entries, rootapi.BandwidthEntry{Source: rootapi.SourceWeb, Domain: fmt.Sprintf("site%d.example", number), Bytes: 1})
	}
	long := strings.Repeat("a", 60) + "." + strings.Repeat("b", 60) + "." + strings.Repeat("c", 60) + ".example"
	for range 2000 {
		entries = append(entries, rootapi.BandwidthEntry{Source: rootapi.SourceMail, Domain: long, Bytes: 1 << 60})
	}

	parts := bandwidthLines(entries)

	total := 0
	for _, part := range parts {
		encoded, _ := json.Marshal(rootapi.Line{Bandwidth: part})
		if len(part) > rootapi.MaxBandwidthEntriesPerLine || len(encoded)+1 > rootapi.MaxLineBytes {
			t.Errorf("a line of %d entries and %d bytes", len(part), len(encoded))
		}
		total += len(part)
	}
	if total != len(entries) {
		t.Errorf("the lines hold %d entries, want %d", total, len(entries))
	}
}

// bandwidthServer serves on a socket in front of a machine with the logs of today.
func bandwidthServer(t *testing.T) (*Server, rootapi.Client) {
	t.Helper()
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := Listen(socketPath, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	server := NewServer(uint32(os.Getuid()), &fakeSystem{callerUid: uint32(os.Getuid())}, log.New(&bytes.Buffer{}, "", 0))
	server.fileRoot = newFileRoot(t)
	go server.Serve(listener)
	return server, rootapi.Client{SocketPath: socketPath}
}

func TestReadBandwidthAnswersInLinesOfEntries(t *testing.T) {
	server, client := bandwidthServer(t)
	now := time.Now()
	var visits strings.Builder
	for range 3 {
		visits.WriteString(visitLine(now, 1000))
	}
	for number := range 600 {
		writeFile(t, server.newJob().path(fmt.Sprintf("%s/site%d.example/access.log", siteLogsFolder, number)), visits.String())
	}

	bandwidth, err := client.ReadBandwidth(context.Background(), rootapi.BandwidthFields{Day: now.Format(time.DateOnly)})
	if err != nil {
		t.Fatal(err)
	}

	if len(bandwidth.Entries) != 600 || bandwidth.Entries[0].Bytes != 3000 {
		t.Errorf("read %d entries, the first %+v; want 600 of 3000 bytes", len(bandwidth.Entries), bandwidth.Entries[0])
	}
}

func TestReadBandwidthRefusesADayTooFarBackAndASecondRead(t *testing.T) {
	server, client := bandwidthServer(t)
	_, err := client.ReadBandwidth(context.Background(), rootapi.BandwidthFields{Day: time.Now().AddDate(0, 0, -40).Format(time.DateOnly)})
	if !isRefusedWith(err, rootapi.CodeInvalid) {
		t.Errorf("a day 40 days back: %v, want invalid", err)
	}

	release, err := server.takePlaceBeside(rootapi.ReadBandwidth)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	_, err = client.ReadBandwidth(context.Background(), rootapi.BandwidthFields{Day: time.Now().Format(time.DateOnly)})
	if !isRefusedWith(err, rootapi.CodeBusy) {
		t.Errorf("a second read: %v, want busy", err)
	}
}

func TestReadBandwidthSendsTheConversationOfRootapi(t *testing.T) {
	server, _ := newTestServer(t, &fakeSystem{callerUid: webUid})
	client, serverSide := connect(t)
	request, _ := json.Marshal(requestFor(t, rootapi.ReadBandwidth, rootapi.BandwidthFields{Day: time.Now().Format(time.DateOnly)}))
	go client.Write(append(request, '\n'))
	go server.handle(serverSide)

	reader := bufio.NewReader(client)
	var lines []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		lines = append(lines, strings.TrimSuffix(line, "\n"))
	}

	want := []string{`{"ok":true}`, `{"ok":true,"result":{"skipped_lines":0,"dropped_bytes":0},"end":true}`}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("sent\n%q\nwant\n%q", lines, want)
	}
}
