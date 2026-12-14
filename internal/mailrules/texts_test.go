package mailrules

import (
	"strings"
	"testing"
)

func TestCheckReplyText(t *testing.T) {
	tests := []struct {
		name   string
		typed  string
		stored string
		taken  bool
	}{
		{"one letter", "a", "a", true},
		{"lines", "Away until Monday.\nJo", "Away until Monday.\nJo", true},
		{"a browser's line ends", "Away.\r\nJo", "Away.\nJo", true},
		{"markup and Exim's signs are text", "<b>${run{/bin/id}}</b> | : ;", "<b>${run{/bin/id}}</b> | : ;", true},
		{"exactly 4096 bytes", strings.Repeat("a", 4096), strings.Repeat("a", 4096), true},
		{"4096 bytes after the line ends are made line feeds", strings.Repeat("a\r\n", 2048), strings.Repeat("a\n", 2048), true},
		{"2048 letters of two bytes", strings.Repeat("é", 2048), strings.Repeat("é", 2048), true},

		{"nothing", "", "", false},
		{"spaces and line feeds only", " \n ", "", false},
		{"4097 bytes", strings.Repeat("a", 4097), "", false},
		{"2049 letters of two bytes", strings.Repeat("é", 2049), "", false},
		{"a tab", "a\tb", "", false},
		{"a lone carriage return", "a\rb", "", false},
		{"a NUL", "a\x00b", "", false},
		{"not UTF-8", "a\xffb", "", false},
	}
	for _, test := range tests {
		stored, err := CheckReplyText(test.typed)
		if taken := err == nil; stored != test.stored || taken != test.taken {
			t.Errorf("%s: CheckReplyText = %q, %v; want %q, taken %v", test.name, stored, err, test.stored, test.taken)
		}
	}
}

func TestCheckSubject(t *testing.T) {
	taken := []string{"a", "Reset your password", "Grüße", strings.Repeat("a", 200), strings.Repeat("é", 100)}
	refused := []string{"", "   ", strings.Repeat("a", 201), strings.Repeat("é", 101), "a\nBcc: x@example.com", "a\r\nb", "a\tb"}
	checkEach(t, "CheckSubject", CheckSubject, taken, refused)
}

func TestCheckMessageText(t *testing.T) {
	taken := []string{"a", "line\nline", strings.Repeat("a", 16384), strings.Repeat("é", 8192)}
	refused := []string{"", "\n\n", strings.Repeat("a", 16385), strings.Repeat("é", 8193), "a\rb", "a\x00"}
	checkEach(t, "CheckMessageText", CheckMessageText, taken, refused)
}
