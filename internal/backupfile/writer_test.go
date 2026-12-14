package backupfile

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// backupOfHome writes a backup of the home with the parts, a database dump and a sealed part.
func backupOfHome(t *testing.T, home Source, parts []string) ([]byte, WriteResult) {
	t.Helper()
	var out bytes.Buffer
	writer, err := NewWriter(&out, []byte(`{"version":1}`), testMoment)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteHome(context.Background(), home, parts); err != nil {
		t.Fatal(err)
	}
	dump := filepath.Join(t.TempDir(), "dump")
	if err := os.WriteFile(dump, gzipOf(t, []byte("CREATE TABLE t (a INT);")), 0o600); err != nil {
		t.Fatal(err)
	}
	opened, err := os.Open(dump)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	if err := writer.WriteDatabase(context.Background(), "alice_site", opened); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteSealed([]byte("sealed")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), writer.Result()
}

// headersOf lists the headers of a backup file.
func headersOf(t *testing.T, backup []byte) []*tar.Header {
	t.Helper()
	compressed, err := gzip.NewReader(bytes.NewReader(backup))
	if err != nil {
		t.Fatal(err)
	}
	archive := tar.NewReader(compressed)
	var headers []*tar.Header
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return headers
		}
		if err != nil {
			t.Fatal(err)
		}
		headers = append(headers, header)
	}
}

func namesIn(headers []*tar.Header) []string {
	names := make([]string, len(headers))
	for index, header := range headers {
		names[index] = header.Name
	}
	return names
}

// Rule: the manifest is the first entry and the sealed part the last; every entry has the owner
// 0 and no owner names, of a mode only the permission bits, and a folder's name ends in "/".
func TestTheWriterWritesTheEntriesInOrder(t *testing.T) {
	home, homePath, _ := newHome(t)
	mustWrite(t, filepath.Join(homePath, testSite, "index.php"), "<?php")
	if err := os.Chmod(filepath.Join(homePath, testSite, "index.php"), 0o4755); err != nil {
		t.Fatal(err)
	}
	backup, _ := backupOfHome(t, HomeSource(home), []string{PartDomainsDirectory})
	headers := headersOf(t, backup)
	names := namesIn(headers)
	want := []string{
		manifestName, "domains/", "domains/example.com/", testSite + "/", testSite + "/index.php",
		"databases/alice_site.sql.gz", sealedName,
	}
	if !slices.Equal(names, want) {
		t.Fatalf("got %q, want %q", names, want)
	}
	for _, header := range headers {
		if header.Uid != 0 || header.Gid != 0 || header.Uname != "" || header.Gname != "" {
			t.Errorf("%s: owner %d:%d %q:%q", header.Name, header.Uid, header.Gid, header.Uname, header.Gname)
		}
	}
	if mode := headers[4].Mode; mode != 0o755 {
		t.Errorf("index.php has mode %o, want 755", mode)
	}
	if headers[0].Mode != ownOnlyMode || headers[len(headers)-1].Mode != ownOnlyMode {
		t.Error("the manifest and the sealed part are not 0600")
	}
}

// Rule: domains_directory leaves out each domain's mail and deploy folders, which pop_accounts
// and nothing take; pop_accounts brings the mail folders and the own Maildir; nothing outside
// domains and Maildir is in a backup.
func TestTheWriterTakesWhatThePartsName(t *testing.T) {
	home, homePath, _ := newHome(t)
	for _, name := range []string{
		testSite + "/index.php", "domains/example.com/mail/info/cur/1", "domains/example.com/deploy/key",
		"Maildir/cur/1", "backups/backup-Dec-1-2026-1.tar.gz", ".bashrc",
	} {
		mustWrite(t, filepath.Join(homePath, name), name)
	}
	cases := map[string]struct {
		parts      []string
		has, hasNo []string
	}{
		"files only": {
			[]string{PartDomainsDirectory, PartForwarders},
			[]string{testSite + "/index.php"},
			[]string{"domains/example.com/mail/", "domains/example.com/deploy/", "Maildir/"},
		},
		"mail only": {
			[]string{PartPOPAccounts},
			[]string{"domains/example.com/mail/info/cur/1", "Maildir/cur/1", "domains/example.com/"},
			[]string{testSite + "/", "domains/example.com/deploy/"},
		},
		"both": {
			[]string{PartPOPAccounts, PartDomainsDirectory},
			[]string{testSite + "/index.php", "domains/example.com/mail/info/cur/1", "Maildir/cur/1"},
			[]string{"domains/example.com/deploy/", "domains/example.com/deploy/key"},
		},
		"neither": {
			[]string{PartDatabases},
			nil,
			[]string{"domains/", "Maildir/"},
		},
	}
	for about, each := range cases {
		backup, _ := backupOfHome(t, HomeSource(home), each.parts)
		names := namesIn(headersOf(t, backup))
		for _, name := range each.has {
			if !slices.Contains(names, name) {
				t.Errorf("%s: %s missing from %q", about, name, names)
			}
		}
		for _, name := range append(each.hasNo, "backups/", ".bashrc") {
			if slices.Contains(names, name) {
				t.Errorf("%s: %s in the backup", about, name)
			}
		}
	}
}

// Rule: a link is stored as its text; a FIFO is left out and counted; a name with a control
// character is left out and counted; a folder the account cannot read is left out with what is
// in it and counted; and what was stored reads back with the reader.
func TestTheWriterLeavesOutWhatItCannotStore(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads every folder")
	}
	home, homePath, _ := newHome(t)
	site := filepath.Join(homePath, testSite)
	mustWrite(t, filepath.Join(site, "index.php"), "<?php echo 1;")
	mustWrite(t, filepath.Join(site, "bad\x01name"), "x")
	mustWrite(t, filepath.Join(site, "closed/inside"), "x")
	if err := errors.Join(
		os.Symlink("index.php", filepath.Join(site, "link")),
		syscall.Mkfifo(filepath.Join(site, "fifo"), 0o644),
		os.Chmod(filepath.Join(site, "closed"), 0),
	); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(site, "closed"), 0o755) })
	backup, result := backupOfHome(t, HomeSource(home), []string{PartDomainsDirectory})
	if result.SpecialFiles.Count != 1 || result.SpecialFiles.Names[0] != testSite+"/fifo" {
		t.Errorf("special files %+v", result.SpecialFiles)
	}
	if result.BadNames.Count != 1 || result.Unreadable.Count != 1 || result.Unreadable.Names[0] != testSite+"/closed" {
		t.Errorf("bad names %+v, unreadable %+v", result.BadNames, result.Unreadable)
	}
	if result.Files != 1 || result.Links != 1 || result.Folders != 3 {
		t.Errorf("result %+v", result)
	}

	restored, restoredPath, _ := newHome(t)
	restoreResult := restoreAll(t, restored, backup)
	if restoreResult.Files != 1 || restoreResult.Links != 1 || restoreResult.Ending != EndedWhole {
		t.Errorf("restored %+v", restoreResult)
	}
	if got := readText(t, filepath.Join(restoredPath, testSite, "index.php")); got != "<?php echo 1;" {
		t.Errorf("index.php reads %q", got)
	}
	if text, err := os.Readlink(filepath.Join(restoredPath, testSite, "link")); err != nil || text != "index.php" {
		t.Errorf("link reads %q, %v", text, err)
	}
	if string(restoreResult.Sealed) != "sealed" {
		t.Errorf("sealed part %q", restoreResult.Sealed)
	}
}

// changingSource is a home whose files say another size when they are opened than they have.
type changingSource struct {
	Source
	sizes map[string]int64
}

func (source changingSource) Open(name string) (fs.File, error) {
	opened, err := source.Source.Open(name)
	if size, isChanging := source.sizes[name]; isChanging && err == nil {
		return sizedFile{File: opened, size: size}, nil
	}
	return opened, err
}

type sizedFile struct {
	fs.File
	size int64
}

func (file sizedFile) Stat() (fs.FileInfo, error) {
	info, err := file.File.Stat()
	return sizedInfo{FileInfo: info, size: file.size}, err
}

type sizedInfo struct {
	fs.FileInfo
	size int64
}

func (info sizedInfo) Size() int64 { return info.size }

// Rule: a file that shrinks while it is read is filled up with zero bytes to the size it had
// when it was opened, one that grows is cut there; both are counted as changed.
func TestAFileThatChangesWhileItIsRead(t *testing.T) {
	home, homePath, _ := newHome(t)
	site := filepath.Join(homePath, testSite)
	mustWrite(t, filepath.Join(site, "shrinks"), "abc")
	mustWrite(t, filepath.Join(site, "grows"), "abcdef")
	source := changingSource{Source: HomeSource(home), sizes: map[string]int64{testSite + "/shrinks": 5, testSite + "/grows": 2}}
	backup, result := backupOfHome(t, source, []string{PartDomainsDirectory})
	if result.Changed.Count != 2 || result.Files != 2 {
		t.Errorf("result %+v", result)
	}
	restored, restoredPath, _ := newHome(t)
	restoreAll(t, restored, backup)
	for name, want := range map[string]string{"shrinks": "abc\x00\x00", "grows": "ab"} {
		if got := readText(t, filepath.Join(restoredPath, testSite, name)); got != want {
			t.Errorf("%s reads %q, want %q", name, got, want)
		}
	}
}

// Rule: a file is opened without waiting and must be a regular file then, so a FIFO put in the
// place of a file cannot hold the writer.
func TestAFIFOInThePlaceOfAFileIsLeftOut(t *testing.T) {
	home, homePath, _ := newHome(t)
	if err := syscall.Mkfifo(filepath.Join(homePath, testSite, "fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	writer, err := NewWriter(&out, nil, testMoment)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { done <- writer.writeFile(context.Background(), HomeSource(home), testSite+"/fifo") }()
	select {
	case err := <-done:
		if err != nil || writer.Result().SpecialFiles.Count != 1 {
			t.Errorf("got %v, %+v", err, writer.Result())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the writer waits on a FIFO")
	}
}

// Rule: a backup holds at most its cap of entries, the manifest counted; a manifest and a sealed
// part are at most their caps.
func TestTheWriterKeepsItsCaps(t *testing.T) {
	home, homePath, _ := newHome(t)
	for _, name := range []string{"a", "b", "c"} {
		mustWrite(t, filepath.Join(homePath, testSite, name), name)
	}
	writer, err := NewWriter(io.Discard, nil, testMoment)
	if err != nil {
		t.Fatal(err)
	}
	writer.maxEntries = 5
	if err := writer.WriteHome(context.Background(), HomeSource(home), []string{PartDomainsDirectory}); err != ErrTooManyEntries {
		t.Errorf("six entries: got %v", err)
	}
	if _, err := NewWriter(io.Discard, make([]byte, MaxManifestBytes+1), testMoment); err != ErrTooLarge {
		t.Errorf("manifest over the cap: got %v", err)
	}
	writer, err = NewWriter(io.Discard, make([]byte, MaxManifestBytes), testMoment)
	if err != nil {
		t.Fatalf("manifest at the cap: %v", err)
	}
	if err := writer.WriteSealed(make([]byte, MaxSealedBytes+1)); err != ErrTooLarge {
		t.Errorf("sealed part over the cap: got %v", err)
	}
}

// Rule: the writer stops when it is told to.
func TestTheWriterStops(t *testing.T) {
	home, homePath, _ := newHome(t)
	mustWrite(t, filepath.Join(homePath, testSite, "index.php"), strings.Repeat("a", 1<<20))
	writer, err := NewWriter(io.Discard, nil, testMoment)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := writer.WriteHome(ctx, HomeSource(home), Parts); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}
