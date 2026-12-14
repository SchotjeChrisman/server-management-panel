package backupfile

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const (
	testUser   = "alice"
	testDomain = "example.com"
	testSite   = "domains/example.com/public_html"
)

var testMoment = time.Date(2026, 12, 12, 10, 30, 0, 0, time.UTC)

// entry is one entry of an archive a test builds by hand.
type entry struct {
	header  tar.Header
	content string
}

func folder(name string) entry {
	return entry{header: tar.Header{Typeflag: tar.TypeDir, Name: name, Mode: 0o755}}
}

func file(name, content string) entry {
	return entry{header: tar.Header{Typeflag: tar.TypeReg, Name: name, Mode: 0o644, Size: int64(len(content)), ModTime: testMoment}, content: content}
}

func link(name, text string) entry {
	return entry{header: tar.Header{Typeflag: tar.TypeSymlink, Name: name, Linkname: text, Mode: 0o777}}
}

// tarOf is the tar archive of the entries, without the gzip around it.
func tarOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	for _, each := range entries {
		header := each.header
		if header.Format == tar.FormatUnknown {
			header.Format = tar.FormatPAX
		}
		if err := writer.WriteHeader(&header); err != nil {
			t.Fatalf("%q: %v", header.Name, err)
		}
		if _, err := io.WriteString(writer, each.content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

func gzipOf(t *testing.T, content []byte) []byte {
	t.Helper()
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	writer.Write(content)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return compressed.Bytes()
}

// backupOf is a backup file with a manifest of alice and then the entries.
func backupOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	return gzipOf(t, tarOf(t, append([]entry{file(manifestName, `{"version":1}`)}, entries...)...))
}

// newHome makes a home beside a folder outside it, with a site, a mail folder of the mailbox
// info, a deploy folder, the backups folder and the account's own Maildir.
func newHome(t *testing.T) (home *os.Root, homePath, outsidePath string) {
	t.Helper()
	parent := t.TempDir()
	homePath = filepath.Join(parent, "home")
	outsidePath = filepath.Join(parent, "outside")
	for _, folder := range []string{
		testSite, "domains/example.com/mail/info/cur", "domains/example.com/deploy", "backups", "Maildir/cur",
	} {
		mustMake(t, filepath.Join(homePath, folder))
	}
	mustMake(t, outsidePath)
	mustWrite(t, filepath.Join(outsidePath, "secret"), "not the account's")
	home, err := os.OpenRoot(homePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { home.Close() })
	return home, homePath, outsidePath
}

func mustMake(t *testing.T, folder string) {
	t.Helper()
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, name, content string) {
	t.Helper()
	mustMake(t, filepath.Dir(name))
	if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// everything is a choice of every part for the domain, the mailbox info and the database
// alice_site, whose imports land in imported.
func everything(imported map[string]string) Choice {
	return Choice{
		Parts:     Parts,
		Domains:   []string{testDomain},
		Mailboxes: map[string][]string{testDomain: {"info"}},
		Databases: []string{"alice_site"},
		Import: func(_ context.Context, database string, sql io.Reader) error {
			content, err := io.ReadAll(sql)
			imported[database] = string(content)
			return err
		},
	}
}

func restoreAll(t *testing.T, home *os.Root, backup []byte) RestoreResult {
	t.Helper()
	result, err := Restore(context.Background(), bytes.NewReader(backup), home, everything(map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func readText(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}
