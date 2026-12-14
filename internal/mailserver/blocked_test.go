package mailserver

import (
	"regexp"
	"testing"
)

func TestBlockedPatternMatchesTheTriedCases(t *testing.T) {
	tests := []struct {
		name         string
		words        []string
		isAdultOn    bool
		wantPattern  string
		caught, kept []string
	}{
		{name: "nothing", wantPattern: ""},
		{
			name: "words", words: []string{"casino", "cheap pills"}, wantPattern: `(?i)\b(?:casino|cheap pills)\b`,
			caught: []string{"Win at the CASINO: today", "Hello: buy Cheap Pills now", "Hi: casino-night"},
			kept:   []string{"Hello: cheap  pills", "Hello: an ordinary message", "Hi: casinos", "Hi: thecasino"},
		},
		{
			name: "a short word", words: []string{"ab"},
			caught: []string{"ab: hello", "Hello: AB.", "Hello: (ab)"},
			kept:   []string{"about: hello", "Hello: lab tab", "Hello: abc"},
		},
		{
			name: "adult filter", isAdultOn: true,
			caught: []string{"xxx: hello", "Hello: see XXX", "Hello: naked pics inside"},
			kept:   []string{"xxxy: hello", "Hello: pornxxx", "Hello: an ordinary message"},
		},
		{
			name: "words and adult filter", words: []string{"casino"}, isAdultOn: true,
			caught: []string{"Hello: casino", "Hello: porn", "Hello: casino xxx"},
			kept:   []string{"Hello: xxxy", "Hello: casinoxxx"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pattern := blockedPattern(test.words, test.isAdultOn)
			if test.wantPattern != "" || pattern == "" {
				if pattern != test.wantPattern {
					t.Fatalf("pattern %q, want %q", pattern, test.wantPattern)
				}
			}
			if pattern == "" {
				return
			}
			compiled := regexp.MustCompile(pattern)
			for _, text := range test.caught {
				if !compiled.MatchString(text) {
					t.Errorf("%q is not caught", text)
				}
			}
			for _, text := range append(test.kept, "") {
				if compiled.MatchString(text) {
					t.Errorf("%q is caught", text)
				}
			}
		})
	}
}
