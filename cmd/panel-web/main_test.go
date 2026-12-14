package main

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"serverpanel/internal/rootapi"
)

func TestReadPassword(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"a line", "a long password\n", "a long password"},
		{"no line end", "a long password", "a long password"},
		{"a Windows line end", "a long password\r\n", "a long password"},
		{"only the first line", "first line\nsecond line\n", "first line"},
		{"spaces are kept", "  spaced out  \n", "  spaced out  "},
		{"nothing", "", ""},
	}
	for _, test := range tests {
		got, err := readPassword(strings.NewReader(test.input))
		if err != nil || got != test.want {
			t.Errorf("%s: %q, %v, want %q", test.name, got, err, test.want)
		}
	}
}

func TestReadPasswordFromBrokenInput(t *testing.T) {
	broken := errors.New("the input broke")
	if _, err := readPassword(iotest.ErrReader(broken)); !errors.Is(err, broken) {
		t.Errorf("error %v, want the input's", err)
	}
}

// Rule: the notice of security updates at 00:10 counts the waiting updates that are security
// updates and no others, so a list without one tells nobody.
func TestSecurityUpdatesAreCountedAmongTheWaiting(t *testing.T) {
	waiting := func(isSecurity ...bool) rootapi.Updates {
		var updates rootapi.Updates
		for _, is := range isSecurity {
			updates.Waiting = append(updates.Waiting, rootapi.WaitingUpdate{Package: "tar", IsSecurity: is})
		}
		return updates
	}
	for want, updates := range map[int]rootapi.Updates{
		0: waiting(), 1: waiting(false, true, false), 3: waiting(true, true, true),
	} {
		if got := securityUpdatesIn(updates); got != want {
			t.Errorf("%d of %d waiting updates are security updates, counted %d", want, len(updates.Waiting), got)
		}
	}
	if got := securityUpdatesIn(waiting(false, false)); got != 0 {
		t.Errorf("two ordinary updates counted %d security updates, want 0", got)
	}
}
