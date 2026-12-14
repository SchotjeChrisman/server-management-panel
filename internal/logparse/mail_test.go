package logparse

import (
	"slices"
	"testing"
	"time"
)

// Rule: an arrival is a line whose third field after the moment is "<=", whose sender may have a
// quoted local part that is never read; its size is the first later S=; before the size an A= counts it for the mailbox, else
// U= with P=local for the script's account, else it counts for each different domain after the
// last "for".
func TestParseMailArrival(t *testing.T) {
	moment := time.Date(2026, time.December, 11, 2, 44, 32, 0, serverZone)
	taken := map[string]MailArrival{
		"2026-12-11 02:44:32 1tKxAB-000123-AB <= alice@host U=alice P=local S=311": {
			Bytes: 311, Username: "alice"},
		"2026-12-11 02:44:32 1tKxAB-000124-AB <= bob@outside.example H=localhost (client.example) [127.0.0.1] P=esmtp S=383 for root@localhost alice@localhost": {
			Bytes: 383, Domains: []string{"localhost"}},
		"2026-12-11 02:44:32 1tKxAB-000125-AB <= bob@outside.example H=mx.outside.example [198.51.100.7] P=esmtps X=TLS1.3 S=2048 id=abc@outside.example for info@example.org sales@Example.ORG bob@shop.example": {
			Bytes: 2048, Domains: []string{"example.org", "shop.example"}},
		"2026-12-11 02:44:32 1tKxAB-000126-AB <= web@example.org H=(laptop) [203.0.113.9] P=esmtpsa X=TLS1.3 A=dovecot_plain:web@example.org S=1024 for x@elsewhere.example": {
			Bytes: 1024, Domains: []string{"example.org"}},
		"2026-12-11 02:44:32 1tKxAB-000127-AB <= alice@host H=(laptop) [203.0.113.9] P=esmtpsa A=dovecot_login:alice S=99 for x@elsewhere.example": {
			Bytes: 99, Username: "alice"},
		"2026-12-11 02:44:32 1tKxAB-000128-AB <= <> R=1tKxAB-000127-AB U=Debian-exim P=local S=1900 for alice@example.org": {
			Bytes: 1900, Username: "Debian-exim"},
		// A "for" inside a message id: the last "for" names the recipients.
		"2026-12-11 02:44:32 1tKxAB-000129-AB <= bob@outside.example H=mx [198.51.100.7] P=esmtp S=500 id=x for z@victim.example for a@example.org": {
			Bytes: 500, Domains: []string{"example.org"}},
		// A= and U= after the size are the sender's and are not read.
		"2026-12-11 02:44:32 1tKxAB-000130-AB <= bob@outside.example H=mx [198.51.100.7] P=esmtp S=500 id=x A=dovecot_plain:victim@victim.example U=victim P=local for a@example.org": {
			Bytes: 500, Domains: []string{"example.org"}},
		// A forged second size after the first.
		"2026-12-11 02:44:32 1tKxAB-000131-AB <= bob@outside.example H=mx [198.51.100.7] P=esmtp S=500 id=S=99999999 for a@example.org": {
			Bytes: 500, Domains: []string{"example.org"}},
		// A quoted local part, also with spaces, escaped quotes and forged fields inside the
		// quotes, which are the sender's and are not read.
		`2026-12-11 02:44:32 1tKxAB-000140-AB <= "plainuser"@evil.example H=mx [198.51.100.7] P=esmtp S=330 id=rep-2@evil.example for info@alice.test`: {
			Bytes: 330, Domains: []string{"alice.test"}},
		`2026-12-11 02:44:32 1tKxAB-000141-AB <= "plain \"user\" S=1 U=victim P=local for x@victim.example"@evil.example H=mx [198.51.100.7] P=esmtp S=330 for info@alice.test`: {
			Bytes: 330, Domains: []string{"alice.test"}},
		`2026-12-11 02:44:32 1tKxAB-000133-AB <= "x A=dovecot_plain:victim@victim.example S=77 y"@evil.example H=mx [198.51.100.7] P=esmtp S=500 for a@example.org`: {
			Bytes: 500, Domains: []string{"example.org"}},
		// U= without P=local is no script.
		"2026-12-11 02:44:32 1tKxAB-000132-AB <= bob@outside.example U=bob P=esmtp S=10 for a@example.org": {
			Bytes: 10, Domains: []string{"example.org"}},
	}
	for line, want := range taken {
		got, isArrival := ParseMailArrival(line, serverZone)
		if !isArrival || !got.Moment.Equal(moment) || got.Bytes != want.Bytes || got.Username != want.Username || !slices.Equal(got.Domains, want.Domains) {
			t.Errorf("ParseMailArrival(%s) = %+v, %v; want %+v", line, got, isArrival, want)
		}
	}
	refused := map[string]string{
		"a quote that never closes":         `2026-12-11 02:44:32 1tKxAB-000133-AB <= "x@evil.example H=mx [198.51.100.7] P=esmtp S=500 for a@example.org`,
		"recipients only inside the quotes": `2026-12-11 02:44:32 1tKxAB-000142-AB <= "x for a@example.org"@evil.example H=mx [198.51.100.7] P=esmtp S=500`,
		"a delivery":                        "2026-12-11 02:44:33 1tKxAB-000123-AB => alice <alice@localhost> R=local_user T=mail_spool S=311",
		"a completion":                      "2026-12-11 02:44:33 1tKxAB-000123-AB Completed",
		"no size":                           "2026-12-11 02:44:32 1tKxAB-000134-AB <= alice@host U=alice P=local",
		"a size that is no count":           "2026-12-11 02:44:32 1tKxAB-000135-AB <= alice@host U=alice P=local S=3x1",
		"from outside without recipients":   "2026-12-11 02:44:32 1tKxAB-000136-AB <= bob@outside.example H=mx [198.51.100.7] P=esmtp S=500",
		"a broken moment":                   "2026-12-11 02:44 1tKxAB-000137-AB <= alice@host U=alice P=local S=311",
		"<= in another field":               "2026-12-11 02:44:32 <= 1tKxAB-000138-AB alice@host U=alice P=local S=311",
		"nothing after the mark":            "2026-12-11 02:44:32 1tKxAB-000139-AB <=",
		"nothing":                           "",
	}
	for what, line := range refused {
		if got, isArrival := ParseMailArrival(line, serverZone); isArrival {
			t.Errorf("%s: taken as %+v, want it skipped", what, got)
		}
	}
}

// Rule: an arrival's number is the field before "<=", as the line has it, and its recipients are
// the fields after the last field "for" outside the sender; none without such a field.
func TestParseMailArrivalMessageAndRecipients(t *testing.T) {
	type answer struct {
		message    string
		recipients int
	}
	taken := map[string]answer{
		"2026-12-11 02:44:32 1xbrX5-0000000010w-0Xh5 <= alice@host U=alice P=local S=311 for a@example.org b@example.org c@elsewhere.example": {
			"1xbrX5-0000000010w-0Xh5", 3},
		"2026-12-11 02:44:32 1xbrX5-0000000011L-0lHE <= web@example.org H=(laptop) [203.0.113.9] P=esmtpsa A=dovecot_plain:web@example.org S=1024 for x@elsewhere.example": {
			"1xbrX5-0000000011L-0lHE", 1},
		"2026-12-11 02:44:32 1tKxAB-000123-AB <= alice@host U=alice P=local S=311": {"1tKxAB-000123-AB", 0},
		// A "for" inside a message id: the last "for" names the recipients.
		"2026-12-11 02:44:32 1xbrX5-0000000012a-0aaa <= bob@outside.example H=mx [198.51.100.7] P=esmtp S=500 id=x for z@victim.example y@victim.example for a@example.org": {
			"1xbrX5-0000000012a-0aaa", 1},
		// Recipients inside a quoted sender are the sender's and are not counted.
		`2026-12-11 02:44:32 1xbrX5-0000000012b-0bbb <= "x for a@v.example b@v.example c@v.example"@evil.example U=alice P=local S=330 for info@alice.test`: {
			"1xbrX5-0000000012b-0bbb", 1},
		// The number is not checked here: its rule is the caller's.
		"2026-12-11 02:44:32 ../x <= alice@host U=alice P=local S=311 for a@example.org": {"../x", 1},
	}
	for line, want := range taken {
		arrival, isArrival := ParseMailArrival(line, serverZone)
		if got := (answer{arrival.Message, arrival.Recipients}); !isArrival || got != want {
			t.Errorf("ParseMailArrival(%s) = %+v, %v; want %+v", line, arrival, isArrival, want)
		}
	}
}
