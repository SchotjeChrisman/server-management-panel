package rootservice

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// This file holds read_sign_ins: the failed sign-ins of the SSH server and of the mailboxes, and
// the mailboxes' sign-ins that succeeded, from the journal after a moment. The moment is the one
// value of the request that reaches the command line, as digits. A read stops before a moment
// whose lines would not all fit, never between two lines of the same moment, so the next read,
// which drops every line not later than the last one taken, misses nothing.

const (
	signInsLimit = 20 * time.Second
	// The patterns are one fixed argument per service; an all-lowercase pattern ignores case.
	sshSignInsPattern     = "--grep=^(Failed password for |Connection closed by |Disconnected from )"
	mailboxSignInsPattern = "--grep=(auth failed, |logged in: user=)"
	microsecondsPerSecond = 1000000
)

var errNoSignInsService = errors.New("the service is ssh or mailboxes, and since a whole number from 0")

// signInsServices are the services read_sign_ins reads, with their unit and pattern.
var signInsServices = map[string]struct{ unit, pattern string }{
	rootapi.SignInsOfSSH:       {sshServerUnit, sshSignInsPattern},
	rootapi.SignInsOfMailboxes: {dovecotUnit, mailboxSignInsPattern},
}

// prepareSignInsRead checks the service and the moment.
func (job *job) prepareSignInsRead(fields rootapi.SignInsFields) (func() (jsontext.Value, error), error) {
	service, isKnown := signInsServices[fields.Service]
	if !isKnown || fields.SinceMicro < 0 {
		return nil, errNoSignInsService
	}
	return func() (jsontext.Value, error) {
		if err := job.checkSignInsServiceIsInstalled(fields.Service); err != nil {
			return nil, err
		}
		journal, isCut, err := job.readSignInJournal(service.unit, service.pattern, fields.SinceMicro)
		if err != nil {
			return nil, err
		}
		signIns, err := signInsOf(journal, isCut, fields.Service, fields.SinceMicro)
		if err != nil {
			return nil, withCode(rootapi.CodeFailed, err)
		}
		return marshalResult(signIns)
	}, nil
}

func (job *job) checkSignInsServiceIsInstalled(service string) error {
	if service == rootapi.SignInsOfSSH {
		return job.checkSSHServerIsInstalled()
	}
	return job.checkMailServerIsInstalled()
}

// readSignInJournal runs journalctl. It exits 1 when its pattern matches nothing, so its exit is
// not trusted: what it printed judges, and only a journalctl that could not run or was stopped
// fails the read. Of a longer output the first whole lines are read, and the rest is left.
func (job *job) readSignInJournal(unit, pattern string, sinceMicro int64) (journal []byte, isCut bool, err error) {
	output, err := job.system.Run(Command{Program: journalctlProgram, Arguments: []string{
		"--unit=" + unit, "--since=@" + strconv.FormatInt(sinceMicro/microsecondsPerSecond, 10), "--output=json",
		"--output-fields=MESSAGE", "--no-pager", "--quiet", pattern,
	}, Timeout: signInsLimit})
	if _, hasEnded := exitStatus(err); err != nil && !hasEnded {
		job.say("journalctl: %v", err)
		return nil, false, withCode(rootapi.CodeFailed, err)
	}
	if len(output) <= maxJournalBytes {
		return output, false, nil
	}
	output = output[:maxJournalBytes]
	return output[:bytes.LastIndexByte(output, '\n')+1], true, nil
}

// signInsReading is one read of the journal: the failures so far, the newest moment of each name
// that signed in, and the room left.
type signInsReading struct {
	service  string
	room     *listRoom
	answer   rootapi.SignIns
	signedIn map[string]int64
	// wrongPasswords are the addresses and ports of wrong passwords, whose connection's later
	// "closed" message is the same failure.
	wrongPasswords map[netip.AddrPort]bool
}

// signInsOf reads the journal's lines after since, oldest first, a moment at a time. Of a journal
// that was cut the last moment is left for the next read, because its other lines may be in the
// part that was cut.
func signInsOf(journal []byte, isCut bool, service string, sinceMicro int64) (rootapi.SignIns, error) {
	reading := &signInsReading{
		service: service, room: newListRoom(), signedIn: map[string]int64{}, wrongPasswords: map[netip.AddrPort]bool{},
		answer: rootapi.SignIns{Failures: []rootapi.SignInFailure{}, LastMomentMicro: sinceMicro},
	}
	var moment []logparse.JournalEntry
	for line := range bytes.Lines(journal) {
		entry, isUsable, err := logparse.ParseJournalLine(line)
		if err != nil {
			return rootapi.SignIns{}, err
		}
		if !isUsable || entry.MomentMicro <= sinceMicro {
			continue
		}
		if len(moment) > 0 && entry.MomentMicro != moment[0].MomentMicro {
			if !reading.takeMoment(moment) {
				reading.answer.HasMore = true
				return reading.result(), nil
			}
			moment = nil
		}
		moment = append(moment, entry)
	}
	if isCut || len(moment) > 0 && !reading.takeMoment(moment) {
		reading.answer.HasMore = true
	}
	return reading.result(), nil
}

// result lists the names that signed in, the oldest sign-in first.
func (reading *signInsReading) result() rootapi.SignIns {
	signedIn := []rootapi.SignedIn{}
	for name, momentMicro := range reading.signedIn {
		signedIn = append(signedIn, rootapi.SignedIn{MomentMicro: momentMicro, Name: name})
	}
	slices.SortFunc(signedIn, func(one, other rootapi.SignedIn) int {
		return cmp.Or(cmp.Compare(one.MomentMicro, other.MomentMicro), cmp.Compare(one.Name, other.Name))
	})
	reading.answer.SignedIn = signedIn
	return reading.answer
}

// momentEntries is what the lines of one moment add.
type momentEntries struct {
	failures       []rootapi.SignInFailure
	signedIn       []string
	wrongPasswords []netip.AddrPort
}

// takeMoment takes every entry of the lines of one moment, or none of them when they would not
// all fit, and says whether it took them.
func (reading *signInsReading) takeMoment(lines []logparse.JournalEntry) bool {
	momentMicro := lines[0].MomentMicro
	entries := reading.entriesOf(lines)
	room := *reading.room
	for _, failure := range entries.failures {
		if !room.take(failure) {
			return false
		}
	}
	names := len(reading.signedIn)
	for _, name := range entries.signedIn {
		if _, isListed := reading.signedIn[name]; isListed {
			continue
		}
		names++
		if !room.take(rootapi.SignedIn{MomentMicro: momentMicro, Name: name}) {
			return false
		}
	}
	if len(reading.answer.Failures)+len(entries.failures) > rootapi.MaxSignInEntries || names > rootapi.MaxSignInEntries {
		return false
	}
	reading.room = &room
	reading.answer.Failures = append(reading.answer.Failures, entries.failures...)
	for _, name := range entries.signedIn {
		reading.signedIn[name] = momentMicro
	}
	for _, addressAndPort := range entries.wrongPasswords {
		reading.wrongPasswords[addressAndPort] = true
	}
	reading.answer.LastMomentMicro = momentMicro
	return true
}

// entriesOf reads the lines of one moment of the service.
func (reading *signInsReading) entriesOf(lines []logparse.JournalEntry) momentEntries {
	var entries momentEntries
	for _, line := range lines {
		if reading.service == rootapi.SignInsOfSSH {
			reading.addSSHEntry(&entries, line)
		} else {
			addMailboxEntry(&entries, line)
		}
	}
	return entries
}

// addSSHEntry adds a failure of the SSH server, unless it is the "closed" message of a wrong
// password already counted.
func (reading *signInsReading) addSSHEntry(entries *momentEntries, line logparse.JournalEntry) {
	failure, isFailure := logparse.ParseSSHSignInFailure(line.Message)
	if !isFailure {
		return
	}
	addressAndPort := netip.AddrPortFrom(failure.Address.Unmap(), uint16(failure.Port))
	if failure.IsWrongPassword {
		entries.wrongPasswords = append(entries.wrongPasswords, addressAndPort)
	} else if reading.wrongPasswords[addressAndPort] || slices.Contains(entries.wrongPasswords, addressAndPort) {
		return
	}
	entries.failures = append(entries.failures, keptFailure(line.MomentMicro, failure.Address, 1, failure.Name))
}

// addMailboxEntry adds a failure of a mailbox, or a sign-in that succeeded under a name that may
// be kept.
func addMailboxEntry(entries *momentEntries, line logparse.JournalEntry) {
	signIn, isSignIn := logparse.ParseMailboxSignIn(line.Message)
	switch {
	case !isSignIn:
	case signIn.IsFailure:
		entries.failures = append(entries.failures, keptFailure(line.MomentMicro, signIn.Address, signIn.Tries, signIn.Name))
	case monitorrules.IsKeptSignInName(signIn.Name) && !slices.Contains(entries.signedIn, signIn.Name):
		entries.signedIn = append(entries.signedIn, signIn.Name)
	}
}

func keptFailure(momentMicro int64, address netip.Addr, tries int, name string) rootapi.SignInFailure {
	entry := rootapi.SignInFailure{MomentMicro: momentMicro, Address: address.Unmap().String(), Tries: tries}
	if monitorrules.IsKeptSignInName(name) {
		entry.Name = name
	}
	return entry
}
