package logparse

import (
	"reflect"
	"strings"
	"testing"
)

// Rule: a df row is seven fields separated by runs of spaces and the mount point as the rest of
// the line; an inode count of "-" is 0.
func TestParseDFRow(t *testing.T) {
	taken := map[string]FileSystem{
		// Seen with GNU df 9.7.
		"/dev/sda2                         ext4     2040373248     192352256   1723871232   131072     343 /boot": {
			Source: "/dev/sda2", Type: "ext4", Size: 2040373248, Used: 192352256, Available: 1723871232, Inodes: 131072, InodesUsed: 343, MountPoint: "/boot"},
		"10.0.0.8:/Vault                   nfs4  2000399892480 1626961084416 371843923968        0       0 /mnt/vault": {
			Source: "10.0.0.8:/Vault", Type: "nfs4", Size: 2000399892480, Used: 1626961084416, Available: 371843923968, MountPoint: "/mnt/vault"},
		"/dev/sdb1 xfs 100 50 50 10 5 /mnt/my disk": {
			Source: "/dev/sdb1", Type: "xfs", Size: 100, Used: 50, Available: 50, Inodes: 10, InodesUsed: 5, MountPoint: "/mnt/my disk"},
		"/dev/sdc1 vfat 100 50 50 - - /boot/efi": {
			Source: "/dev/sdc1", Type: "vfat", Size: 100, Used: 50, Available: 50, MountPoint: "/boot/efi"},
	}
	for line, want := range taken {
		if got, isRow := ParseDFRow(line); !isRow || got != want {
			t.Errorf("ParseDFRow(%q) = %+v, %v; want %+v", line, got, isRow, want)
		}
	}
	refused := map[string]string{
		"the heading":                        "Filesystem     Type      1B-blocks       Used      Avail   Inodes   IUsed Mounted on",
		"the old five fields":                "/dev/sda1 ext4 100 50 50 /",
		"no mount point":                     "/dev/sda1 ext4 100 50 50 10 5",
		"a space at the end, no mount point": "/dev/sda1 ext4 100 50 50 10 5 ",
		"a dash for a size":                  "/dev/sda1 ext4 100 - 50 10 5 /",
		"a sign":                             "/dev/sda1 ext4 +100 50 50 10 5 /",
		"an inode count with a sign":         "/dev/sda1 ext4 100 50 50 10 +5 /",
		"a number too big":                   "/dev/sda1 ext4 18446744073709551616 50 50 10 5 /",
		"an inode count too big":             "/dev/sda1 ext4 100 50 50 18446744073709551616 5 /",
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
