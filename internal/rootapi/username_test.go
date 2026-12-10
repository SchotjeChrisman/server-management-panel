package rootapi

import (
	"errors"
	"testing"
)

func TestValidUsername(t *testing.T) {
	tests := []struct {
		name    string
		isValid bool
	}{
		{"abcd", true},
		{"abcdefgh", true},
		{"a123", true},
		{"user1", true},
		{"z9z9z9z9", true},

		{"", false},
		{"abc", false},
		{"abcdefghi", false},
		{"1abc", false},
		{"1234", false},
		{"Abcd", false},
		{"abcD", false},
		{"ab-cd", false},
		{"ab_cd", false},
		{"ab.cd", false},
		{"ab cd", false},
		{" abcd", false},
		{"abcd ", false},
		{"abcd\n", false},
		{"abc\x00", false},
		{"abc/", false},
		{"../a", false},
		{"-abc", false},
		{"äbc", false},
		{"abcé", false},

		{"root", false},
		{"panel", false},
		{"mysql", false},
		{"postfix", false},
		{"dovecot", false},
		{"named", false},
		{"nginx", false},
		{"proftpd", false},
		{"postgres", false},
	}
	for _, test := range tests {
		err := ValidUsername(test.name)
		if test.isValid && err != nil {
			t.Errorf("ValidUsername(%q) = %v, want no error", test.name, err)
		}
		if !test.isValid && err == nil {
			t.Errorf("ValidUsername(%q) = nil, want an error", test.name)
		}
	}
}

// A reserved name that breaks the shape rule could never be asked for, so it would be dead weight in the list.
func TestReservedNamesAreRefusedOnlyForBeingReserved(t *testing.T) {
	for _, name := range reservedNames {
		err := ValidUsername(name)
		if !errors.Is(err, errReservedUsername) {
			t.Errorf("ValidUsername(%q) = %v, want %v", name, err, errReservedUsername)
		}
	}
}
