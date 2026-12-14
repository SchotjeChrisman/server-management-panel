package filerules

import (
	"io/fs"
	"testing"
)

func TestParsePermission(t *testing.T) {
	tests := []struct {
		digits string
		mode   fs.FileMode
		taken  bool
	}{
		{"644", 0o644, true},
		{"755", 0o755, true},
		{"000", 0, true},
		{"777", 0o777, true},
		{"007", 0o007, true},

		{"", 0, false},
		{"64", 0, false},
		{"0644", 0, false},
		{"4755", 0, false},
		{"2755", 0, false},
		{"1777", 0, false},
		{"888", 0, false},
		{"648", 0, false},
		{"+64", 0, false},
		{"-64", 0, false},
		{" 64", 0, false},
		{"64 ", 0, false},
		{"6_4", 0, false},
		{"0o7", 0, false},
		{"rwx", 0, false},
		{"٦٤٤", 0, false},
	}
	for _, test := range tests {
		mode, err := ParsePermission(test.digits)
		if taken := err == nil; taken != test.taken || mode != test.mode {
			t.Errorf("ParsePermission(%q) = %v, %v; want %v, taken %v", test.digits, mode, err, test.mode, test.taken)
		}
	}
}

func TestShowPermission(t *testing.T) {
	tests := []struct {
		mode fs.FileMode
		want string
	}{
		{0o644, "644"},
		{0, "000"},
		{0o007, "007"},
		{fs.ModeDir | 0o755, "755"},
		{fs.ModeSetuid | 0o755, "4755"},
		{fs.ModeSetgid | 0o755, "2755"},
		{fs.ModeSticky | fs.ModeDir | 0o777, "1777"},
		{fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky, "7000"},
	}
	for _, test := range tests {
		if got := ShowPermission(test.mode); got != test.want {
			t.Errorf("ShowPermission(%v) = %q, want %q", test.mode, got, test.want)
		}
		if !IsShownPermission(test.want) {
			t.Errorf("IsShownPermission(%q) = false, want true", test.want)
		}
	}
	for _, text := range []string{"", "64", "0644", "888", "8755", "47555", "+644", "rwx"} {
		if IsShownPermission(text) {
			t.Errorf("IsShownPermission(%q) = true, want false", text)
		}
	}
}
