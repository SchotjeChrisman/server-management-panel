package logparse

import (
	"slices"
	"strings"
	"time"
)

// MailArrival is a message Exim took in, from its main log: when, its number, its size, its
// number of recipients, and whom it counts for. Username holds a mailbox that signed in without
// a domain or the account whose script handed the message over; otherwise Domains holds the
// signed-in mailbox's domain, or each different domain among the recipients of a message from
// outside, in small letters; IsFromOutside tells the last kind from the others. The caller
// checks the names by the username and domain rules and the message's number by its own rule.
type MailArrival struct {
	Moment        time.Time
	Message       string
	Bytes         int64
	Recipients    int
	Username      string
	Domains       []string
	IsFromOutside bool
}

const (
	// eximMomentLayout is the moment in a line's first two fields: 2026-12-11 02:44:32.
	eximMomentLayout = "2006-01-02 15:04:05"
	messageField     = 2
	arrivalField     = 3
	senderField      = 4
	arrivalMark      = "<="
	quote            = `"`
	sizePrefix       = "S="
	signInPrefix     = "A="
	localUserPrefix  = "U="
	localProtocol    = "P=local"
	recipientsMark   = "for"
)

// ParseMailArrival reads a line of Exim's main log in which the third field after the moment is
// "<=". The sender after it may have a quoted local part, which can hold spaces and escaped quotes
// and so forge every later field: the sender ends at the first space after its closing quote, and
// nothing in it is read. The size is the first later field S=<digits>. Before the size, a field
// A=<name>:<id> counts the message for the id's part after "@", or for the id as a username when
// it has none (a mailbox that signed in); else U=<name> with P=local counts it for that username
// (a script); else it counts for each different domain after "@" in the fields after the last
// field "for" (from outside). Only fields before the size are read for A= and U=, because what
// comes after it, the message id among it, is the sender's. The message's number is the field
// before "<=" and the recipients are the fields after the last field "for".
func ParseMailArrival(line string, location *time.Location) (MailArrival, bool) {
	if isTooLong(line) {
		return MailArrival{}, false
	}
	fields := strings.SplitN(line, " ", senderField+1)
	if len(fields) <= senderField || fields[arrivalField] != arrivalMark {
		return MailArrival{}, false
	}
	afterSender, hasSender := fieldsAfterSender(fields[senderField])
	if !hasSender {
		return MailArrival{}, false
	}
	moment, err := time.ParseInLocation(eximMomentLayout, fields[0]+" "+fields[1], location)
	if err != nil {
		return MailArrival{}, false
	}
	sizeIndex := slices.IndexFunc(afterSender, func(field string) bool { return strings.HasPrefix(field, sizePrefix) })
	if sizeIndex < 0 {
		return MailArrival{}, false
	}
	bytes, isCount := parseCount(strings.TrimPrefix(afterSender[sizeIndex], sizePrefix))
	if !isCount {
		return MailArrival{}, false
	}
	recipients := afterLastFor(afterSender)
	arrival := MailArrival{Moment: moment, Message: fields[messageField], Bytes: bytes, Recipients: len(recipients)}
	beforeSize := afterSender[:sizeIndex]
	if login, signedIn := signedInLogin(beforeSize); signedIn {
		if at := strings.LastIndexByte(login, '@'); at >= 0 {
			arrival.Domains = []string{strings.ToLower(login[at+1:])}
		} else {
			arrival.Username = login
		}
		return arrival, true
	}
	if username, isLocal := localUser(beforeSize); isLocal {
		arrival.Username = username
		return arrival, true
	}
	arrival.Domains = domainsOf(recipients)
	arrival.IsFromOutside = true
	return arrival, len(arrival.Domains) > 0
}

// fieldsAfterSender returns the fields after the sender that rest begins with. A sender whose
// local part is quoted ends at the first space after the closing quote; a backslash inside the
// quotes escapes the character after it. A quote that never closes, or no field after the
// sender, is no arrival.
func fieldsAfterSender(rest string) ([]string, bool) {
	senderEnd := 0
	if strings.HasPrefix(rest, quote) {
		closing := closingQuote(rest)
		if closing < 0 {
			return nil, false
		}
		senderEnd = closing + 1
	}
	_, after, hasMore := strings.Cut(rest[senderEnd:], " ")
	if !hasMore {
		return nil, false
	}
	return strings.Split(after, " "), true
}

// closingQuote returns the index of the quote that closes the one text begins with, or -1.
func closingQuote(text string) int {
	for index := 1; index < len(text); index++ {
		switch text[index] {
		case '\\':
			index++
		case quote[0]:
			return index
		}
	}
	return -1
}

// signedInLogin returns the id of a field A=<name>:<id>.
func signedInLogin(fields []string) (string, bool) {
	for _, field := range fields {
		authenticator, isSignIn := strings.CutPrefix(field, signInPrefix)
		if !isSignIn {
			continue
		}
		if _, login, hasLogin := strings.Cut(authenticator, ":"); hasLogin {
			return login, true
		}
	}
	return "", false
}

// localUser returns the name of a field U=<name> when the fields also hold P=local.
func localUser(fields []string) (string, bool) {
	if !slices.Contains(fields, localProtocol) {
		return "", false
	}
	for _, field := range fields {
		if username, isUser := strings.CutPrefix(field, localUserPrefix); isUser {
			return username, true
		}
	}
	return "", false
}

// afterLastFor returns the fields after the last field "for", the recipients, or none.
func afterLastFor(fields []string) []string {
	for index := len(fields) - 1; index >= 0; index-- {
		if fields[index] == recipientsMark {
			return fields[index+1:]
		}
	}
	return nil
}

// domainsOf returns each different domain, in small letters, of the addresses.
func domainsOf(addresses []string) []string {
	var domains []string
	isListed := map[string]bool{}
	for _, address := range addresses {
		at := strings.LastIndexByte(address, '@')
		if at < 0 {
			continue
		}
		domain := strings.ToLower(address[at+1:])
		if domain != "" && !isListed[domain] {
			isListed[domain] = true
			domains = append(domains, domain)
		}
	}
	return domains
}
