package backupfile

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Rule: a name with "..", an absolute name, an empty name between slashes, a name over 4096 bytes
// or 255 levels is skipped; one "/" at the end of a folder's name is taken off, two are not, and
// a file's is not.
func TestHostileNamesAreSkipped(t *testing.T) {
	home, homePath, outsidePath := newHome(t)
	site := testSite + "/"
	backup := backupOf(t,
		file("../escape", "x"),
		file("domains/example.com/../../../outside/escape", "x"),
		file("/absolute", "x"),
		file(site+"empty//name", "x"),
		folder(site+"one/"),
		folder(site+"two//"),
		file(site+strings.Repeat(strings.Repeat("a", 200)+"/", 20)+strings.Repeat("a", 45), "x"),
		file(site+strings.Repeat("a/", MaxEntryNames-3)+"a", "x"),
		entry{header: tar.Header{Typeflag: tar.TypeReg, Name: site + "\xff", Format: tar.FormatGNU}},
	)
	backup = gzipOf(t, withFileNamedWithASlash(t, gunzip(t, backup), site+"three/"))
	result := restoreAll(t, home, backup)
	if result.BadNames.Count != 9 || result.Folders != 1 || result.Files != 0 {
		t.Errorf("result %+v", result)
	}
	if info, err := os.Stat(filepath.Join(homePath, testSite, "one")); err != nil || !info.IsDir() {
		t.Errorf("the folder one/ was not made: %v", err)
	}
	assertNothingOutside(t, homePath, outsidePath)
}

// withFileNamedWithASlash puts a regular file whose name ends in "/" at the end of a tar archive.
// archive/tar writes no such entry, so it is written with another last byte, which is then set.
func withFileNamedWithASlash(t *testing.T, archive []byte, name string) []byte {
	t.Helper()
	const endBlocks = 1024
	standIn := file(strings.TrimSuffix(name, "/")+"_", "x")
	standIn.header.Format = tar.FormatUSTAR
	stand := tarOf(t, standIn)
	stand[len(name)-1] = '/'
	writeChecksum(stand[:512])
	return append(archive[:len(archive)-endBlocks:len(archive)-endBlocks], stand...)
}

func gunzip(t *testing.T, compressed []byte) []byte {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

// assertNothingOutside fails when anything beside the home and the outside folder was made in
// their parent, or the outside folder holds more than its secret.
func assertNothingOutside(t *testing.T, homePath, outsidePath string) {
	t.Helper()
	for folder, want := range map[string]string{filepath.Dir(homePath): "home outside", outsidePath: "secret"} {
		entries, err := os.ReadDir(folder)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("%s holds %q, want %q", folder, got, want)
		}
	}
	if got := readText(t, filepath.Join(outsidePath, "secret")); got != "not the account's" {
		t.Errorf("the secret outside reads %q", got)
	}
}

// Rule: a link is written as its text, and no entry is written through a link: not one that
// leads out of the home, absolute or relative, and not one that stays in it.
func TestNoEntryIsWrittenThroughALink(t *testing.T) {
	home, homePath, outsidePath := newHome(t)
	site := testSite + "/"
	backup := backupOf(t,
		link(site+"etc", "/etc"),
		file(site+"etc/server-panel-test", "x"),
		link(site+"absolute", outsidePath),
		file(site+"absolute/new", "x"),
		link(site+"relative", "../../../../outside"),
		file(site+"relative/new", "x"),
		link(site+"home", "../../.."),
		file(site+"home/.bashrc", "x"),
		file(site+"home/backups/x", "x"),
		folder(site+"home/domains/"),
	)
	result := restoreAll(t, home, backup)
	if result.Links != 4 || result.Refused.Count != 6 || result.Files != 0 {
		t.Errorf("result %+v", result)
	}
	if text, err := os.Readlink(filepath.Join(homePath, testSite, "absolute")); err != nil || text != outsidePath {
		t.Errorf("the link reads %q, %v", text, err)
	}
	for _, name := range []string{"/etc/server-panel-test", filepath.Join(homePath, ".bashrc"), filepath.Join(homePath, "backups/x")} {
		if _, err := os.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s was written: %v", name, err)
		}
	}
	assertNothingOutside(t, homePath, outsidePath)
}

// Rule: hard links, devices, FIFOs and every other type but folder, file and link are skipped.
func TestOtherTypesAreSkipped(t *testing.T) {
	home, homePath, _ := newHome(t)
	site := testSite + "/"
	backup := backupOf(t,
		file(site+"index.php", "x"),
		entry{header: tar.Header{Typeflag: tar.TypeLink, Name: site + "hard", Linkname: site + "index.php"}},
		entry{header: tar.Header{Typeflag: tar.TypeChar, Name: site + "null", Devmajor: 1, Devminor: 3, Mode: 0o666}},
		entry{header: tar.Header{Typeflag: tar.TypeBlock, Name: site + "disk", Devmajor: 8, Mode: 0o666}},
		entry{header: tar.Header{Typeflag: tar.TypeFifo, Name: site + "fifo", Mode: 0o666}},
	)
	result := restoreAll(t, home, backup)
	if result.WrongTypes.Count != 4 || result.Files != 1 {
		t.Errorf("result %+v", result)
	}
	for _, name := range []string{"hard", "null", "disk", "fifo"} {
		if _, err := os.Lstat(filepath.Join(homePath, testSite, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s was made: %v", name, err)
		}
	}
}

// Rule: of a mode only the nine permission bits are taken; a folder the restore makes always
// gets the owner's three; a folder that is there keeps its mode; a file gets its moment of
// change.
func TestModesAndMoments(t *testing.T) {
	home, homePath, _ := newHome(t)
	site := testSite + "/"
	setUser := file(site+"set-user", "x")
	setUser.header.Mode = 0o4755
	closed := folder(site + "closed/")
	closed.header.Mode = 0o500
	shared := folder(site + "shared/")
	shared.header.Mode = 0o2775
	keeps := folder(site)
	keeps.header.Mode = 0o700
	backup := backupOf(t, setUser, closed, file(site+"closed/inside", "x"), shared, keeps)
	result := restoreAll(t, home, backup)
	if result.Files != 2 || result.Folders != 2 {
		t.Errorf("result %+v", result)
	}
	for name, want := range map[string]fs.FileMode{
		"set-user": 0o755, "closed": fs.ModeDir | 0o700, "shared": fs.ModeDir | 0o775, "": fs.ModeDir | 0o755,
	} {
		info, err := os.Lstat(filepath.Join(homePath, testSite, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode() != want {
			t.Errorf("%q has mode %v, want %v", name, info.Mode(), want)
		}
	}
	info, err := os.Stat(filepath.Join(homePath, testSite, "set-user"))
	if err != nil || !info.ModTime().Equal(testMoment) {
		t.Errorf("set-user changed at %v, want %v", info.ModTime(), testMoment)
	}
}

// Rule: only names of the ticked parts and the request are written: nothing in the home folder
// itself, in backups or in deploy, no mail folder of a name that is no mailbox, no domain that is
// not the request's, no database that is not.
func TestEntriesOutsideTheChosenPartsAreSkipped(t *testing.T) {
	home, homePath, _ := newHome(t)
	skipped := []entry{
		file(".bashrc", "x"),
		file("backups/backup-Dec-1-2026-1.tar.gz", "x"),
		folder("backups/new/"),
		file("domains/example.com/deploy/key", "x"),
		file("domains/example.com/mail/sales/cur/1", "x"),
		file("domains/example.com/mail", "x"),
		file("domains/other.com/public_html/index.php", "x"),
		file("domains", "x"),
		file("databases/bob_site.sql.gz", "x"),
		file("other/x", "x"),
	}
	result := restoreAll(t, home, backupOf(t, skipped...))
	if result.Outside.Count != len(skipped) || result.Files != 0 || len(result.Databases) != 0 {
		t.Errorf("result %+v", result)
	}
	if _, err := os.Lstat(filepath.Join(homePath, ".bashrc")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(".bashrc was written: %v", err)
	}

	filesOnly := everything(map[string]string{})
	filesOnly.Parts = []string{PartDomainsDirectory}
	notTicked := backupOf(t,
		file("domains/example.com/mail/info/cur/1", "x"),
		file("Maildir/cur/1", "x"),
		file("databases/alice_site.sql.gz", "x"),
		file(testSite+"/index.php", "x"),
	)
	result, err := Restore(context.Background(), bytes.NewReader(notTicked), home, filesOnly)
	if err != nil || result.Outside.Count != 3 || result.Files != 1 {
		t.Errorf("files only: %+v, %v", result, err)
	}
}

// Rule: the first entry must be a regular file named panel.json of at most its cap, or the file
// is no backup and nothing is written; a file that is no gzip at all is no backup either.
func TestTheManifestComesFirst(t *testing.T) {
	home, homePath, _ := newHome(t)
	index := file(testSite+"/index.php", "x")
	refused := map[string][]byte{
		"no manifest":       gzipOf(t, tarOf(t, index)),
		"manifest later":    gzipOf(t, tarOf(t, index, file(manifestName, "{}"))),
		"manifest folder":   gzipOf(t, tarOf(t, folder(manifestName+"/"), index)),
		"manifest too long": gzipOf(t, tarOf(t, file(manifestName, strings.Repeat(" ", MaxManifestBytes+1)), index)),
		"no gzip":           tarOf(t, file(manifestName, "{}"), index),
		"nothing":           nil,
	}
	for about, backup := range refused {
		if _, err := ManifestOf(bytes.NewReader(backup)); err != ErrNotBackup {
			t.Errorf("%s: ManifestOf answered %v", about, err)
		}
		if _, err := Restore(context.Background(), bytes.NewReader(backup), home, everything(nil)); err != ErrNotBackup {
			t.Errorf("%s: Restore answered %v", about, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(homePath, testSite, "index.php")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("index.php was written: %v", err)
	}
	atTheCap := strings.Repeat(" ", MaxManifestBytes)
	manifest, err := ManifestOf(bytes.NewReader(gzipOf(t, tarOf(t, file(manifestName, atTheCap)))))
	if err != nil || string(manifest) != atTheCap {
		t.Errorf("manifest at the cap: %d bytes, %v", len(manifest), err)
	}
}

// Rule: every entry counts toward the entry cap, skipped or not, and at the cap the restore
// stops and says so.
func TestTheEntryCapCountsSkippedEntries(t *testing.T) {
	home, homePath, _ := newHome(t)
	const capOfEntries = 10
	var entries []entry
	for index := range capOfEntries - 1 {
		entries = append(entries, entry{header: tar.Header{Typeflag: tar.TypeFifo, Name: fmt.Sprint("fifo", index)}})
	}
	entries = append(entries, file(testSite+"/after-the-cap", "x"))
	result, err := restore(context.Background(), bytes.NewReader(backupOf(t, entries...)), home, everything(nil), limits{entries: capOfEntries, bytes: MaxRestoredBytes})
	if err != nil || result.Ending != EndedAtEntryCap || result.WrongTypes.Count != capOfEntries-1 {
		t.Errorf("result %+v, %v", result, err)
	}
	if _, err := os.Lstat(filepath.Join(homePath, testSite, "after-the-cap")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the entry after the cap was written: %v", err)
	}
	if MaxEntries != 2000000 {
		t.Errorf("the entry cap is %d", MaxEntries)
	}
}

// Rule: the bytes written into the home and handed to the database client count toward the byte
// cap; a skipped entry's bytes count for nothing; at the cap the restore stops and says so, and
// no half file is left.
func TestTheByteCap(t *testing.T) {
	home, homePath, _ := newHome(t)
	caps := limits{entries: MaxEntries, bytes: 10}
	backup := backupOf(t,
		file("backups/skipped", strings.Repeat("s", 100)),
		file(testSite+"/first", "123456"),
		file(testSite+"/second", "123456"),
	)
	result, err := restore(context.Background(), bytes.NewReader(backup), home, everything(nil), caps)
	if err != nil || result.Ending != EndedAtByteCap || result.Files != 1 {
		t.Errorf("files: %+v, %v", result, err)
	}
	assertFolderHolds(t, filepath.Join(homePath, testSite), "first")

	imported := map[string]string{}
	dump := backupOf(t, file("databases/alice_site.sql.gz", string(gzipOf(t, []byte(strings.Repeat("INSERT;", 100))))))
	result, err = restore(context.Background(), bytes.NewReader(dump), home, everything(imported), caps)
	if err != nil || result.Ending != EndedAtByteCap || len(imported["alice_site"]) > 10 {
		t.Errorf("database: %+v, %v, imported %q", result, err, imported["alice_site"])
	}
}

func assertFolderHolds(t *testing.T, folder string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if strings.Join(names, " ") != strings.Join(want, " ") {
		t.Errorf("%s holds %q, want %q", folder, names, want)
	}
}

// Rule: a sparse entry that claims more than the byte cap writes nothing and stops the restore.
func TestASparseEntryOverTheCap(t *testing.T) {
	home, homePath, _ := newHome(t)
	backup := gzipOf(t, sparseArchive(t, testSite+"/sparse", MaxRestoredBytes+1))
	result := restoreAll(t, home, backup)
	if result.Ending != EndedAtByteCap || result.Files != 0 {
		t.Errorf("result %+v", result)
	}
	assertFolderHolds(t, filepath.Join(homePath, testSite))
}

// sparseArchive is a backup whose second entry is a GNU sparse file of the PAX format 0.1 with no
// data and the size realSize. archive/tar writes no such entry, so its PAX header is written as a
// regular file and given the type 'x' afterwards.
func sparseArchive(t *testing.T, name string, realSize int64) []byte {
	t.Helper()
	var records string
	for _, record := range [][2]string{
		{"GNU.sparse.major", "0"}, {"GNU.sparse.minor", "1"}, {"GNU.sparse.name", name},
		{"GNU.sparse.size", fmt.Sprint(realSize)}, {"GNU.sparse.numblocks", "1"}, {"GNU.sparse.map", "0,0"},
	} {
		records += paxRecord(record[0], record[1])
	}
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	write := func(header *tar.Header, content string) {
		header.Format = tar.FormatUSTAR
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		io.WriteString(writer, content)
		if err := writer.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	write(&tar.Header{Typeflag: tar.TypeReg, Name: manifestName, Size: 2}, "{}")
	paxAt := archive.Len()
	write(&tar.Header{Typeflag: tar.TypeReg, Name: "pax", Size: int64(len(records))}, records)
	write(&tar.Header{Typeflag: tar.TypeReg, Name: "placeholder"}, "")
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	raw := archive.Bytes()
	setTypeflag(raw[paxAt:paxAt+512], tar.TypeXHeader)
	return raw
}

func paxRecord(key, value string) string {
	body := " " + key + "=" + value + "\n"
	length := len(body) + len(fmt.Sprint(len(body)))
	if len(fmt.Sprint(length)) != len(fmt.Sprint(len(body))) {
		length++
	}
	return fmt.Sprint(length) + body
}

// setTypeflag changes the type of a raw header block and writes its checksum again.
func setTypeflag(block []byte, typeflag byte) {
	const typeflagAt = 156
	block[typeflagAt] = typeflag
	writeChecksum(block)
}

func writeChecksum(block []byte) {
	const checksumAt, checksumBytes = 148, 8
	copy(block[checksumAt:checksumAt+checksumBytes], "        ")
	sum := 0
	for _, each := range block {
		sum += int(each)
	}
	copy(block[checksumAt:], fmt.Sprintf("%06o\x00 ", sum))
}

// Rule: a broken gzip stream ends the restore where it broke; what was restored up to there
// stays, and no half file is left.
func TestABrokenStreamEndsWhereItBroke(t *testing.T) {
	home, homePath, _ := newHome(t)
	noise := make([]byte, 200000)
	rand.Read(noise)
	backup := backupOf(t, file(testSite+"/first", "x"), file(testSite+"/second", string(noise)))
	result := restoreAll(t, home, backup[:len(backup)/2])
	if result.Ending != EndedBroken || result.Files != 1 {
		t.Errorf("result %+v", result)
	}
	assertFolderHolds(t, filepath.Join(homePath, testSite), "first")
}

// Rule: a name that is a folder now and a file or link in the backup, or the other way round, is
// left as it is; a link replaces a file, a file replaces a link and not what it points to.
func TestWhatAnEntryReplaces(t *testing.T) {
	home, homePath, outsidePath := newHome(t)
	site := filepath.Join(homePath, testSite)
	mustMake(t, filepath.Join(site, "folder"))
	mustWrite(t, filepath.Join(site, "plain"), "old")
	mustWrite(t, filepath.Join(site, "replaced"), "old")
	if err := os.Symlink(filepath.Join(outsidePath, "secret"), filepath.Join(site, "pointer")); err != nil {
		t.Fatal(err)
	}
	prefix := testSite + "/"
	result := restoreAll(t, home, backupOf(t,
		file(prefix+"folder", "new"),
		link(prefix+"folder", "plain"),
		folder(prefix+"plain/"),
		link(prefix+"replaced", "plain"),
		file(prefix+"pointer", "new"),
	))
	if result.Clashes.Count != 3 || result.Links != 1 || result.Files != 1 {
		t.Errorf("result %+v", result)
	}
	if text, err := os.Readlink(filepath.Join(site, "replaced")); err != nil || text != "plain" {
		t.Errorf("replaced reads %q, %v", text, err)
	}
	if info, err := os.Lstat(filepath.Join(site, "pointer")); err != nil || !info.Mode().IsRegular() {
		t.Errorf("pointer is not a file: %v", err)
	}
	if readText(t, filepath.Join(site, "plain")) != "old" || readText(t, filepath.Join(site, "pointer")) != "new" {
		t.Error("the wrong files changed")
	}
	assertNothingOutside(t, homePath, outsidePath)
	assertNoTemporaryNames(t, site)
}

func assertNoTemporaryNames(t *testing.T, folder string) {
	t.Helper()
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), temporaryPrefix) {
			t.Errorf("%s is left in %s", entry.Name(), folder)
		}
	}
}

// Rule: a chosen database's dump goes to the import unpacked, and how that ended is its result;
// the sealed part is kept for the root service and is at most its cap.
func TestDatabasesAndTheSealedPart(t *testing.T) {
	home, _, _ := newHome(t)
	imported := map[string]string{}
	backup := backupOf(t,
		file("databases/alice_site.sql.gz", string(gzipOf(t, []byte("CREATE TABLE t (a INT);")))),
		file(sealedName, "sealed"),
	)
	result, err := Restore(context.Background(), bytes.NewReader(backup), home, everything(imported))
	if err != nil || imported["alice_site"] != "CREATE TABLE t (a INT);" || string(result.Sealed) != "sealed" {
		t.Errorf("result %+v, %v, imported %q", result, err, imported)
	}
	if len(result.Databases) != 1 || result.Databases[0] != (DatabaseImport{Name: "alice_site"}) {
		t.Errorf("databases %+v", result.Databases)
	}

	broken := backupOf(t,
		file("databases/alice_site.sql.gz", "no gzip"),
		file(sealedName, strings.Repeat("s", MaxSealedBytes+1)),
	)
	result, err = Restore(context.Background(), bytes.NewReader(broken), home, everything(map[string]string{}))
	if err != nil || len(result.Databases) != 1 || result.Databases[0].Err == nil || result.Sealed != nil || result.Refused.Count != 1 {
		t.Errorf("broken: %+v, %v", result, err)
	}
}

// Rule: the restore stops when it is told to.
func TestTheRestoreStops(t *testing.T) {
	home, _, _ := newHome(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Restore(ctx, bytes.NewReader(backupOf(t, file(testSite+"/a", "x"))), home, everything(nil))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

// Rule: a restore of what the writer wrote brings back files, folders, links, modes and moments.
func TestABackupRestoresIntoAnEmptyHome(t *testing.T) {
	home, homePath, _ := newHome(t)
	site := filepath.Join(homePath, testSite)
	mustWrite(t, filepath.Join(site, "deep/er/file"), "content")
	mustWrite(t, filepath.Join(homePath, "domains/example.com/mail/info/cur/1"), "mail")
	moment := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := errors.Join(
		os.Chtimes(filepath.Join(site, "deep/er/file"), time.Time{}, moment),
		os.Chmod(filepath.Join(site, "deep"), 0o750),
		os.Symlink("deep/er/file", filepath.Join(site, "link")),
	); err != nil {
		t.Fatal(err)
	}
	backup, _ := backupOfHome(t, HomeSource(home), Parts)

	parent := t.TempDir()
	mustMake(t, filepath.Join(parent, "domains/example.com"))
	empty, err := os.OpenRoot(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	result := restoreAll(t, empty, backup)
	if result.Ending != EndedWhole || result.Refused.Count != 0 || result.Outside.Count != 0 || len(result.Databases) != 1 {
		t.Errorf("result %+v", result)
	}
	restored := filepath.Join(parent, testSite)
	info, err := os.Stat(filepath.Join(restored, "deep/er/file"))
	if err != nil || !info.ModTime().Equal(moment) || readText(t, filepath.Join(restored, "deep/er/file")) != "content" {
		t.Errorf("file: %v, %v", info, err)
	}
	if info, err := os.Stat(filepath.Join(restored, "deep")); err != nil || info.Mode().Perm() != 0o750 {
		t.Errorf("deep: %v, %v", info, err)
	}
	if readText(t, filepath.Join(parent, "domains/example.com/mail/info/cur/1")) != "mail" {
		t.Error("the mail is missing")
	}
	if text, err := os.Readlink(filepath.Join(restored, "link")); err != nil || text != "deep/er/file" {
		t.Errorf("link reads %q, %v", text, err)
	}
}
