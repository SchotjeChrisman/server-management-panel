package logparse

import (
	"reflect"
	"strings"
	"testing"
)

// Rule: a df row is five fields separated by runs of spaces and the mount point as the rest of
// the line.
func TestParseDFRow(t *testing.T) {
	taken := map[string]FileSystem{
		"/dev/sda1      ext4     1023303680  205213696  765562880 /": {
			Source: "/dev/sda1", Type: "ext4", Size: 1023303680, Used: 205213696, Available: 765562880, MountPoint: "/"},
		"/dev/sdb1 xfs 100 50 50 /mnt/my disk": {
			Source: "/dev/sdb1", Type: "xfs", Size: 100, Used: 50, Available: 50, MountPoint: "/mnt/my disk"},
		"tmpfs          tmpfs      8388608          0    8388608 /run/user/0": {
			Source: "tmpfs", Type: "tmpfs", Size: 8388608, Available: 8388608, MountPoint: "/run/user/0"},
	}
	for line, want := range taken {
		if got, isRow := ParseDFRow(line); !isRow || got != want {
			t.Errorf("ParseDFRow(%q) = %+v, %v; want %+v", line, got, isRow, want)
		}
	}
	refused := map[string]string{
		"the heading":                        "Filesystem     Type      1B-blocks       Used      Avail Mounted on",
		"no mount point":                     "/dev/sda1 ext4 100 50 50",
		"a space at the end, no mount point": "/dev/sda1 ext4 100 50 50 ",
		"a dash":                             "/dev/sda1 ext4 100 - 50 /",
		"a sign":                             "/dev/sda1 ext4 +100 50 50 /",
		"a number too big":                   "/dev/sda1 ext4 18446744073709551616 50 50 /",
		"nothing":                            "",
	}
	for what, line := range refused {
		if got, isRow := ParseDFRow(line); isRow {
			t.Errorf("%s: taken as %+v, want it skipped", what, got)
		}
	}
}

// Rule: systemctl show prints one block of Name=value lines per unit, the blocks separated by an
// empty line; a value is the rest of the line after the first "=".
func TestParseShowBlocks(t *testing.T) {
	output := strings.Join([]string{
		"Id=apache2.service",
		"LoadState=loaded",
		"ActiveState=active",
		"MemoryCurrent=25165824",
		"ActiveEnterTimestamp=@1796956781",
		"",
		"Id=spamd.service",
		"LoadState=not-found",
		"Description=a=b",
		"a line without a sign",
		"=nameless",
		"",
	}, "\n")
	want := []map[string]string{
		{"Id": "apache2.service", "LoadState": "loaded", "ActiveState": "active", "MemoryCurrent": "25165824", "ActiveEnterTimestamp": "@1796956781"},
		{"Id": "spamd.service", "LoadState": "not-found", "Description": "a=b"},
	}
	if got := ParseShowBlocks(output); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseShowBlocks = %v, want %v", got, want)
	}
	if got := ParseShowBlocks("ActiveState=inactive\nResult=success"); !reflect.DeepEqual(got, []map[string]string{{"ActiveState": "inactive", "Result": "success"}}) {
		t.Errorf("one block without a line feed at the end: %v", got)
	}
	if got := ParseShowBlocks(""); got != nil {
		t.Errorf("no output: %v", got)
	}
}
