package filerules

import (
	"strings"
	"testing"
)

func TestCheckFTPLocalPart(t *testing.T) {
	taken := []string{
		"a",
		"9",
		"bob",
		"web.master",
		"web_master",
		"web-master",
		"a.",
		"a-",
		"anonymous1",
		"ftp2",
		"ftps",
		strings.Repeat("a", 32),
	}
	refused := []string{
		"",
		"anonymous",
		"ftp",
		".bob",
		"_bob",
		"-bob",
		"Bob",
		"bob@example.com",
		"bob:x",
		"bob\n",
		"bob\x00",
		"bob smith",
		"bob/x",
		"bøb",
		"bob\xff",
		strings.Repeat("a", 33),
	}
	checkEach(t, "CheckFTPLocalPart", CheckFTPLocalPart, taken, refused)
}

func TestFTPSignInName(t *testing.T) {
	if got := FTPSignInName("bob", "example.com"); got != "bob@example.com" {
		t.Errorf("FTPSignInName = %q, want bob@example.com", got)
	}
}

func TestCheckFTPPassword(t *testing.T) {
	// Every byte a password may hold, in order: 94 of them.
	var allPrintable strings.Builder
	for character := byte(0x21); character <= 0x7E; character++ {
		allPrintable.WriteByte(character)
	}
	taken := []string{
		strings.Repeat("a", 12),
		strings.Repeat("a", 128),
		allPrintable.String(),
		`"quote'\back:colon$`,
		"!!!!!!!!!!!!",
		"~~~~~~~~~~~~",
	}
	refused := []string{
		"",
		strings.Repeat("a", 11),
		strings.Repeat("a", 129),
		"correct horse battery",
		"abcdefghijkl\n",
		"abcdef\nghijkl",
		"abcdefghijkl\r",
		"abcdefghijk\x00",
		"abcdefghijk\t",
		"abcdefghijk\x7f",
		"abcdefghijké",
		"ééééééé",
		"abcdefghijk\xff",
	}
	checkEach(t, "CheckFTPPassword", CheckFTPPassword, taken, refused)
}

func TestCheckAccess(t *testing.T) {
	for _, access := range []Access{"domain", "ftp", "user"} {
		if err := CheckAccess(access); err != nil {
			t.Errorf("CheckAccess(%q) = %v, want it taken", access, err)
		}
	}
	for _, access := range []Access{"", "main", "Domain", "custom", "user "} {
		if err := CheckAccess(access); err == nil {
			t.Errorf("CheckAccess(%q) was taken, want it refused", access)
		}
	}
}

func TestChoosableAccessesBeginWithDomain(t *testing.T) {
	if len(ChoosableAccesses) != 3 || ChoosableAccesses[0] != AccessDomain {
		t.Errorf("ChoosableAccesses = %q, want domain first of three", ChoosableAccesses)
	}
}

func TestAccessFolder(t *testing.T) {
	tests := []struct {
		access Access
		folder string
	}{
		{AccessMain, "/home/alice"},
		{AccessDomain, "/home/alice/domains/example.com"},
		{AccessFTP, "/home/alice/domains/example.com/public_ftp"},
		{AccessUser, "/home/alice/domains/example.com/public_html/bob"},
	}
	for _, test := range tests {
		folder, err := test.access.Folder("alice", "example.com", "bob")
		if err != nil || folder != test.folder {
			t.Errorf("%q.Folder = %q, %v; want %q", test.access, folder, err, test.folder)
		}
	}
	for _, access := range []Access{"", "custom", "Main"} {
		if folder, err := access.Folder("alice", "example.com", "bob"); err == nil {
			t.Errorf("%q.Folder = %q, want it refused", access, folder)
		}
	}
}
