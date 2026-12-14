package filerules

import (
	"fmt"
	"strings"
	"testing"
)

var (
	name255 = strings.Repeat("a", 255)
	name256 = strings.Repeat("a", 256)
)

func TestCheckFileName(t *testing.T) {
	taken := []string{
		"index.html",
		"a",
		".htaccess",
		"...",
		".panel-0123456789abcdef.tmp",
		"copy-of-index.html",
		"-rf",
		"--help",
		"my file.txt",
		" ",
		`it's "quoted"`,
		`back\slash`,
		"a:b",
		"${HOME}",
		"$(reboot)",
		"*",
		"résumé.pdf",
		"a b",
		name255,
		strings.Repeat("é", 127) + "a",
	}
	refused := []string{
		"",
		".",
		"..",
		"a/b",
		"/",
		"/etc",
		"a/",
		"../a",
		"a\x00b",
		"a\nb",
		"a\rb",
		"a\tb",
		"a\x1bb",
		"a\x7fb",
		"a\u0085b",
		"a\u009fb",
		"a\xffb",
		"\xc3",
		name256,
		strings.Repeat("é", 128),
	}
	checkEach(t, "CheckFileName", CheckFileName, taken, refused)
	for _, name := range taken {
		if !IsFileName(name) {
			t.Errorf("IsFileName(%q) = false, want true", name)
		}
	}
	for _, name := range refused {
		if IsFileName(name) {
			t.Errorf("IsFileName(%q) = true, want false", name)
		}
	}
}

func TestCheckPath(t *testing.T) {
	// Eleven names of 203 bytes each with its slash are 2244 bytes; cut short, the last name is
	// what is left.
	longPath := strings.Repeat(strings.Repeat("a", 203)+"/", 11)
	path2048, path2049 := longPath[:2048], longPath[:2049]
	if len(path2048) != 2048 || strings.HasSuffix(path2048, "/") || strings.HasSuffix(path2049, "/") {
		t.Fatal("the long paths of this test are not as meant")
	}
	names32 := strings.Repeat("a/", 31) + "a"
	names33 := strings.Repeat("a/", 32) + "a"
	taken := []string{
		"",
		"public_html",
		"domains/example.com/public_html",
		".hidden/my folder/-x",
		"a/.../b",
		names32,
		path2048,
		name255 + "/" + name255,
	}
	refused := []string{
		"/",
		"/public_html",
		"public_html/",
		"a//b",
		"//a",
		"..",
		".",
		"a/../b",
		"a/./b",
		"../etc",
		"a/..",
		"a/b\x00c",
		"a/b\nc",
		"a/\xff",
		"a/" + name256,
		names33,
		path2049,
	}
	checkEach(t, "CheckPath", CheckPath, taken, refused)
}

func TestCheckTickedNames(t *testing.T) {
	someNames := func(count int) []string {
		names := make([]string, count)
		for index := range names {
			names[index] = fmt.Sprintf("file-%d", index)
		}
		return names
	}
	tests := []struct {
		name  string
		names []string
		taken bool
	}{
		{"one name", []string{"index.html"}, true},
		{"names that differ in case", []string{"a", "A"}, true},
		{"100 names", someNames(100), true},

		{"no name", nil, false},
		{"an empty list", []string{}, false},
		{"101 names", someNames(101), false},
		{"a name twice", []string{"a", "b", "a"}, false},
		{"a name with a slash", []string{"index.html", "a/b"}, false},
		{"a name that is two dots", []string{".."}, false},
		{"an empty name", []string{""}, false},
	}
	for _, test := range tests {
		err := CheckTickedNames(test.names)
		if taken := err == nil; taken != test.taken {
			t.Errorf("%s: CheckTickedNames = %v, want taken %v", test.name, err, test.taken)
		}
	}
}
