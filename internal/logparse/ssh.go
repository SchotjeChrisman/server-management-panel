package logparse

import (
	"encoding/base64"
	"strconv"
	"strings"
	"time"
)

// AcceptedKey is a login with a key that the SSH server accepted: when, as whom, and with which
// key. The caller checks the login by its rule (root or a username).
type AcceptedKey struct {
	Moment      time.Time
	Login       string
	KeyType     string
	Fingerprint string
}

const (
	// journalFields are the moment, the host and the program in front of the message.
	journalFields  = 3
	acceptedPrefix = "Accepted publickey for "
	// The words of the message, counted from 0:
	// Accepted publickey for <login> from <address> port <port> ssh2: <type> <fingerprint>.
	loginWord         = 3
	fromWord          = 4
	portWord          = 6
	protocolWord      = 8
	keyTypeWord       = 9
	fingerprintWord   = 10
	fingerprintPrefix = "SHA256:"
	fingerprintBytes  = 32
	nanosecondDigits  = 9
)

// ParseAcceptedKey reads a line of the SSH server's journal as journalctl --output=short-unix
// prints it: the moment in seconds since 1970 with a fraction, the host, the program, and the
// message "Accepted publickey for <login> from <address> port <port> ssh2: <type> SHA256:<base64>".
// Words after the fingerprint (those of a certificate) are not read.
func ParseAcceptedKey(line string) (AcceptedKey, bool) {
	if isTooLong(line) {
		return AcceptedKey{}, false
	}
	fields := strings.SplitN(line, " ", journalFields+1)
	if len(fields) <= journalFields || !strings.HasPrefix(fields[journalFields], acceptedPrefix) {
		return AcceptedKey{}, false
	}
	moment, isMoment := parseUnixMoment(fields[0])
	words := strings.Split(fields[journalFields], " ")
	if !isMoment || len(words) <= fingerprintWord || words[fromWord] != "from" || words[portWord] != "port" || words[protocolWord] != "ssh2:" {
		return AcceptedKey{}, false
	}
	if words[loginWord] == "" || words[keyTypeWord] == "" || !isFingerprint(words[fingerprintWord]) {
		return AcceptedKey{}, false
	}
	return AcceptedKey{Moment: moment, Login: words[loginWord], KeyType: words[keyTypeWord], Fingerprint: words[fingerprintWord]}, true
}

// parseUnixMoment reads seconds since 1970 with an optional fraction of up to nine digits.
func parseUnixMoment(text string) (time.Time, bool) {
	secondsText, fraction, hasFraction := strings.Cut(text, ".")
	seconds, isCount := parseCount(secondsText)
	if !isCount || hasFraction && (fraction == "" || len(fraction) > nanosecondDigits || !hasOnly(fraction, digits)) {
		return time.Time{}, false
	}
	nanoseconds := int64(0)
	if hasFraction {
		nanoseconds, _ = strconv.ParseInt(fraction+strings.Repeat("0", nanosecondDigits-len(fraction)), 10, 64)
	}
	return time.Unix(seconds, nanoseconds), true
}

// isFingerprint says whether a word is "SHA256:" and the base64 without padding of 32 bytes.
func isFingerprint(word string) bool {
	encoded, hasPrefix := strings.CutPrefix(word, fingerprintPrefix)
	if !hasPrefix {
		return false
	}
	sum, err := base64.RawStdEncoding.Strict().DecodeString(encoded)
	return err == nil && len(sum) == fingerprintBytes && !strings.ContainsAny(encoded, "\r\n")
}
