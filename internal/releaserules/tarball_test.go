package releaserules

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const tarballVersion = "0.11.0"

var top = TopFolder(tarballVersion)

// tarEntry is one entry a test tarball holds.
type tarEntry struct {
	name     string
	typeflag byte
	mode     int64
	content  string
	// rawName replaces name in the written header, for a name the tar writer refuses to write.
	rawName string
}

// goodEntries is a release's tarball as build.sh makes it.
func goodEntries() []tarEntry {
	return []tarEntry{
		{name: top + "/", typeflag: tar.TypeDir, mode: 0o755},
		{name: top + "/build/", typeflag: tar.TypeDir, mode: 0o755},
		{name: top + "/build/panel-web", typeflag: tar.TypeReg, mode: 0o755, content: "web"},
		{name: top + "/build/panel-root", typeflag: tar.TypeReg, mode: 0o755, content: "root"},
		{name: top + "/README.md", typeflag: tar.TypeReg, mode: 0o664, content: "read me"},
	}
}

func tarballOf(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var stream bytes.Buffer
	archive := tar.NewWriter(&stream)
	for _, entry := range entries {
		// The padding of the entry before is written now, so the next header starts here.
		if err := archive.Flush(); err != nil {
			t.Fatal(err)
		}
		start := stream.Len()
		header := &tar.Header{Name: entry.name, Typeflag: entry.typeflag, Mode: entry.mode, Size: int64(len(entry.content)), Linkname: "target", Format: tar.FormatGNU}
		if err := archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if entry.rawName != "" {
			renameHeader(stream.Bytes()[start:start+512], entry.name, entry.rawName)
		}
		if _, err := archive.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	zipped := gzip.NewWriter(&buffer)
	if _, err := zipped.Write(stream.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// renameHeader writes a name of the same length into a written header block and its checksum
// anew: the sum of the block's bytes with the checksum field as spaces, in octal.
func renameHeader(block []byte, name, rawName string) {
	copy(block[:len(name)], rawName)
	copy(block[148:156], "        ")
	sum := 0
	for _, character := range block {
		sum += int(character)
	}
	copy(block[148:156], fmt.Sprintf("%06o\x00 ", sum))
}

// readAll reads a tarball and returns its entries' names, modes and contents.
func readAll(tarball []byte, bounds TarballBounds) (map[string]Entry, map[string]string, error) {
	entries, contents := map[string]Entry{}, map[string]string{}
	err := ReadTarball(bytes.NewReader(tarball), tarballVersion, bounds, func(entry Entry) error {
		content, err := io.ReadAll(entry.Content)
		entries[entry.Name], contents[entry.Name] = entry, string(content)
		return err
	})
	return entries, contents, err
}

func TestAGoodTarballIsTaken(t *testing.T) {
	entries, contents, err := readAll(tarballOf(t, goodEntries()), ReleaseBounds)
	if err != nil {
		t.Fatal(err)
	}
	if !entries[top].IsFolder || entries[top].Mode != 0o755 {
		t.Errorf("the top folder is %+v", entries[top])
	}
	if entries[top+"/build/panel-web"].Mode != 0o755 || entries[top+"/README.md"].Mode != 0o644 {
		t.Errorf("the modes are %v and %v", entries[top+"/build/panel-web"].Mode, entries[top+"/README.md"].Mode)
	}
	if contents[top+"/build/panel-root"] != "root" {
		t.Errorf("panel-root holds %q", contents[top+"/build/panel-root"])
	}
}

func TestTarballEntriesThatAreRefused(t *testing.T) {
	cases := map[string]tarEntry{
		"a folder x//":      {name: top + "/x//", typeflag: tar.TypeDir, mode: 0o755},
		"a file x/":         {name: top + "/xx", rawName: top + "/x/", typeflag: tar.TypeReg, mode: 0o644},
		"a link":            {name: top + "/link", typeflag: tar.TypeSymlink},
		"a hard link":       {name: top + "/hard", typeflag: tar.TypeLink},
		"a device":          {name: top + "/device", typeflag: tar.TypeChar},
		"a FIFO":            {name: top + "/fifo", typeflag: tar.TypeFifo},
		"../x":              {name: "../x", typeflag: tar.TypeReg},
		"/x":                {name: "/x", typeflag: tar.TypeReg},
		"a/../../x":         {name: top + "/../../x", typeflag: tar.TypeReg},
		"outside the top":   {name: "elsewhere/x", typeflag: tar.TypeReg},
		"a top with a tail": {name: top + "evil/x", typeflag: tar.TypeReg},
		"a dot":             {name: top + "/./x", typeflag: tar.TypeReg},
		"a name twice":      {name: top + "/README.md", typeflag: tar.TypeReg},
		"a sparse file":     {name: top + "/sparse", typeflag: tar.TypeGNUSparse},
	}
	for name, bad := range cases {
		entries := append(goodEntries(), bad)
		if _, _, err := readAll(tarballOf(t, entries), ReleaseBounds); !errors.Is(err, ErrTarballEntries) {
			t.Errorf("%s: %v, want ErrTarballEntries", name, err)
		}
	}
}

func TestATarballWithoutAProgramIsRefused(t *testing.T) {
	entries := goodEntries()
	entries = append(entries[:3], entries[4:]...)
	if _, _, err := readAll(tarballOf(t, entries), ReleaseBounds); !errors.Is(err, ErrTarballEntries) {
		t.Errorf("without build/panel-root: %v", err)
	}
	if _, _, err := readAll([]byte("not gzip"), ReleaseBounds); !errors.Is(err, ErrTarballEntries) {
		t.Errorf("not gzip: %v", err)
	}
}

func TestTarballBounds(t *testing.T) {
	entries := goodEntries()
	if _, _, err := readAll(tarballOf(t, entries), TarballBounds{MaxEntries: len(entries) - 1, MaxUnpackedBytes: 1 << 20}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("one entry too many: %v", err)
	}
	if _, _, err := readAll(tarballOf(t, entries), TarballBounds{MaxEntries: len(entries), MaxUnpackedBytes: 1 << 20}); err != nil {
		t.Errorf("as many entries as allowed: %v", err)
	}
	// A tar stream is a whole number of 512-byte blocks: the good tarball's is exactly its size.
	exact := unpackedSize(t, tarballOf(t, entries))
	if _, _, err := readAll(tarballOf(t, entries), TarballBounds{MaxEntries: 1000, MaxUnpackedBytes: exact}); err != nil {
		t.Errorf("exactly at the bound: %v", err)
	}
	if _, _, err := readAll(tarballOf(t, entries), TarballBounds{MaxEntries: 1000, MaxUnpackedBytes: exact - 1}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("one byte over the bound: %v", err)
	}
}

func TestASmallGzipThatUnpacksPastTheBoundIsReadOnlyToTheBound(t *testing.T) {
	const bound = 1 << 20
	entries := append(goodEntries(), tarEntry{name: top + "/zeros", typeflag: tar.TypeReg, mode: 0o644, content: strings.Repeat("\x00", 64<<20)})
	tarball := tarballOf(t, entries)
	if len(tarball) > 256<<10 {
		t.Fatalf("the gzip is %d bytes, not a few kilobytes", len(tarball))
	}
	unpacked := int64(0)
	err := ReadTarball(bytes.NewReader(tarball), tarballVersion, TarballBounds{MaxEntries: 1000, MaxUnpackedBytes: bound}, func(entry Entry) error {
		count, err := io.Copy(io.Discard, entry.Content)
		unpacked += count
		return err
	})
	if !errors.Is(err, ErrTooLarge) {
		t.Errorf("past the bound: %v", err)
	}
	if unpacked > bound {
		t.Errorf("%d bytes were unpacked, more than the bound of %d", unpacked, bound)
	}
}

func unpackedSize(t *testing.T, tarball []byte) int64 {
	t.Helper()
	unzipped, err := gzip.NewReader(bytes.NewReader(tarball))
	if err != nil {
		t.Fatal(err)
	}
	size, err := io.Copy(io.Discard, unzipped)
	if err != nil {
		t.Fatal(err)
	}
	return size
}

// TestATarballOfBuildShIsTaken makes a tarball with build.sh's own tar line.
func TestATarballOfBuildShIsTaken(t *testing.T) {
	tarProgram, err := exec.LookPath("tar")
	if err != nil {
		t.Skip("no tar on this machine")
	}
	staging := t.TempDir()
	for _, file := range []string{"build/panel-web", "build/panel-root", "README.md", "panel-web.service"} {
		path := filepath.Join(staging, top, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(file), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	output := filepath.Join(t.TempDir(), TarballName(tarballVersion))
	tarLine := exec.Command(tarProgram, "--create", "--gzip", "--owner=0", "--group=0", "--numeric-owner", "--file", output, "--directory", staging, top)
	if out, err := tarLine.CombinedOutput(); err != nil {
		t.Fatalf("tar: %v: %s", err, out)
	}
	tarball, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	entries, _, err := readAll(tarball, ReleaseBounds)
	if err != nil {
		t.Fatalf("build.sh's tarball was refused: %v", err)
	}
	if len(entries) != 6 {
		t.Errorf("read %d entries, want 6", len(entries))
	}
}
