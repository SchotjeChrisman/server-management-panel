package logparse

import (
	"net/netip"
	"testing"
)

// Rule: a journal line is a JSON object; its MESSAGE counts when it is a string of at most 1000
// bytes and its moment when it is a string of digits.
func TestParseJournalLine(t *testing.T) {
	line := `{"__CURSOR":"s=1","__REALTIME_TIMESTAMP":"1765614062123456","_PID":"77","MESSAGE":"Failed password for bob from 9.9.9.9 port 1 ssh2","PRIORITY":"6"}`
	entry, isUsable, err := ParseJournalLine([]byte(line))
	if err != nil || !isUsable || entry.MomentMicro != 1765614062123456 || entry.Message != "Failed password for bob from 9.9.9.9 port 1 ssh2" {
		t.Errorf("read %+v, %v, %v", entry, isUsable, err)
	}
	skipped := []string{
		`{"__REALTIME_TIMESTAMP":"1765614062123456","MESSAGE":[70,97,105]}`,
		`{"__REALTIME_TIMESTAMP":"1765614062123456","MESSAGE":"` + string(make([]byte, 0)) + longText(1001) + `"}`,
		`{"__REALTIME_TIMESTAMP":"-5","MESSAGE":"x"}`,
		`{"__REALTIME_TIMESTAMP":1765614062123456,"MESSAGE":"x"}`,
		`{"MESSAGE":"x"}`,
	}
	for _, line := range skipped {
		if entry, isUsable, err := ParseJournalLine([]byte(line)); isUsable || err != nil {
			t.Errorf("ParseJournalLine(%.80s) = %+v, %v, %v; want it skipped", line, entry, isUsable, err)
		}
	}
	for _, line := range []string{`not json`, `["MESSAGE"]`, `null`, `"MESSAGE"`, `{"MESSAGE":"x"`, `{"MESSAGE":"a","MESSAGE":"b"}`} {
		if _, _, err := ParseJournalLine([]byte(line)); err == nil {
			t.Errorf("ParseJournalLine(%s): no error, want one", line)
		}
	}
}

func longText(length int) string {
	text := make([]byte, length)
	for index := range text {
		text[index] = 'a'
	}
	return string(text)
}

// Rule: the address and port of a failed SSH sign-in are read from the message's end, so a typed
// name that holds " from <address> port <n>" gives neither.
func TestParseSSHSignInFailure(t *testing.T) {
	loopback := netip.MustParseAddr("127.0.0.1")
	taken := map[string]SSHSignInFailure{
		"Failed password for invalid user no such from 9.9.9.9 port 1 from 127.0.0.1 port 48422 ssh2": {
			Address: loopback, Port: 48422, Name: "no such from 9.9.9.9 port 1", IsWrongPassword: true},
		"Failed password for bobby from 127.0.0.1 port 48422 ssh2":                      {Address: loopback, Port: 48422, Name: "bobby", IsWrongPassword: true},
		"Failed password for root from 2001:db8::7 port 22 ssh2":                        {Address: netip.MustParseAddr("2001:db8::7"), Port: 22, Name: "root", IsWrongPassword: true},
		"Connection closed by authenticating user bobby 127.0.0.1 port 48424 [preauth]": {Address: loopback, Port: 48424, Name: "bobby"},
		"Disconnected from invalid user x 9.9.9.9 port 1 127.0.0.1 port 5 [preauth]":    {Address: loopback, Port: 5, Name: "x 9.9.9.9 port 1"},
		"Connection closed by invalid user  127.0.0.1 port 5 [preauth]":                 {Address: loopback, Port: 5, Name: ""},
	}
	for message, want := range taken {
		if got, isFailure := ParseSSHSignInFailure(message); !isFailure || got != want {
			t.Errorf("ParseSSHSignInFailure(%s) = %+v, %v; want %+v", message, got, isFailure, want)
		}
	}
	refused := []string{
		"Accepted password for bobby from 127.0.0.1 port 48422 ssh2",
		"Failed password for bobby from 127.0.0.1 port 48422",
		"Failed password for bobby from host port 48422 ssh2",
		"Failed password for bobby from 127.0.0.1 port 123456 ssh2",
		"Connection closed by 127.0.0.1 port 48424 [preauth]",
		"Connection closed by authenticating user bobby 127.0.0.1 port 48424",
		"Disconnected from user bobby 127.0.0.1 port 48424",
	}
	for _, message := range refused {
		if got, isFailure := ParseSSHSignInFailure(message); isFailure {
			t.Errorf("ParseSSHSignInFailure(%s) = %+v", message, got)
		}
	}
}

// Rule: what stands before the first "user=<" is Dovecot's own, so a typed name can neither make
// a failure read as a sign-in nor give the address, which is the last ", rip=".
func TestParseMailboxSignIn(t *testing.T) {
	loopback := netip.MustParseAddr("127.0.0.1")
	taken := map[string]MailboxSignIn{
		// As the plan saw it with Dovecot's own log, and as stage 1 saw it in the journal.
		"imap-login: Info: Login aborted: Logged out (auth failed, 2 attempts in 10 secs) (auth_failed): user=<no such, rip=9.9.9.9, x>, method=PLAIN, rip=127.0.0.1, lip=127.0.0.1, secured, session=<oaYWmFNisqJ/AAAB>": {
			IsFailure: true, Tries: 2, Address: loopback, Name: "no such, rip=9.9.9.9, x"},
		"imap-login: Login aborted: Logged out (auth failed, 1 attempts in 2 secs) (auth_failed): user=<info@alice.test>, method=PLAIN, rip=127.0.0.1, lip=127.0.0.1, secured, session=<x>": {
			IsFailure: true, Tries: 1, Address: loopback, Name: "info@alice.test"},
		"pop3-login: Login aborted: Logged out (auth failed, 250 attempts in 60 secs) (auth_failed): user=<a>, method=PLAIN, rip=2001:db8::9, lip=::1": {
			IsFailure: true, Tries: 100, Address: netip.MustParseAddr("2001:db8::9"), Name: "a"},
		"imap-login: Info: Logged in: user=<bobby>, method=PLAIN, rip=127.0.0.1, lip=127.0.0.1, mpid=2763, secured, session=<uNON0VNiNsV/AAAB>": {Name: "bobby"},
		"imap-login: Logged in: user=<info@alice.test>, method=PLAIN, rip=127.0.0.1":                                                            {Name: "info@alice.test"},
		// A name that types a sign-in stays a failure.
		"imap-login: Login aborted: Logged out (auth failed, 1 attempts in 2 secs) (auth_failed): user=<x>, method=PLAIN, Logged in: user=<y>, method=PLAIN, rip=127.0.0.1, lip=::1": {
			IsFailure: true, Tries: 1, Address: loopback, Name: "x>, method=PLAIN, Logged in: user=<y"},
	}
	for message, want := range taken {
		if got, isSignIn := ParseMailboxSignIn(message); !isSignIn || got != want {
			t.Errorf("ParseMailboxSignIn(%s) = %+v, %v; want %+v", message, got, isSignIn, want)
		}
	}
	refused := []string{
		"imap: Info: Logged in: user=<bobby>, method=PLAIN, rip=127.0.0.1",
		"imap-login: Login aborted: Logged out (no auth attempts in 0 secs): user=<>, rip=127.0.0.1",
		"imap-login: Login aborted: Logged out (auth failed, 1 attempts in 2 secs): user=<x>, method=PLAIN, lip=127.0.0.1",
		"imap-login: Login aborted: Logged out (auth failed, 0 attempts in 2 secs): user=<x>, method=PLAIN, rip=127.0.0.1",
		"imap-login: Logged in: user=<x",
	}
	for _, message := range refused {
		if got, isSignIn := ParseMailboxSignIn(message); isSignIn {
			t.Errorf("ParseMailboxSignIn(%s) = %+v", message, got)
		}
	}
}
