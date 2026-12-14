package rootservice

import (
	"cmp"
	"compress/gzip"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// This file holds read_bandwidth: the bytes of one day in the logs of the web, FTP and mail, per
// source and key. Every line counts for the day its own moment names. A log is read with its
// rotated files, newest first, and no further back than the first file whose first moment is
// before the day, since older files hold nothing of it. The files of one log are all opened
// before the first is read, and a file reached under two names is read once, so a rotation while
// the count reads neither doubles nor drops lines. The logs are text from outside: only the
// fields the servers wrote themselves are read, and a key that breaks its rule counts for nobody.

const (
	bandwidthRunLimit    = 1800 * time.Second
	maxBandwidthDaysBack = 31
	maxUnpackedLogBytes  = 1073741824
	maxRotatedLogNumber  = 99
	maxKeysPerSource     = 20000
	ftpTransferLog       = "/var/log/proftpd/xferlog"
	mailMainLog          = "/var/log/exim4/mainlog"
	visitsLogName        = "access.log"
	// A subdomain's site writes <label>.access.log beside the domain's own.
	visitsLogSuffix   = "." + visitsLogName
	compressedLogEnd  = ".gz"
	firstRotatedLog   = ".1"
	firstCompressedAt = 2
	// bandwidthLineRoom is what one line of entries may take, the rest of the line's JSON and its
	// line feed set aside.
	bandwidthLineRoom = rootapi.MaxLineBytes - 64
)

var (
	errNoBandwidthDay   = fmt.Errorf("the day is a date as 2026-12-10, not after today and at most %d days back", maxBandwidthDaysBack)
	errBandwidthTooLong = fmt.Errorf("the logs were not read within %s", bandwidthRunLimit)
)

// bandwidthKey is what bytes are summed under.
type bandwidthKey struct {
	source, username, domain string
}

// bandwidthCount sums the bytes of one day.
type bandwidthCount struct {
	dayStart, dayEnd time.Time
	deadline         time.Time
	sums             map[bandwidthKey]int64
	keysPerSource    map[string]int
	end              rootapi.BandwidthEnd
}

// lineCounter counts one line of a log when it is of the day, and returns the line's moment.
type lineCounter func(count *bandwidthCount, line string) (moment time.Time, hasMoment bool)

// serveReadBandwidth checks the day under the one-operation lock, then counts in its place
// beside the other operations and sends what it counted as the conversation in rootapi says.
func (server *Server) serveReadBandwidth(conn *net.UnixConn, request rootapi.Request) rootapi.Answer {
	job := server.newJob()
	now := time.Now()
	var dayStart time.Time
	var err error
	server.alone(func() { dayStart, err = checkBandwidthRequest(request, now) })
	if err != nil {
		return server.answerOf(job, request, nil, err)
	}
	release, err := server.takePlaceBeside(rootapi.ReadBandwidth)
	if err != nil {
		return server.answerOf(job, request, nil, err)
	}
	defer release()
	lines := rootapi.NewLines(conn, conn)
	if err := server.writeLine(conn, lines, rootapi.Answer{OK: true}); err != nil {
		return server.answerOf(job, request, nil, errClientGone)
	}
	bandwidth, err := job.countBandwidth(dayStart, now)
	if err != nil {
		return server.answerOf(job, request, nil, failedUnlessCoded(err))
	}
	for _, part := range bandwidthLines(bandwidth.Entries) {
		if err := server.writeLine(conn, lines, rootapi.Line{Bandwidth: part}); err != nil {
			return server.answerOf(job, request, nil, errClientGone)
		}
	}
	result, err := marshalResult(bandwidth.BandwidthEnd)
	answer := server.answerOf(job, request, result, err)
	answer.End = answer.OK
	return answer
}

func (server *Server) writeLine(conn *net.UnixConn, lines *rootapi.Lines, value any) error {
	conn.SetWriteDeadline(time.Now().Add(server.requestTimeout))
	return lines.Write(value)
}

func checkBandwidthRequest(request rootapi.Request, now time.Time) (time.Time, error) {
	fields, err := readFields[rootapi.BandwidthFields](request.Fields)
	if err != nil {
		return time.Time{}, withCode(rootapi.CodeInvalid, err)
	}
	dayStart, err := checkBandwidthDay(fields.Day, now)
	if err != nil {
		return time.Time{}, withCode(rootapi.CodeInvalid, err)
	}
	return dayStart, nil
}

// checkBandwidthDay takes a real date, not after today and at most 31 days back, in the server's
// time zone, and returns the moment it starts.
func checkBandwidthDay(day string, now time.Time) (time.Time, error) {
	dayStart, err := time.ParseInLocation(time.DateOnly, day, time.Local)
	if err != nil || dayStart.Format(time.DateOnly) != day {
		return time.Time{}, errNoBandwidthDay
	}
	now = now.In(time.Local)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	if dayStart.After(today) || dayStart.Before(today.AddDate(0, 0, -maxBandwidthDaysBack)) {
		return time.Time{}, errNoBandwidthDay
	}
	return dayStart, nil
}

// bandwidthLines cuts the entries into lines of at most 500 that each fit a line.
func bandwidthLines(entries []rootapi.BandwidthEntry) [][]rootapi.BandwidthEntry {
	var parts [][]rootapi.BandwidthEntry
	start, room := 0, bandwidthLineRoom
	for index, entry := range entries {
		encoded, _ := json.Marshal(entry)
		// One more byte for the comma between two entries.
		if index > start && (index-start == rootapi.MaxBandwidthEntriesPerLine || len(encoded)+1 > room) {
			parts = append(parts, entries[start:index])
			start, room = index, bandwidthLineRoom
		}
		room -= len(encoded) + 1
	}
	if start < len(entries) {
		parts = append(parts, entries[start:])
	}
	return parts
}

// countBandwidth reads the three logs for the day that starts at dayStart.
func (job *job) countBandwidth(dayStart, now time.Time) (rootapi.Bandwidth, error) {
	count := &bandwidthCount{
		dayStart: dayStart, dayEnd: dayStart.AddDate(0, 0, 1), deadline: now.Add(bandwidthRunLimit),
		sums: map[bandwidthKey]int64{}, keysPerSource: map[string]int{},
	}
	visitLogs, err := job.visitLogs()
	if err != nil {
		return rootapi.Bandwidth{}, err
	}
	for _, visitLog := range visitLogs {
		if err := job.readRotatedLog(count, visitLog.base, visitCounter(visitLog.domain)); err != nil {
			return rootapi.Bandwidth{}, err
		}
	}
	if err := job.readRotatedLog(count, ftpTransferLog, (*bandwidthCount).countTransfer); err != nil {
		return rootapi.Bandwidth{}, err
	}
	if err := job.readRotatedLog(count, mailMainLog, (*bandwidthCount).countArrival); err != nil {
		return rootapi.Bandwidth{}, err
	}
	return count.bandwidth(), nil
}

// visitLog is an access log of a domain's sites.
type visitLog struct {
	domain string
	base   string
}

// visitLogs lists the access logs in the folders of the sites' logs whose names follow the domain
// rule: the domain's own and its subdomains'.
func (job *job) visitLogs() ([]visitLog, error) {
	folders, err := os.ReadDir(job.path(siteLogsFolder))
	if isMissing(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var logs []visitLog
	for _, folder := range folders {
		if !folder.IsDir() || siterules.CheckDomain(folder.Name()) != nil {
			continue
		}
		files, err := os.ReadDir(job.path(siteLogsFolderOf(folder.Name())))
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			if isVisitLogName(file.Name()) {
				logs = append(logs, visitLog{domain: folder.Name(), base: siteLogsFolderOf(folder.Name()) + "/" + file.Name()})
			}
		}
	}
	return logs, nil
}

func isVisitLogName(name string) bool {
	if name == visitsLogName {
		return true
	}
	label, isSubdomainLog := strings.CutSuffix(name, visitsLogSuffix)
	return isSubdomainLog && siterules.CheckSubdomainLabel(label) == nil
}

// rotatedLogFile is one file of a log: the log itself or one of its rotations.
type rotatedLogFile struct {
	name         string
	file         *os.File
	isCompressed bool
}

// readRotatedLog reads the log and its rotated files, newest first, as far back as the day needs.
func (job *job) readRotatedLog(count *bandwidthCount, base string, counter lineCounter) error {
	files := job.openRotatedLog(base)
	defer func() {
		for _, file := range files {
			file.file.Close()
		}
	}()
	for _, file := range files {
		firstMoment, hasMoment, err := job.readLogFile(count, file, counter)
		if err != nil {
			return err
		}
		if hasMoment && firstMoment.Before(count.dayStart) {
			return nil
		}
	}
	return nil
}

// openRotatedLog opens the log, then the same name with .1, then with .2.gz up to .99.gz, those
// that are there, each once. A name that is not a regular file is left out and named.
func (job *job) openRotatedLog(base string) []rotatedLogFile {
	names := []string{base, base + firstRotatedLog}
	for number := firstCompressedAt; number <= maxRotatedLogNumber; number++ {
		names = append(names, base+"."+strconv.Itoa(number)+compressedLogEnd)
	}
	var files []rotatedLogFile
	isOpened := map[[2]uint64]bool{}
	for _, name := range names {
		file, info, err := openTextFile(job.path(name))
		if isMissing(err) {
			continue
		}
		if err != nil {
			job.say("left %s out: %v", name, err)
			continue
		}
		status := info.Sys().(*syscall.Stat_t)
		inode := [2]uint64{status.Dev, status.Ino}
		if isOpened[inode] {
			file.Close()
			continue
		}
		isOpened[inode] = true
		files = append(files, rotatedLogFile{name: name, file: file, isCompressed: strings.HasSuffix(name, compressedLogEnd)})
	}
	return files
}

// readLogFile counts every line of the file and returns the first moment in it. A compressed
// file is read up to its bound of unpacked bytes.
func (job *job) readLogFile(count *bandwidthCount, file rotatedLogFile, counter lineCounter) (time.Time, bool, error) {
	var reader io.Reader = file.file
	var unpacked *io.LimitedReader
	if file.isCompressed {
		unpacker, err := gzip.NewReader(file.file)
		if err != nil {
			return time.Time{}, false, fmt.Errorf("%s: %w", file.name, err)
		}
		defer unpacker.Close()
		unpacked = &io.LimitedReader{R: unpacker, N: maxUnpackedLogBytes}
		reader = unpacked
	}
	var firstMoment time.Time
	hasMoment := false
	err := eachLine(reader, logparse.MaxLineBytes, func(line string) error {
		if time.Now().After(count.deadline) {
			return errBandwidthTooLong
		}
		moment, lineHasMoment := counter(count, line)
		if lineHasMoment && !hasMoment {
			firstMoment, hasMoment = moment, true
		}
		return nil
	}, func() { count.end.SkippedLines++ })
	if err != nil && !errors.Is(err, errBandwidthTooLong) {
		err = fmt.Errorf("%s: %w", file.name, err)
	}
	if unpacked != nil && unpacked.N == 0 {
		job.say("read only the first %d unpacked bytes of %s", maxUnpackedLogBytes, file.name)
	}
	return firstMoment, hasMoment, err
}

func (count *bandwidthCount) isOfDay(moment time.Time) bool {
	return !moment.Before(count.dayStart) && moment.Before(count.dayEnd)
}

// add sums the bytes under the key; past a source's cap of keys they count as dropped.
func (count *bandwidthCount) add(key bandwidthKey, bytes int64) {
	_, isCounted := count.sums[key]
	if !isCounted && count.keysPerSource[key.source] == maxKeysPerSource {
		count.end.DroppedBytes += bytes
		return
	}
	if !isCounted {
		count.keysPerSource[key.source]++
	}
	count.sums[key] += bytes
}

// visitCounter counts a line of a domain's access log for the domain.
func visitCounter(domain string) lineCounter {
	return func(count *bandwidthCount, line string) (time.Time, bool) {
		visit, isVisit := logparse.ParseWebVisit(line)
		if !isVisit {
			count.end.SkippedLines++
			return time.Time{}, false
		}
		if count.isOfDay(visit.Moment) {
			count.add(bandwidthKey{source: rootapi.SourceWeb, domain: domain}, visit.Bytes)
		}
		return visit.Moment, true
	}
}

// countTransfer counts a line of the transfer log for the account whose home the file lies in
// and, when it lies in a domain's folder, for that domain.
func (count *bandwidthCount) countTransfer(line string) (time.Time, bool) {
	transfer, isTransfer := logparse.ParseFTPTransfer(line, time.Local)
	if !isTransfer {
		count.end.SkippedLines++
		return time.Time{}, false
	}
	if count.isOfDay(transfer.Moment) {
		domain := transfer.DomainName
		if siterules.CheckDomain(domain) != nil {
			domain = ""
		}
		key := bandwidthKey{source: rootapi.SourceFTP, username: transfer.HomeName, domain: domain}
		count.addValid(rootapi.ValidUsername(transfer.HomeName), key, transfer.Bytes)
	}
	return transfer.Moment, true
}

// countArrival counts a message Exim took in for whom it counts. Every line of the main log has
// a moment; most are no arrival and count for nothing.
func (count *bandwidthCount) countArrival(line string) (time.Time, bool) {
	moment, hasMoment := logparse.LineMoment(line, logparse.LeadingMoment, time.Local)
	if !hasMoment || !count.isOfDay(moment) {
		return moment, hasMoment
	}
	arrival, isArrival := logparse.ParseMailArrival(line, time.Local)
	if !isArrival {
		return moment, true
	}
	if arrival.Username != "" {
		count.addValid(rootapi.ValidUsername(arrival.Username), bandwidthKey{source: rootapi.SourceMail, username: arrival.Username}, arrival.Bytes)
	}
	for _, domain := range arrival.Domains {
		count.addValid(siterules.CheckDomain(domain), bandwidthKey{source: rootapi.SourceMail, domain: domain}, arrival.Bytes)
	}
	return moment, true
}

// addValid adds the bytes under a key that passed its rule, and counts them as dropped otherwise.
func (count *bandwidthCount) addValid(ruleErr error, key bandwidthKey, bytes int64) {
	if ruleErr != nil {
		count.end.DroppedBytes += bytes
		return
	}
	count.add(key, bytes)
}

// bandwidth is what was counted, in the order of source, username and domain.
func (count *bandwidthCount) bandwidth() rootapi.Bandwidth {
	bandwidth := rootapi.Bandwidth{Entries: []rootapi.BandwidthEntry{}, BandwidthEnd: count.end}
	for key, bytes := range count.sums {
		bandwidth.Entries = append(bandwidth.Entries, rootapi.BandwidthEntry{Source: key.source, Username: key.username, Domain: key.domain, Bytes: bytes})
	}
	slices.SortFunc(bandwidth.Entries, func(one, other rootapi.BandwidthEntry) int {
		return cmp.Or(cmp.Compare(one.Source, other.Source), cmp.Compare(one.Username, other.Username), cmp.Compare(one.Domain, other.Domain))
	})
	return bandwidth
}
