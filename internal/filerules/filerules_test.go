package filerules

import "testing"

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
		{"ticked rows", MaxTickedNames, 100},
		{"bytes the editor takes", MaxEditorBytes, 1048576},
		{"entries of a listing", MaxListedEntries, 10000},
		{"entries of a copy", MaxCopiedEntries, 100000},
	}
	for _, test := range caps {
		if test.cap != test.want {
			t.Errorf("cap on %s = %d, want %d", test.name, test.cap, test.want)
		}
	}
}
