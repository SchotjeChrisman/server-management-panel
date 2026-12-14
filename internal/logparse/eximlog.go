package logparse

import (
	"net/netip"
	"strings"
	"time"
)

// MailBounce is an address Exim gave up, from its main log: when, and the message's number as the
// line has it, which the caller checks by its rule.
type MailBounce struct {
	Moment  time.Time
	Message string
}

const (
	bounceField = 3
	bounceMark  = "**"
)

// ParseMailBounce reads a line of Exim's main log whose field after the message's number is "**":
// 2026-12-11 02:44:32 1xbrX5-00000000118-0eD0 ** nobody@panel.test : Unrouteable address.
func ParseMailBounce(line string, location *time.Location) (MailBounce, bool) {
	if isTooLong(line) {
		return MailBounce{}, false
	}
	fields := strings.SplitN(line, " ", bounceField+2)
	if len(fields) <= bounceField || fields[bounceField] != bounceMark {
		return MailBounce{}, false
	}
	moment, err := time.ParseInLocation(eximMomentLayout, fields[0]+" "+fields[1], location)
	if err != nil {
		return MailBounce{}, false
	}
	return MailBounce{Moment: moment, Message: fields[messageField]}, true
}

// SignInFailure is a failed sign-in in a log: when, from which address, how many tries the line
// counts, and the name typed as the line has it, which the caller keeps only by its rule.
type SignInFailure struct {
	Moment  time.Time
	Address netip.Addr
	Tries   int
	Name    string
}

const (
	authenticatorFailedPrefix = "authenticator failed for "
	incorrectDataMark         = ": 535 Incorrect authentication data"
	setIDPrefix               = " (set_id="
)

// ParseSMTPSignInFailure reads a line of Exim's main log of a failed sign-in to send: the moment,
// the authenticator's name, then "authenticator failed for H=(x) [127.0.0.1]: 535 Incorrect
// authentication data (set_id=info@example.com)". The mark must follow the authenticator's name
// directly, so the recipients of a message's line cannot forge it. Everything a client types comes
// after the colon: the address is what stands between the last "[" and the "]" directly before
// it, and the name what stands between " (set_id=" and the ")" that ends the line. The greeting
// before the address holds no space and no colon, which Exim refuses in a greeting.
func ParseSMTPSignInFailure(line string, location *time.Location) (SignInFailure, bool) {
	moment, hasMoment := LineMoment(line, LeadingMoment, location)
	// The moment's two fields, the authenticator's name, and the rest.
	fields := strings.SplitN(line, " ", 4)
	if isTooLong(line) || !hasMoment || len(fields) < 4 {
		return SignInFailure{}, false
	}
	afterAuthenticator, hasAuthenticator := strings.CutPrefix(fields[3], authenticatorFailedPrefix)
	if !hasAuthenticator {
		return SignInFailure{}, false
	}
	host, afterColon, hasIncorrectData := strings.Cut(afterAuthenticator, incorrectDataMark)
	bracketed, isBracketed := strings.CutSuffix(host, "]")
	opening := strings.LastIndexByte(bracketed, '[')
	if !hasIncorrectData || !isBracketed || opening < 0 {
		return SignInFailure{}, false
	}
	address, err := netip.ParseAddr(bracketed[opening+1:])
	if err != nil {
		return SignInFailure{}, false
	}
	failure := SignInFailure{Moment: moment, Address: address, Tries: 1}
	named, hasName := strings.CutPrefix(afterColon, setIDPrefix)
	if name, isClosed := strings.CutSuffix(named, ")"); hasName && isClosed {
		failure.Name = name
	}
	return failure, true
}
