package logparse

import (
	"net/netip"
	"testing"
	"time"
)

// Rule: a bounce is a line whose field after the message's number is "**".
func TestParseMailBounce(t *testing.T) {
	bounce, isBounce := ParseMailBounce("2026-12-11 02:44:32 1xbrX5-00000000118-0eD0 ** nobody@panel.test : Unrouteable address", serverZone)
	if !isBounce || bounce.Message != "1xbrX5-00000000118-0eD0" || !bounce.Moment.Equal(time.Date(2026, time.December, 11, 2, 44, 32, 0, serverZone)) {
		t.Errorf("read %+v, %v", bounce, isBounce)
	}
	refused := []string{
		"2026-12-11 02:44:32 1xbrX5-00000000118-0eD0 == anna@example.org R=out T=remote_smtp defer (111): Connection refused",
		"2026-12-11 02:44:32 1xbrX5-00000000118-0eD0 <= x@example.org H=(x) [9.9.9.9] P=esmtp S=1 for ** b",
		"2026-12-11 02:44:32 1xbrX5-00000000118-0eD0",
		"yesterday 02:44:32 1xbrX5-00000000118-0eD0 ** nobody@panel.test : Unrouteable address",
	}
	for _, line := range refused {
		if bounce, isBounce := ParseMailBounce(line, serverZone); isBounce {
			t.Errorf("ParseMailBounce(%s) = %+v", line, bounce)
		}
	}
}

// Rule: the address of a failed SMTP sign-in stands in brackets directly before the colon of
// "535 Incorrect authentication data", and the name between " (set_id=" and the ")" that ends the
// line; what a client typed comes after that colon and gives neither.
func TestParseSMTPSignInFailure(t *testing.T) {
	moment := time.Date(2026, time.December, 13, 9, 1, 2, 0, serverZone)
	loopback := netip.MustParseAddr("127.0.0.1")
	tests := []struct {
		line     string
		wantName string
	}{
		// A greeting that holds a bracket, as an address literal does, leaves the address alone.
		{"2026-12-13 09:01:02 plain authenticator failed for H=([9.9.9.9]) [127.0.0.1]: 535 Incorrect authentication data (set_id=a)", "a"},
		{"2026-12-13 09:01:02 dovecot_plain authenticator failed for H=(x) [127.0.0.1]: 535 Incorrect authentication data (set_id=info@alice.test)", "info@alice.test"},
		{"2026-12-13 09:01:02 plain authenticator failed for H=(x) [127.0.0.1]: 535 Incorrect authentication data (set_id=x] A=y (set_id=z) [9.9.9.9)", "x] A=y (set_id=z) [9.9.9.9"},
		{"2026-12-13 09:01:02 plain authenticator failed for H=(x) [127.0.0.1]: 535 Incorrect authentication data", ""},
		{"2026-12-13 09:01:02 plain authenticator failed for H=(x) [127.0.0.1]: 535 Incorrect authentication data (set_id=open", ""},
	}
	for _, test := range tests {
		failure, isFailure := ParseSMTPSignInFailure(test.line, serverZone)
		if !isFailure || failure.Address != loopback || failure.Name != test.wantName || failure.Tries != 1 || !failure.Moment.Equal(moment) {
			t.Errorf("ParseSMTPSignInFailure(%s) = %+v, %v; want 127.0.0.1 and %q", test.line, failure, isFailure, test.wantName)
		}
	}
	refused := []string{
		"2026-12-13 09:01:02 plain authenticator failed for H=(x) [127.0.0.1]: 435 Unable to authenticate at present",
		"2026-12-13 09:01:02 plain authenticator failed for H=(x) 127.0.0.1: 535 Incorrect authentication data",
		"2026-12-13 09:01:02 plain authenticator failed for H=(x) [host]: 535 Incorrect authentication data",
		"2026-12-13 09:01:02 1xbrX5-0000000010w-0Xh5 <= a@b H=(x) [9.9.9.9] P=esmtp S=1 for authenticator failed for [1.2.3.4]: 535 Incorrect authentication data",
		"plain authenticator failed for H=(x) [127.0.0.1]: 535 Incorrect authentication data",
	}
	for _, line := range refused[:4] {
		if failure, isFailure := ParseSMTPSignInFailure(line, serverZone); isFailure {
			t.Errorf("ParseSMTPSignInFailure(%s) = %+v", line, failure)
		}
	}
	if _, isFailure := ParseSMTPSignInFailure(refused[4], serverZone); isFailure {
		t.Error("a line without a moment was taken")
	}
}
