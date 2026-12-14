package rootservice

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
)

// Rule: a new mail file is dated at least a second past the one it replaces, so that Dovecot sees
// a change of a passwd line that keeps the file's size.
func TestANewMailFileIsDatedPastTheOldOne(t *testing.T) {
	folder := t.TempDir()
	oldFile, newFile := filepath.Join(folder, "passwd"), filepath.Join(folder, "passwd.new")
	for _, file := range []string{oldFile, newFile} {
		if err := os.WriteFile(file, []byte("same size\n"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	// The old file was written later in the same second, or in a second still to come after
	// writes in a row.
	oldTime := time.Now().Add(3 * time.Second)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	if err := keepAheadOf(newFile, oldFile); err != nil {
		t.Fatal(err)
	}

	written, err := os.Stat(newFile)
	if err != nil {
		t.Fatal(err)
	}
	if want := oldTime.Truncate(time.Second).Add(time.Second); !written.ModTime().Equal(want) {
		t.Errorf("the new file is dated %v, want %v", written.ModTime(), want)
	}
}

func TestANewMailFileKeepsItsTimeWhenItIsLaterAlready(t *testing.T) {
	folder := t.TempDir()
	oldFile, newFile := filepath.Join(folder, "passwd"), filepath.Join(folder, "passwd.new")
	for _, file := range []string{oldFile, newFile} {
		if err := os.WriteFile(file, []byte("x\n"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(newFile)
	if err != nil {
		t.Fatal(err)
	}

	if err := keepAheadOf(newFile, oldFile); err != nil {
		t.Fatal(err)
	}

	after, err := os.Stat(newFile)
	if err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the new file is dated %v, %v; want %v as written", after.ModTime(), err, before.ModTime())
	}
	if err := keepAheadOf(newFile, filepath.Join(folder, "missing")); err != nil {
		t.Errorf("without an old file: %v, want nothing to do", err)
	}
}

// changedAt is when a file was last written or renamed into place, which its own date need not
// tell: a new mail file is dated ahead.
func changedAt(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	status := info.Sys().(*syscall.Stat_t)
	return time.Unix(status.Ctim.Sec, status.Ctim.Nsec)
}

// Rule: a mailbox that loses its passwd line or comes into locked is kicked only in a whole second
// past the one its files were written in. Dovecot reads a passwd-file again at the first sign-in
// of a new second, so once the operation has answered the mailbox cannot sign in again.
func TestMailboxesAreKickedOnlyOnceDovecotReadsTheFilesAgain(t *testing.T) {
	deleted := aliceMail()
	deleted.Mailboxes, deleted.Vacations = deleted.Mailboxes[:1], nil
	suspended := aliceMail()
	suspended.Suspended = true
	tests := map[string]struct {
		operation rootapi.Operation
		fields    any
	}{
		"a mailbox deleted":   {rootapi.WriteMailDomain, deleted},
		"a domain suspended":  {rootapi.WriteMailDomain, suspended},
		"an account kept out": {rootapi.LockMainMailbox, rootapi.LockMainMailboxFields{Username: alice, Locked: true}},
		"a domain removed":    {rootapi.RemoveMailDomain, rootapi.DomainFields{Username: alice, Domain: aliceDomain}},
		"a password changed":  {rootapi.SetMailPassword, rootapi.MailPasswordFields{Username: alice, Mailbox: "info@example.org", Password: mailPassword}},
	}
	for about, test := range tests {
		t.Run(about, func(t *testing.T) {
			job, system := mailboxSystem(t)
			writeFile(t, job.path(dovecotPasswdFile), string(mailserver.PasswdFile([]mailserver.PasswdLine{
				aliceMailboxLine("info", 100), aliceMailboxLine("sales", 0), passwdLine(bob, "/home/bob12", 0),
			})))
			kicks := 0
			system.answerCommand = func(command Command) ([]byte, error) {
				if !slices.Contains(command.Arguments, "kick") {
					return doveadmPrintsTheHash(command)
				}
				kicks++
				for _, file := range []string{dovecotPasswdFile, dovecotLockedFile} {
					if kickedAt, writtenAt := time.Now(), changedAt(t, job.path(file)); kickedAt.Unix() <= writtenAt.Unix() {
						t.Errorf("kicked at %s, in the second %s was written in", kickedAt.Format(time.StampMicro), file)
					}
				}
				return nil, nil
			}

			ask(t, job, test.operation, test.fields)

			if kicks == 0 {
				t.Error("nobody was kicked")
			}
		})
	}
}
