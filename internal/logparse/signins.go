package logparse

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/netip"
	"strconv"
	"strings"
)

// JournalEntry is a line of journalctl --output=json: the message and its moment in microseconds
// since 1970.
type JournalEntry struct {
	Message     string
	MomentMicro int64
}

// MaxJournalMessageBytes is the longest message a journal line is read with.
const MaxJournalMessageBytes = 1000

var errNoJournalObject = errors.New("journalctl printed a line that is not a JSON object")

// ParseJournalLine reads one line journalctl printed as JSON. A line that is not a JSON object is
// an error; one whose MESSAGE is no string of at most MaxJournalMessageBytes (the journal writes a
// message that is not UTF-8 as an array of bytes), or whose __REALTIME_TIMESTAMP is no string of
// digits, is not usable and is skipped.
func ParseJournalLine(line []byte) (entry JournalEntry, isUsable bool, err error) {
	var fields struct {
		Message jsontext.Value `json:"MESSAGE"`
		Moment  jsontext.Value `json:"__REALTIME_TIMESTAMP"`
	}
	line = bytes.TrimSpace(line)
	if len(line) == 0 || line[0] != '{' {
		return JournalEntry{}, false, errNoJournalObject
	}
	if err := json.Unmarshal(line, &fields); err != nil {
		return JournalEntry{}, false, errors.Join(errNoJournalObject, err)
	}
	var message, moment string
	if fields.Message.Kind() != '"' || fields.Moment.Kind() != '"' ||
		json.Unmarshal(fields.Message, &message) != nil || json.Unmarshal(fields.Moment, &moment) != nil {
		return JournalEntry{}, false, nil
	}
	momentMicro, isCount := parseCount(moment)
	if len(message) > MaxJournalMessageBytes || !isCount {
		return JournalEntry{}, false, nil
	}
	return JournalEntry{Message: message, MomentMicro: momentMicro}, true, nil
}

// SSHSignInFailure is a failed sign-in in a message of the SSH server: the address and port it
// came from, the name typed as the message has it, and whether it was a wrong password, which the
// connection's later "closed" message tells again.
type SSHSignInFailure struct {
	Address         netip.Addr
	Port            int
	Name            string
	IsWrongPassword bool
}

const (
	failedPasswordPrefix = "Failed password for "
	invalidUserPrefix    = "invalid user "
	passwordEnd          = " ssh2"
	fromMark             = " from "
	portMark             = " port "
	preauthEnd           = " [preauth]"
	maxPortDigits        = 5
)

// closedPrefixes and closedUserMarks begin a message of a connection that ended before a
// sign-in: "Connection closed by authenticating user bobby 127.0.0.1 port 48424 [preauth]".
var (
	closedPrefixes  = []string{"Connection closed by", "Disconnected from"}
	closedUserMarks = []string{" authenticating user ", " invalid user "}
)

// ParseSSHSignInFailure reads a message of the SSH server. The name is typed and can hold spaces
// and the words around it ("no such from 9.9.9.9 port 1"), so the address and the port are read
// from the message's end, which the server wrote: "Failed password for [invalid user ]<name> from
// <address> port <digits> ssh2", or a closed connection of an authenticating or invalid user
// ending in "<address> port <digits> [preauth]".
func ParseSSHSignInFailure(message string) (SSHSignInFailure, bool) {
	if isTooLong(message) {
		return SSHSignInFailure{}, false
	}
	if rest, isFailedPassword := strings.CutPrefix(message, failedPasswordPrefix); isFailedPassword {
		return parseFailedPassword(rest)
	}
	for _, prefix := range closedPrefixes {
		rest, isClosed := strings.CutPrefix(message, prefix)
		if !isClosed {
			continue
		}
		for _, mark := range closedUserMarks {
			if named, isUser := strings.CutPrefix(rest, mark); isUser {
				return parseClosedBeforeSignIn(named)
			}
		}
	}
	return SSHSignInFailure{}, false
}

func parseFailedPassword(rest string) (SSHSignInFailure, bool) {
	rest, hasEnd := strings.CutSuffix(rest, passwordEnd)
	beforePort, port, isPort := cutPort(rest)
	from := strings.LastIndex(beforePort, fromMark)
	if !hasEnd || !isPort || from < 0 {
		return SSHSignInFailure{}, false
	}
	address, err := netip.ParseAddr(beforePort[from+len(fromMark):])
	if err != nil {
		return SSHSignInFailure{}, false
	}
	name := strings.TrimPrefix(beforePort[:from], invalidUserPrefix)
	return SSHSignInFailure{Address: address, Port: port, Name: name, IsWrongPassword: true}, true
}

func parseClosedBeforeSignIn(rest string) (SSHSignInFailure, bool) {
	rest, hasEnd := strings.CutSuffix(rest, preauthEnd)
	beforePort, port, isPort := cutPort(rest)
	if !hasEnd || !isPort {
		return SSHSignInFailure{}, false
	}
	name, addressText := "", beforePort
	if space := strings.LastIndexByte(beforePort, ' '); space >= 0 {
		name, addressText = beforePort[:space], beforePort[space+1:]
	}
	address, err := netip.ParseAddr(addressText)
	if err != nil {
		return SSHSignInFailure{}, false
	}
	return SSHSignInFailure{Address: address, Port: port, Name: name}, true
}

// cutPort cuts " port <digits>" off the end of the text.
func cutPort(text string) (before string, port int, isPort bool) {
	at := strings.LastIndex(text, portMark)
	if at < 0 {
		return "", 0, false
	}
	digitsText := text[at+len(portMark):]
	if digitsText == "" || len(digitsText) > maxPortDigits || !hasOnly(digitsText, digits) {
		return "", 0, false
	}
	port, _ = strconv.Atoi(digitsText)
	return text[:at], port, true
}

// MailboxSignIn is a sign-in to a mailbox in a message of Dovecot: a failure with its tries and
// address, or a sign-in that succeeded, with the name as the message has it.
type MailboxSignIn struct {
	IsFailure bool
	Tries     int
	Address   netip.Addr
	Name      string
}

const (
	userMark          = "user=<"
	methodMark        = ">, method="
	remoteAddressMark = ", rip="
	authFailedPrefix  = "(auth failed, "
	attemptsMark      = " attempts in "
	loggedInEnd       = "Logged in: "
	// MaxMailboxTries is the most tries one message of Dovecot counts.
	MaxMailboxTries = 100
)

// loginServices are the login processes whose messages tell of sign-ins.
var loginServices = []string{"imap-login: ", "pop3-login: "}

// ParseMailboxSignIn reads a message of Dovecot's login processes. Everything before the first
// "user=<" is the server's own, the name stands between it and the last ">, method=", and the
// server's own fields follow: so a typed name ("no such, rip=9.9.9.9, x") can neither turn a
// failure into a sign-in nor give its address, which is what stands between the last ", rip=" and
// the "," after it.
func ParseMailboxSignIn(message string) (MailboxSignIn, bool) {
	before, afterUser, hasUser := strings.Cut(message, userMark)
	methodAt := strings.LastIndex(afterUser, methodMark)
	if isTooLong(message) || !hasUser || methodAt < 0 || !containsAny(before, loginServices) {
		return MailboxSignIn{}, false
	}
	name := afterUser[:methodAt]
	if strings.HasSuffix(before, loggedInEnd) {
		return MailboxSignIn{Name: name}, true
	}
	tries, isFailure := authFailedTries(before)
	if !isFailure {
		return MailboxSignIn{}, false
	}
	address, isAddress := remoteAddress(afterUser[methodAt:])
	if !isAddress {
		return MailboxSignIn{}, false
	}
	return MailboxSignIn{IsFailure: true, Tries: tries, Address: address, Name: name}, true
}

// authFailedTries reads the tries of "(auth failed, <digits> attempts in ", at most
// MaxMailboxTries.
func authFailedTries(text string) (int, bool) {
	_, afterFailed, isFailed := strings.Cut(text, authFailedPrefix)
	count, _, hasAttempts := strings.Cut(afterFailed, attemptsMark)
	tries, isCount := parseCount(count)
	if !isFailed || !hasAttempts || !isCount || tries < 1 {
		return 0, false
	}
	return int(min(tries, MaxMailboxTries)), true
}

// remoteAddress reads the address between the last ", rip=" and the "," after it.
func remoteAddress(fields string) (netip.Addr, bool) {
	at := strings.LastIndex(fields, remoteAddressMark)
	if at < 0 {
		return netip.Addr{}, false
	}
	text, _, _ := strings.Cut(fields[at+len(remoteAddressMark):], ",")
	address, err := netip.ParseAddr(text)
	return address, err == nil
}
