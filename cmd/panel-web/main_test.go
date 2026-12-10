package main

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
)

func TestIsOnThisMachineOnly(t *testing.T) {
	tests := map[string]bool{
		"127.0.0.1:2222":     true,
		"127.0.0.53:80":      true,
		"[::1]:2222":         true,
		"0.0.0.0:2222":       false,
		":2222":              false,
		"[::]:2222":          false,
		"203.0.113.10:2222":  false,
		"localhost:2222":     false,
		"panel.example:2222": false,
		"127.0.0.1":          false,
		"":                   false,
	}
	for listenAddress, want := range tests {
		if got := isOnThisMachineOnly(listenAddress); got != want {
			t.Errorf("isOnThisMachineOnly(%q) = %v, want %v", listenAddress, got, want)
		}
	}
}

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
