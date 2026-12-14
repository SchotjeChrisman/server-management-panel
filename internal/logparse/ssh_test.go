package logparse

import (
	"testing"
	"time"
)

// Rule: an accepted key is a journal line whose message begins "Accepted publickey for " and has
// the login, "from", the address, "port", the port, "ssh2:", the type and a SHA256 fingerprint.
func TestParseAcceptedKey(t *testing.T) {
	const fingerprint = "SHA256:uvDbb9QMrGDYFQ9/Q2xQGw33taRZByymH//aR+wmal8"
	taken := map[string]AcceptedKey{
		"1796956946.135619 host sshd-session[3034]: Accepted publickey for root from 127.0.0.1 port 40858 ssh2: ED25519 " + fingerprint: {
			Moment: time.Unix(1796956946, 135619000), Login: "root", KeyType: "ED25519", Fingerprint: fingerprint},
		"1796956946 host sshd-session[3034]: Accepted publickey for alice from 2001:db8::5 port 2 ssh2: RSA " + fingerprint: {
			Moment: time.Unix(1796956946, 0), Login: "alice", KeyType: "RSA", Fingerprint: fingerprint},
		"1796956946.1 host sshd-session[3034]: Accepted publickey for alice from 203.0.113.9 port 2 ssh2: ED25519-CERT " + fingerprint + " ID x (serial 0) CA ED25519 SHA256:x": {
			Moment: time.Unix(1796956946, 100000000), Login: "alice", KeyType: "ED25519-CERT", Fingerprint: fingerprint},
	}
	for line, want := range taken {
		got, isKey := ParseAcceptedKey(line)
		if !isKey || !got.Moment.Equal(want.Moment) || got.Login != want.Login || got.KeyType != want.KeyType || got.Fingerprint != want.Fingerprint {
			t.Errorf("ParseAcceptedKey(%s) = %+v, %v; want %+v", line, got, isKey, want)
		}
	}
	refused := map[string]string{
		"a password login":        "1796956946.1 host sshd-session[1]: Accepted password for root from 127.0.0.1 port 2 ssh2",
		"a failed key":            "1796956946.1 host sshd-session[1]: Failed publickey for root from 127.0.0.1 port 2 ssh2: ED25519 " + fingerprint,
		"the words inside a name": "1796956946.1 host sshd-session[1]: Invalid user Accepted publickey for root from 127.0.0.1 port 2 ssh2: ED25519 " + fingerprint,
		"an MD5 fingerprint":      "1796956946.1 host sshd-session[1]: Accepted publickey for root from 127.0.0.1 port 2 ssh2: RSA MD5:00:11:22",
		"a short fingerprint":     "1796956946.1 host sshd-session[1]: Accepted publickey for root from 127.0.0.1 port 2 ssh2: RSA SHA256:uvDbb9QMrGDYFQ9",
		"no fingerprint":          "1796956946.1 host sshd-session[1]: Accepted publickey for root from 127.0.0.1 port 2 ssh2: RSA",
		"no port":                 "1796956946.1 host sshd-session[1]: Accepted publickey for root from 127.0.0.1 ssh2: RSA " + fingerprint + " x x",
		"a moment of words":       "today host sshd-session[1]: Accepted publickey for root from 127.0.0.1 port 2 ssh2: RSA " + fingerprint,
		"a moment with a sign":    "-1796956946.1 host sshd-session[1]: Accepted publickey for root from 127.0.0.1 port 2 ssh2: RSA " + fingerprint,
		"an empty fraction":       "1796956946. host sshd-session[1]: Accepted publickey for root from 127.0.0.1 port 2 ssh2: RSA " + fingerprint,
		"an empty login":          "1796956946.1 host sshd-session[1]: Accepted publickey for  from 127.0.0.1 port 2 ssh2: RSA " + fingerprint,
		"nothing":                 "",
	}
	for what, line := range refused {
		if got, isKey := ParseAcceptedKey(line); isKey {
			t.Errorf("%s: taken as %+v, want it skipped", what, got)
		}
	}
}
