package plaintext

import (
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	oneLine := Rule{MinLength: 1, MaxLength: 5}
	severalLines := Rule{MinLength: 1, MaxLength: 5, SeveralLines: true}
	mayBeEmpty := Rule{MinLength: 0, MaxLength: 5, SeveralLines: true}

	tests := []struct {
		name   string
		rule   Rule
		typed  string
		stored string
		taken  bool
	}{
		{"a word", oneLine, "hello", "hello", true},
		{"one character", oneLine, "a", "a", true},
		{"spaces at both ends are kept", oneLine, " a ", " a ", true},
		{"markup is text like any other", oneLine, "<b>", "<b>", true},
		{"five characters of several bytes each", oneLine, "ééééé", "ééééé", true},
		{"six characters", oneLine, "éééééé", "", false},
		{"six ASCII characters", oneLine, "abcdef", "", false},
		{"nothing", oneLine, "", "", false},
		{"spaces only", oneLine, "   ", "", false},
		{"not UTF-8", oneLine, "a\xffb", "", false},
		{"a NUL", oneLine, "a\x00b", "", false},
		{"a tab", oneLine, "a\tb", "", false},
		{"an escape", oneLine, "a\x1bb", "", false},
		{"a delete", oneLine, "a\x7fb", "", false},
		{"U+0085", oneLine, "a\u0085b", "", false},
		{"U+009F", oneLine, "a\u009fb", "", false},
		{"U+00A0 is no control character", oneLine, "a\u00a0b", "a\u00a0b", true},
		{"a line feed in one line", oneLine, "a\nb", "", false},
		{"a browser's line end in one line", oneLine, "a\r\nb", "", false},

		{"a line feed", severalLines, "a\nb", "a\nb", true},
		{"a browser's line end becomes a line feed", severalLines, "a\r\nb", "a\nb", true},
		{"a browser's line end counts as one character", severalLines, "ab\r\ncd", "ab\ncd", true},
		{"a lone carriage return", severalLines, "a\rb", "", false},
		{"a carriage return before a browser's line end", severalLines, "a\r\r\nb", "", false},
		{"a tab in several lines", severalLines, "a\tb", "", false},
		{"U+0085 in several lines", severalLines, "a\u0085b", "", false},
		{"line feeds and spaces only", severalLines, " \n \n", "", false},
		{"six characters in several lines", severalLines, "ab\ncde", "", false},

		{"nothing where nothing is allowed", mayBeEmpty, "", "", true},
		{"spaces only where nothing is allowed", mayBeEmpty, "  ", "", false},
	}
	for _, test := range tests {
		stored, err := test.rule.Check(test.typed)
		if taken := err == nil; taken != test.taken || stored != test.stored {
			t.Errorf("%s: Check(%q) = %q, %v; want %q, taken %v", test.name, test.typed, stored, err, test.stored, test.taken)
		}
	}
}

func TestCheckCountsCharactersNotBytes(t *testing.T) {
	message := Rule{MinLength: 1, MaxLength: 5000, SeveralLines: true}
	if _, err := message.Check(strings.Repeat("€", 5000)); err != nil {
		t.Errorf("5000 characters of three bytes each: %v", err)
	}
	if _, err := message.Check(strings.Repeat("€", 5001)); err == nil {
		t.Error("5001 characters were taken")
	}
}
