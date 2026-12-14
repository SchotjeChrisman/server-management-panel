package backupfile

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"testing"
)

// Rule: whatever the entries of a backup are, nothing is written outside the folder the restore
// was given, and the home folder itself and its backups folder get nothing new.
func FuzzNothingIsWrittenOutside(f *testing.F) {
	f.Add(byte(tar.TypeSymlink), "domains/example.com/public_html/up", "../../..", byte(tar.TypeReg), "domains/example.com/public_html/up/.bashrc", "x")
	f.Add(byte(tar.TypeSymlink), "Maildir", "../outside", byte(tar.TypeReg), "Maildir/secret", "x")
	f.Add(byte(tar.TypeSymlink), "domains/example.com/public_html/a", "/tmp", byte(tar.TypeDir), "domains/example.com/public_html/a/b/", "")
	f.Add(byte(tar.TypeReg), "../outside/secret", "x", byte(tar.TypeReg), "/backups/x", "x")
	f.Add(byte(tar.TypeDir), "domains/example.com/mail/info/", "", byte(tar.TypeLink), "backups/x", "domains")
	f.Fuzz(func(t *testing.T, firstType byte, firstName, firstText string, secondType byte, secondName, secondText string) {
		archive, isWritten := fuzzedArchive([]entry{
			{header: tar.Header{Typeflag: tar.TypeReg, Name: manifestName}, content: "{}"},
			{header: tar.Header{Typeflag: firstType, Name: firstName}, content: firstText},
			{header: tar.Header{Typeflag: secondType, Name: secondName}, content: secondText},
			{header: tar.Header{Typeflag: tar.TypeReg, Name: secondName + "/x"}, content: "x"},
		})
		if !isWritten {
			return
		}
		home, homePath, outsidePath := newHome(t)
		if _, err := Restore(context.Background(), bytes.NewReader(gzipOf(t, archive)), home, everything(map[string]string{})); err != nil {
			t.Fatal(err)
		}
		assertNothingOutside(t, homePath, outsidePath)
		assertFolderHolds(t, homePath, "Maildir", "backups", "domains")
		assertFolderHolds(t, homePath+"/backups")
	})
}

// fuzzedArchive writes the entries, a regular file's content as its content and any other's as
// its link text, and says whether archive/tar could write them.
func fuzzedArchive(entries []entry) ([]byte, bool) {
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for _, each := range entries {
		header := each.header
		header.Mode = 0o777
		if header.Typeflag == tar.TypeReg {
			header.Size = int64(len(each.content))
		} else {
			header.Linkname = each.content
		}
		if writer.WriteHeader(&header) != nil {
			return nil, false
		}
		if header.Typeflag == tar.TypeReg {
			io.WriteString(writer, each.content)
		}
	}
	return archive.Bytes(), writer.Close() == nil
}
