package rootservice

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"serverpanel/internal/rootapi"
)

func TestMaildirsizeBytesSumsTheBytesOfEveryLineAfterTheFirst(t *testing.T) {
	tests := []struct {
		content       string
		wantBytes     int64
		wantIsCounted bool
	}{
		{"0S,0C\n", 0, true},
		{"1048576S,0C\n723 1\n1500 1\n", 2223, true},
		{"0S,0C\n723 1\n-723 -1\n", 0, true},
		{"0S,0C\n723 1", 723, true},
		{"", 0, false},
		{"0S,0C\n723\n", 0, false},
		{"0S,0C\n723 1 1\n", 0, false},
		{"0S,0C\n+723 1\n", 0, false},
		{"0S,0C\n7x3 1\n", 0, false},
		{"0S,0C\n723 one\n", 0, false},
		{"0S,0C\n\n", 0, false},
		{"0S,0C\n9223372036854775807 1\n1 1\n", 0, false},
		{"0S,0C\n-9223372036854775808 1\n-1 1\n", 0, false},
	}
	for _, test := range tests {
		bytes, isCounted := maildirsizeBytes(test.content)
		if bytes != test.wantBytes || isCounted != test.wantIsCounted {
			t.Errorf("%q: got %d, %t; want %d, %t", test.content, bytes, isCounted, test.wantBytes, test.wantIsCounted)
		}
	}
}

func TestReadMailUsageCountsOnlyRegularFilesWithinTheSize(t *testing.T) {
	home := t.TempDir()
	write := func(folder, content string) {
		writeFile(t, filepath.Join(home, folder, maildirsizeFile), content)
	}
	write("", "0S,0C\n2048 1\n")
	write("domains/example.org/mail/info", "0S,0C\n700 1\n")
	write("domains/example.org/mail/large", "0S,0C\n"+strings.Repeat("1 1\n", maxMaildirsizeBytes/4))
	write("domains/example.org/mail/broken", "0S,0C\nnot a line\n")
	if err := os.MkdirAll(filepath.Join(home, "domains/example.org/mail/pipe/Maildir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(home, "domains/example.org/mail/pipe", maildirsizeFile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "domains/example.org/mail/link/Maildir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "Maildir/maildirsize"), filepath.Join(home, "domains/example.org/mail/link", maildirsizeFile)); err != nil {
		t.Fatal(err)
	}
	folders := []string{"", "domains/example.org/mail/info", "domains/example.org/mail/new", "domains/example.org/mail/large",
		"domains/example.org/mail/broken", "domains/example.org/mail/pipe", "domains/example.org/mail/link"}

	usage, err := work[map[string]int64](t, home, AccountTask{Operation: rootapi.ReadMailUsage, Paths: folders})

	want := map[string]int64{"": 2048, "domains/example.org/mail/info": 700, "domains/example.org/mail/new": 0}
	if err != nil || !reflect.DeepEqual(usage, want) {
		t.Errorf("got %v, %v; want %v", usage, err, want)
	}
}

func TestRemoveMailFoldersRemovesEachFolderWithItsMail(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, "domains/example.org/mail/old/Maildir/new/1.eml"), "mail")
	writeFile(t, filepath.Join(home, "domains/example.org/mail/kept/Maildir/new/2.eml"), "mail")
	if err := os.Chmod(filepath.Join(home, "domains/example.org/mail/old/Maildir/new"), 0o500); err != nil {
		t.Fatal(err)
	}

	mustWork(t, home, AccountTask{Operation: rootapi.RemoveMailFolders, Paths: []string{"domains/example.org/mail/old", "domains/example.org/mail/gone"}})

	if isThere, _ := exists(filepath.Join(home, "domains/example.org/mail/old")); isThere {
		t.Error("the folder is still there")
	}
	if isThere, _ := exists(filepath.Join(home, "domains/example.org/mail/kept/Maildir/new/2.eml")); !isThere {
		t.Error("another mailbox's mail went too")
	}
}
