package siterules

import (
	"slices"
	"strings"
	"testing"
)

func TestCheckErrorPageCode(t *testing.T) {
	codes := []int{401, 403, 404, 500}
	if got := ErrorPageCodes(); !slices.Equal(got, codes) {
		t.Errorf("ErrorPageCodes() = %v, want %v", got, codes)
	}
	for _, code := range codes {
		if err := CheckErrorPageCode(code); err != nil {
			t.Errorf("CheckErrorPageCode(%d) = %v, want it taken", code, err)
		}
	}
	for _, code := range []int{0, -404, 200, 301, 400, 402, 405, 410, 501, 502, 503, 4040} {
		if err := CheckErrorPageCode(code); err == nil {
			t.Errorf("CheckErrorPageCode(%d) was taken, want it refused", code)
		}
	}
}

func TestCheckErrorPageText(t *testing.T) {
	taken := []string{
		"<h1>Not found</h1>",
		"a",
		" ",
		"line\nline\n\n\ttab",
		`<!--#include virtual="/x" --> "quotes" \ ${APACHE_RUN_USER} %{file:/etc/passwd}`,
		"é€ and U+00A0: .",
		strings.Repeat("a", 16384),
		strings.Repeat("€", 5461),
	}
	refused := []string{
		"",
		strings.Repeat("a", 16385),
		strings.Repeat("€", 5462),
		"a\rb",
		"a\r\nb",
		"a\x00b",
		"a\x08b",
		"a\x0bb",
		"a\x1bb",
		"a\x7fb",
		"a\u0085b",
		"a\u009fb",
		"a\xffb",
		"\xc3",
	}
	checkEach(t, "CheckErrorPageText", CheckErrorPageText, taken, refused)
}

func TestErrorPageTextFromForm(t *testing.T) {
	// 8192 lines of one letter: 24576 bytes as the browser sends them, 16384 as stored.
	fullOfLines := strings.Repeat("a\r\n", 8192)
	tests := []struct {
		name  string
		typed string
		text  string
		taken bool
	}{
		{"one line", "<h1>Gone</h1>", "<h1>Gone</h1>", true},
		{"a browser's line ends become line feeds", "a\r\nb\r\n", "a\nb\n", true},
		{"line feeds stay", "a\nb", "a\nb", true},
		{"the size is counted as stored", fullOfLines, strings.Repeat("a\n", 8192), true},
		{"one byte more than fits", fullOfLines + "a", "", false},
		{"a lone carriage return", "a\rb", "", false},
		{"a carriage return before a browser's line end", "a\r\r\nb", "", false},
		{"nothing", "", "", false},
		{"a NUL", "a\x00b", "", false},
		{"bytes that are no UTF-8", "a\xffb", "", false},
	}
	for _, test := range tests {
		text, err := ErrorPageTextFromForm(test.typed)
		if taken := err == nil; taken != test.taken || text != test.text {
			t.Errorf("%s: ErrorPageTextFromForm = %d bytes, %v; want %d bytes, taken %v", test.name, len(text), err, len(test.text), test.taken)
		}
	}
}
