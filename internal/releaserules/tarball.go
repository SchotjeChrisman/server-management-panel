package releaserules

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
)

// ErrTarballEntries refuses a tarball that breaks a rule of its entries.
var ErrTarballEntries = errors.New("its tarball holds something other than plain files and folders under one folder")

// TarballBounds is what a release's tarball may hold.
type TarballBounds struct {
	MaxEntries int
	// MaxUnpackedBytes bounds the bytes gzip yields, the tar headers included.
	MaxUnpackedBytes int64
}

// ReleaseBounds are the bounds of every release.
var ReleaseBounds = TarballBounds{MaxEntries: 1000, MaxUnpackedBytes: 536870912}

// The two programs a release must hold, under its top folder.
var programs = []string{"build/panel-web", "build/panel-root"}

// Entry is one entry of a tarball that passed the rules: a folder, or a plain file whose
// Content is read before the next entry.
type Entry struct {
	// Name is the entry's path, the top folder first, without a trailing slash.
	Name     string
	IsFolder bool
	// Mode is 0755 for a folder and for a file with an execute bit, 0644 for another file.
	Mode    fs.FileMode
	Content io.Reader
}

// ReadTarball reads the release's gzipped tarball and hands each entry to unpack. One entry that
// breaks a rule refuses the whole tarball with ErrTarballEntries, and one past the bounds with
// ErrTooLarge: every entry is a plain file or a folder, its name a clean path under the one top
// folder of the version, no name comes twice, and both programs are there. The bytes are counted
// as gzip yields them, so a small gzip that unpacks past the bound stops at the bound.
func ReadTarball(tarball io.Reader, version string, bounds TarballBounds, unpack func(Entry) error) error {
	unzipped, err := gzip.NewReader(tarball)
	if err != nil {
		return ErrTarballEntries
	}
	counted := &boundedReader{reader: unzipped, left: bounds.MaxUnpackedBytes}
	archive := tar.NewReader(counted)
	names := map[string]bool{}
	for {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return counted.errorOr(ErrTarballEntries)
		}
		if len(names) == bounds.MaxEntries {
			return ErrTooLarge
		}
		entry, err := entryOf(header, version)
		if err != nil || names[entry.Name] {
			return ErrTarballEntries
		}
		names[entry.Name] = true
		entry.Content = archive
		if err := unpack(entry); err != nil {
			return counted.errorOr(err)
		}
	}
	if counted.isPastBound {
		return ErrTooLarge
	}
	for _, program := range programs {
		if !names[TopFolder(version)+"/"+program] {
			return ErrTarballEntries
		}
	}
	return nil
}

// entryOf checks one header's kind and name.
func entryOf(header *tar.Header, version string) (Entry, error) {
	name := header.Name
	isFolder := header.Typeflag == tar.TypeDir
	switch {
	case isFolder:
		name = strings.TrimSuffix(name, "/")
	case header.Typeflag != tar.TypeReg:
		return Entry{}, ErrTarballEntries
	}
	top, _, _ := strings.Cut(name, "/")
	isClean := name != "" && path.Clean(name) == name && !strings.HasPrefix(name, "/") && !strings.HasSuffix(name, "/")
	if !isClean || top != TopFolder(version) || strings.Contains("/"+name+"/", "/../") {
		return Entry{}, ErrTarballEntries
	}
	mode := fs.FileMode(0o644)
	if isFolder || header.Mode&0o111 != 0 {
		mode = 0o755
	}
	return Entry{Name: name, IsFolder: isFolder, Mode: mode}, nil
}

// boundedReader yields at most left bytes and notes whether the reader had more.
type boundedReader struct {
	reader      io.Reader
	left        int64
	isPastBound bool
}

func (bounded *boundedReader) Read(buffer []byte) (int, error) {
	if bounded.left <= 0 {
		// One byte more tells a stream that ends at the bound from one that goes past it.
		var probe [1]byte
		if count, _ := io.ReadFull(bounded.reader, probe[:]); count > 0 {
			bounded.isPastBound = true
		}
		return 0, io.EOF
	}
	if int64(len(buffer)) > bounded.left {
		buffer = buffer[:bounded.left]
	}
	count, err := bounded.reader.Read(buffer)
	bounded.left -= int64(count)
	return count, err
}

// errorOr is ErrTooLarge once the stream went past the bound, which cuts the tarball short and
// so makes any later read fail; otherwise the error given.
func (bounded *boundedReader) errorOr(err error) error {
	if bounded.isPastBound {
		return ErrTooLarge
	}
	return err
}
