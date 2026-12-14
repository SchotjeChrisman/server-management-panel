package totp

import (
	"testing"
	"time"
)

// The key of RFC 6238's test vectors for SHA-1.
var rfcKey = []byte("12345678901234567890")

func TestCodeAgainstTheVectorsOfRFC6238(t *testing.T) {
	tests := []struct {
		unixTime int64
		want     string
	}{
		{59, "94287082"},
		{1111111109, "07081804"},
		{1111111111, "14050471"},
		{1234567890, "89005924"},
		{2000000000, "69279037"},
		{20000000000, "65353130"},
	}
	for _, test := range tests {
		if got := Code(rfcKey, Step(time.Unix(test.unixTime, 0)), 8); got != test.want {
			t.Errorf("the code at %d is %s, want %s", test.unixTime, got, test.want)
		}
	}
}

func TestCodeKeepsItsLeadingZeros(t *testing.T) {
	if got := Code(rfcKey, Step(time.Unix(1111111109, 0)), Digits); got != "081804" {
		t.Errorf("the six-digit code is %q, want 081804", got)
	}
}

func TestAcceptedStep(t *testing.T) {
	now := time.Unix(1_800_000_015, 0)
	current := Step(now)
	codeOf := func(step int64) string { return Code(rfcKey, step, Digits) }
	spaced := codeOf(current)[:3] + " " + codeOf(current)[3:]

	tests := []struct {
		name         string
		typed        string
		lastAccepted int64
		wantStep     int64
		wantAccepted bool
	}{
		{"the step of now", codeOf(current), 0, current, true},
		{"the step before", codeOf(current - 1), 0, current - 1, true},
		{"the step after", codeOf(current + 1), 0, current + 1, true},
		{"two steps before", codeOf(current - 2), 0, 0, false},
		{"two steps after", codeOf(current + 2), 0, 0, false},
		{"typed with a space", spaced, 0, current, true},
		{"the step that was accepted last", codeOf(current), current, 0, false},
		{"a step before the one accepted last", codeOf(current - 1), current, 0, false},
		{"the step after the one accepted last", codeOf(current + 1), current, current + 1, true},
		{"five digits", codeOf(current)[:5], 0, 0, false},
		{"seven digits", codeOf(current) + "0", 0, 0, false},
		{"a letter", "12345a", 0, 0, false},
		{"digits that are not ASCII", "１２３４５６", 0, 0, false},
		{"a tab in it", codeOf(current)[:3] + "\t" + codeOf(current)[3:], 0, 0, false},
		{"nothing", "", 0, 0, false},
	}
	for _, test := range tests {
		step, isAccepted := AcceptedStep(rfcKey, test.typed, now, test.lastAccepted)
		if step != test.wantStep || isAccepted != test.wantAccepted {
			t.Errorf("%s: step %d accepted %v, want step %d accepted %v", test.name, step, isAccepted, test.wantStep, test.wantAccepted)
		}
	}
}

func TestAcceptedStepWithAnotherKey(t *testing.T) {
	now := time.Unix(1_800_000_015, 0)
	otherKey := []byte("09876543210987654321")
	if _, isAccepted := AcceptedStep(otherKey, Code(rfcKey, Step(now), Digits), now, 0); isAccepted {
		t.Error("the code of one key was accepted for another")
	}
}

func TestKeyAndLink(t *testing.T) {
	if got := EncodeKey(rfcKey); got != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" {
		t.Errorf("the key reads %q", got)
	}
	const want = "otpauth://totp/Server%20Panel:alice?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=Server%20Panel"
	if got := Link("Server Panel", "alice", rfcKey); got != want {
		t.Errorf("the link is\n%s\nwant\n%s", got, want)
	}
}
