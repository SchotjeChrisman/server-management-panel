package main

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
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
