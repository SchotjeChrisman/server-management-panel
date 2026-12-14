package siterules

import (
	"strings"
	"testing"
)

// checkEach runs one rule over the values it must take and the values it must refuse.
func checkEach(t *testing.T, rule string, check func(string) error, taken, refused []string) {
	t.Helper()
	for _, value := range taken {
		if err := check(value); err != nil {
			t.Errorf("%s(%q) = %v, want it taken", rule, value, err)
		}
	}
	for _, value := range refused {
		if err := check(value); err == nil {
			t.Errorf("%s(%q) was taken, want it refused", rule, value)
		}
	}
}

func TestCaps(t *testing.T) {
	caps := []struct {
		name string
		cap  int
		want int
	}{
		{"subdomains", MaxSubdomains, 100},
		{"pointers", MaxPointers, 50},
		{"redirects", MaxRedirects, 50},
		{"mime types", MaxMimeTypes, 30},
		{"protected folders", MaxProtectedFolders, 30},
		{"users per protected folder", MaxDirectoryUsers, 50},
		{"extensions per mime type or handler", MaxExtensions, 10},
		{"extra php.ini lines", MaxExtraSettings, 20},
	}
	for _, test := range caps {
		if test.cap != test.want {
			t.Errorf("cap on %s = %d, want %d", test.name, test.cap, test.want)
		}
	}
}

func TestRepeated(t *testing.T) {
	tests := []struct {
		values     []string
		value      string
		isRepeated bool
	}{
		{nil, "", false},
		{[]string{"a"}, "", false},
		{[]string{"a", "b", "c"}, "", false},
		{[]string{"a", "A"}, "", false},
		{[]string{"a", "b", "a"}, "a", true},
		{[]string{"a", "b", "b", "a"}, "b", true},
		{[]string{"", ""}, "", true},
	}
	for _, test := range tests {
		value, isRepeated := Repeated(test.values)
		if value != test.value || isRepeated != test.isRepeated {
			t.Errorf("Repeated(%q) = %q, %v; want %q, %v", test.values, value, isRepeated, test.value, test.isRepeated)
		}
	}
}

func TestWholeNumber(t *testing.T) {
	tests := []struct {
		text     string
		number   int
		isNumber bool
	}{
		{"0", 0, true},
		{"7", 7, true},
		{"300", 300, true},
		{"2147483647", 2147483647, true},

		{"", 0, false},
		{"00", 0, false},
		{"07", 0, false},
		{"+7", 0, false},
		{"-7", 0, false},
		{" 7", 0, false},
		{"7 ", 0, false},
		{"7\n", 0, false},
		{"7.0", 0, false},
		{"1e3", 0, false},
		{"1_000", 0, false},
		{"0x10", 0, false},
		{"٧", 0, false},
		{"2147483648", 0, false},
		{strings.Repeat("9", 40), 0, false},
	}
	for _, test := range tests {
		number, isNumber := wholeNumber(test.text)
		if isNumber != test.isNumber || (isNumber && number != test.number) {
			t.Errorf("wholeNumber(%q) = %d, %v; want %d, %v", test.text, number, isNumber, test.number, test.isNumber)
		}
	}
}
