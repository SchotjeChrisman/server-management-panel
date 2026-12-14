package rootservice

import (
	"bufio"
	"encoding/json/jsontext"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// This file holds read_mail_log: what the accounts sent, what bounced and the failed sign-ins to
// send, from Exim's main log on from where the last read stopped. It reads whole lines only and
// stops at the first line whose entry would not fit, answering where that line begins, so nothing
// is cut: panel-web reads again from there. The log is text from outside: only what Exim wrote
// itself is read, and a name that breaks its rule counts for nobody.

const (
	mailMainLogBefore = mailMainLog + ".1"
	maxMailLogRead    = 4194304
)

var errNegativeOffset = errors.New("the offset is a whole number from 0")

// prepareMailLogRead checks the place to read from.
func (job *job) prepareMailLogRead(fields rootapi.MailLogFields) (func() (jsontext.Value, error), error) {
	if fields.Offset < 0 {
		return nil, errNegativeOffset
	}
	return func() (jsontext.Value, error) { return job.readMailLog(fields) }, nil
}

// readMailLog reads mainlog, or first the rest of mainlog.1 when that file has the inode, from the
// offset. With inode 0 it reads nothing and answers the end of mainlog; with an inode neither file
// has, or an offset past its file's end, it reads mainlog from its start.
func (job *job) readMailLog(fields rootapi.MailLogFields) (jsontext.Value, error) {
	if err := job.checkMailServerIsInstalled(); err != nil {
		return nil, err
	}
	current, err := openLog(job.path(mailMainLog))
	if isMissing(err) {
		return marshalResult(emptyMailLog())
	}
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	defer current.file.Close()
	if fields.Inode == 0 {
		answer := emptyMailLog()
		answer.Inode, answer.Offset = current.inode, current.size
		return marshalResult(answer)
	}
	reading := &mailLogReading{room: newListRoom(), bytesLeft: maxMailLogRead, answer: emptyMailLog()}
	before, err := openLog(job.path(mailMainLogBefore))
	if err == nil {
		defer before.file.Close()
	}
	switch {
	case err == nil && before.inode == fields.Inode && before.inode != current.inode && fields.Offset <= before.size:
		if isStopped, err := reading.readFrom(before, fields.Offset); err != nil || isStopped {
			return reading.result(err)
		}
		_, err = reading.readFrom(current, 0)
		return reading.result(err)
	case fields.Inode == current.inode && fields.Offset <= current.size:
		_, err = reading.readFrom(current, fields.Offset)
		return reading.result(err)
	}
	_, err = reading.readFrom(current, 0)
	return reading.result(err)
}

func emptyMailLog() rootapi.MailLog {
	return rootapi.MailLog{Arrivals: []rootapi.MailSent{}, Bounces: []rootapi.MailBounce{}, SignInFailures: []rootapi.SignInFailure{}}
}

// openedLog is a log file with its inode and size at the moment it was opened.
type openedLog struct {
	file  *os.File
	inode uint64
	size  int64
}

func openLog(path string) (openedLog, error) {
	file, info, err := openTextFile(path)
	if err != nil {
		return openedLog{}, err
	}
	return openedLog{file: file, inode: info.Sys().(*syscall.Stat_t).Ino, size: info.Size()}, nil
}

// mailLogReading is one read of the main log: the lists so far, the bytes still to read, and
// where it stopped.
type mailLogReading struct {
	room      *listRoom
	bytesLeft int64
	answer    rootapi.MailLog
}

func (reading *mailLogReading) result(err error) (jsontext.Value, error) {
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	return marshalResult(reading.answer)
}

// readFrom reads the whole lines of the log from the offset and says whether the read stopped
// with more left: at an entry that would not fit, or at the bytes of one read. A last line without
// its line feed is still being written and is left for the next read.
func (reading *mailLogReading) readFrom(log openedLog, offset int64) (isStopped bool, err error) {
	reading.answer.Inode, reading.answer.Offset = log.inode, offset
	limited := &io.LimitedReader{R: io.NewSectionReader(log.file, offset, log.size-offset), N: reading.bytesLeft}
	lines := bufio.NewReaderSize(limited, logparse.MaxLineBytes+1)
	for {
		line, err := lines.ReadSlice('\n')
		isTooLong := errors.Is(err, bufio.ErrBufferFull)
		if err != nil && !isTooLong {
			reading.answer.HasMore = limited.N == 0
			return reading.answer.HasMore, ignoreEndOfFile(err)
		}
		lineBytes := int64(len(line))
		if isTooLong {
			skipped, err := skipLineRest(lines)
			if err != nil {
				reading.answer.HasMore = limited.N == 0
				return reading.answer.HasMore, ignoreEndOfFile(err)
			}
			lineBytes += skipped
		} else if !reading.take(strings.TrimSuffix(string(line), "\n")) {
			reading.answer.HasMore = true
			return true, nil
		}
		reading.answer.Offset += lineBytes
		reading.bytesLeft -= lineBytes
	}
}

// skipLineRest reads to the end of a line too long to be one of Exim's and says how many bytes
// that was.
func skipLineRest(lines *bufio.Reader) (int64, error) {
	var skipped int64
	for {
		rest, err := lines.ReadSlice('\n')
		skipped += int64(len(rest))
		if !errors.Is(err, bufio.ErrBufferFull) {
			return skipped, err
		}
	}
}

func ignoreEndOfFile(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// take adds the line's entry and says whether it fit; a line of no kind fits.
func (reading *mailLogReading) take(line string) bool {
	answer := &reading.answer
	if bounce, isBounce := logparse.ParseMailBounce(line, time.Local); isBounce {
		if !monitorrules.IsMessageID(bounce.Message) {
			return true
		}
		entry := rootapi.MailBounce{MomentUnix: bounce.Moment.Unix(), Message: bounce.Message}
		return addFitting(&answer.Bounces, entry, reading.room, rootapi.MaxMailLogEntries)
	}
	if arrival, isArrival := logparse.ParseMailArrival(line, time.Local); isArrival {
		key, isAccounts := accountKeyOf(arrival)
		if !isAccounts || !monitorrules.IsMessageID(arrival.Message) {
			return true
		}
		entry := rootapi.MailSent{
			MomentUnix: arrival.Moment.Unix(), Message: arrival.Message, Key: key,
			Recipients: min(arrival.Recipients, rootapi.MaxRecipientsCounted),
		}
		return addFitting(&answer.Arrivals, entry, reading.room, rootapi.MaxMailLogEntries)
	}
	if failure, isFailure := logparse.ParseSMTPSignInFailure(line, time.Local); isFailure {
		return addFitting(&answer.SignInFailures, signInFailureOf(failure), reading.room, rootapi.MaxMailLogEntries)
	}
	return true
}

// accountKeyOf is what an arrival counts for when an account sent it: the username of a mailbox
// that signed in without a domain or of a script, or the domain of a signed-in mailbox. Mail from
// outside counts for nobody.
func accountKeyOf(arrival logparse.MailArrival) (string, bool) {
	switch {
	case arrival.IsFromOutside:
		return "", false
	case arrival.Username != "":
		return arrival.Username, rootapi.ValidUsername(arrival.Username) == nil
	case len(arrival.Domains) == 1:
		return arrival.Domains[0], siterules.CheckDomain(arrival.Domains[0]) == nil
	}
	return "", false
}

// signInFailureOf keeps the typed name only by its rule.
func signInFailureOf(failure logparse.SignInFailure) rootapi.SignInFailure {
	entry := rootapi.SignInFailure{MomentMicro: failure.Moment.UnixMicro(), Address: failure.Address.Unmap().String(), Tries: failure.Tries}
	if monitorrules.IsKeptSignInName(failure.Name) {
		entry.Name = failure.Name
	}
	return entry
}

// addFitting adds the entry when its list is below the cap and its bytes fit the room, and says
// whether it did.
func addFitting[Entry any](list *[]Entry, entry Entry, room *listRoom, maxEntries int) bool {
	if len(*list) == maxEntries || !room.take(entry) {
		return false
	}
	*list = append(*list, entry)
	return true
}
