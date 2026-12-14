package filerules

import (
	"strings"
	"testing"
)

func TestCheckEditorText(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		wantErr error
	}{
		{"nothing", "", nil},
		{"the HTML template", "<!doctype html>\n<html lang=\"en\">\n</html>\n", nil},
		{"tabs and carriage returns", "a\tb\r\nc\rd", nil},
		{"other control characters", "\x1b[0m\x7f\u0085", nil},
		{"letters of several bytes", "résumé €", nil},
		{"exactly the editor's size", strings.Repeat("a", 1048576), nil},
		{"the editor's size in letters of two bytes", strings.Repeat("é", 524288), nil},

		{"one byte over the editor's size", strings.Repeat("a", 1048577), errEditorTextTooLarge},
		{"a letter of two bytes over the editor's size", strings.Repeat("a", 1048575) + "é", errEditorTextTooLarge},
		{"a zero byte", "a\x00b", errNotEditorText},
		{"bytes that are not UTF-8", "a\xffb", errNotEditorText},
		{"half a letter at the end", "caf\xc3", errNotEditorText},
		{"a byte order mark of UTF-16", "\xff\xfea\x00", errNotEditorText},
	}
	for _, test := range tests {
		if err := CheckEditorText(test.text); err != test.wantErr {
			t.Errorf("%s: CheckEditorText = %v, want %v", test.name, err, test.wantErr)
		}
	}
}
