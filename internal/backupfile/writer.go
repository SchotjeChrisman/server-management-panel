package backupfile

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sync/atomic"
	"time"
)

// ownOnlyMode is the mode of the archive's own entries, the manifest, the dumps and the sealed
// part.
const ownOnlyMode = 0o600

// Writer writes a backup file: the manifest first, then the entries of the home, the database
// dumps and the sealed part, in that order. Every entry has the owner 0 and no owner names, and
// of a mode the nine permission bits.
type Writer struct {
	compressed *gzip.Writer
	archive    *tar.Writer
	made       time.Time
	// entries is read by Entries while the writer works, for the copy's progress lines.
	entries    atomic.Int64
	maxEntries int64
	result     WriteResult
}

// WriteResult counts what a backup holds and what it left out.
type WriteResult struct {
	Files, Folders, Links int
	// BadNames are entries whose name breaks the rule of an entry, with what is under them.
	BadNames Tally
	// SpecialFiles are sockets, FIFOs and devices.
	SpecialFiles Tally
	// Unreadable are files and folders the account could not read, with what is under them.
	Unreadable Tally
	// Changed are files that shrank or grew while they were read; they stand at the size they had
	// when they were opened.
	Changed Tally
}

// NewWriter starts a backup file on out with the manifest as its first entry, of the moment it
// was made.
func NewWriter(out io.Writer, manifest []byte, made time.Time) (*Writer, error) {
	if len(manifest) > MaxManifestBytes {
		return nil, ErrTooLarge
	}
	compressed := gzip.NewWriter(out)
	writer := &Writer{compressed: compressed, archive: tar.NewWriter(compressed), made: made, maxEntries: MaxEntries}
	return writer, writer.writeBytes(manifestName, manifest)
}

// Entries is how many entries the backup holds so far. Unlike Result it may be read while
// another goroutine writes.
func (writer *Writer) Entries() int64 {
	return writer.entries.Load()
}

// Result is what the backup holds so far.
func (writer *Writer) Result() WriteResult {
	return writer.result
}

// WriteHome writes the entries of the home that the ticked parts take. A link is stored as its
// text and never followed; a file with several names is stored once per name.
func (writer *Writer) WriteHome(ctx context.Context, home Source, parts []string) error {
	for _, top := range []string{domainsFolder, ownMaildirFolder} {
		if err := writer.writeName(ctx, home, tickedOf(parts), top); err != nil {
			return err
		}
	}
	return nil
}

// WriteDatabase writes the dump of a database, a gzip file of its SQL, as the entry
// databases/<database>.sql.gz. The dump is a file the copy wrote itself and must not change.
func (writer *Writer) WriteDatabase(ctx context.Context, database string, dump fs.File) error {
	info, err := dump.Stat()
	if err != nil {
		return err
	}
	header := &tar.Header{
		Typeflag: tar.TypeReg, Name: path.Join(databasesFolder, database+databaseEnding),
		Size: info.Size(), Mode: ownOnlyMode, ModTime: info.ModTime(),
	}
	if err := writer.writeHeader(header); err != nil {
		return err
	}
	copied, readErr, err := copyContent(ctx, writer.archive, dump, info.Size())
	if err != nil {
		return err
	}
	if readErr != nil || copied < info.Size() {
		return errors.Join(fmt.Errorf("the dump of %q changed while it was written", database), readErr)
	}
	return nil
}

// WriteSealed writes the sealed part, the last entry.
func (writer *Writer) WriteSealed(sealed []byte) error {
	if len(sealed) > MaxSealedBytes {
		return ErrTooLarge
	}
	return writer.writeBytes(sealedName, sealed)
}

// Close ends the archive and the gzip stream; the backup is whole only when it answers nil.
func (writer *Writer) Close() error {
	return errors.Join(writer.archive.Close(), writer.compressed.Close())
}

func (writer *Writer) writeBytes(name string, content []byte) error {
	header := &tar.Header{Typeflag: tar.TypeReg, Name: name, Size: int64(len(content)), Mode: ownOnlyMode, ModTime: writer.made}
	if err := writer.writeHeader(header); err != nil {
		return err
	}
	_, err := writer.archive.Write(content)
	return err
}

func (writer *Writer) writeHeader(header *tar.Header) error {
	if writer.entries.Load() >= writer.maxEntries {
		return ErrTooManyEntries
	}
	writer.entries.Add(1)
	header.Format = tar.FormatPAX
	return writer.archive.WriteHeader(header)
}

// writeName writes one name of the home, and what is under it when it is a folder, as far as
// the ticked parts take it. A name that is gone by the time it is looked at is no entry.
func (writer *Writer) writeName(ctx context.Context, home Source, parts ticked, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	names, isEntryName := namesOf(name)
	if !isEntryName {
		writer.result.BadNames.add(name)
		return nil
	}
	placing := parts.placingOf(names, everyName)
	if placing == outside {
		return nil
	}
	info, err := home.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		writer.result.Unreadable.add(name)
		return nil
	}
	switch mode := info.Mode(); {
	case mode.IsDir():
		return writer.writeFolder(ctx, home, parts, name, info)
	case placing == onTheWay:
		return nil
	case mode.IsRegular():
		return writer.writeFile(ctx, home, name)
	case mode&fs.ModeSymlink != 0:
		return writer.writeLink(home, name, info)
	}
	writer.result.SpecialFiles.add(name)
	return nil
}

func everyName([]string) bool { return true }

// writeFolder writes a folder that can be listed, then what is in it.
func (writer *Writer) writeFolder(ctx context.Context, home Source, parts ticked, name string, info fs.FileInfo) error {
	entries, err := home.ReadDir(name)
	if err != nil {
		writer.result.Unreadable.add(name)
		return nil
	}
	header := &tar.Header{Typeflag: tar.TypeDir, Name: name + nameSeparator, Mode: int64(info.Mode().Perm()), ModTime: info.ModTime()}
	if err := writer.writeHeader(header); err != nil {
		return err
	}
	writer.result.Folders++
	for _, entry := range entries {
		if err := writer.writeName(ctx, home, parts, path.Join(name, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

// writeFile writes a regular file at the size it has when it is opened. One that shrinks while
// it is read is filled up with zero bytes to that size, one that grows is cut there.
func (writer *Writer) writeFile(ctx context.Context, home Source, name string) error {
	file, err := home.Open(name)
	if err != nil {
		writer.result.Unreadable.add(name)
		return nil
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writer.result.Unreadable.add(name)
		return nil
	}
	if !info.Mode().IsRegular() {
		writer.result.SpecialFiles.add(name)
		return nil
	}
	header := &tar.Header{Typeflag: tar.TypeReg, Name: name, Size: info.Size(), Mode: int64(info.Mode().Perm()), ModTime: info.ModTime()}
	if err := writer.writeHeader(header); err != nil {
		return err
	}
	copied, readErr, err := copyContent(ctx, writer.archive, file, info.Size())
	if err != nil {
		return err
	}
	writer.result.Files++
	switch {
	case readErr != nil:
		writer.result.Unreadable.add(name)
	case copied < info.Size() || hasMore(file):
		writer.result.Changed.add(name)
	}
	_, err = io.CopyN(writer.archive, zeros{}, info.Size()-copied)
	return err
}

func (writer *Writer) writeLink(home Source, name string, info fs.FileInfo) error {
	target, err := home.ReadLink(name)
	if err != nil {
		writer.result.Unreadable.add(name)
		return nil
	}
	header := &tar.Header{Typeflag: tar.TypeSymlink, Name: name, Linkname: target, Mode: int64(info.Mode().Perm()), ModTime: info.ModTime()}
	if err := writer.writeHeader(header); err != nil {
		return err
	}
	writer.result.Links++
	return nil
}

func hasMore(file io.Reader) bool {
	count, _ := file.Read(make([]byte, 1))
	return count > 0
}

type zeros struct{}

func (zeros) Read(buffer []byte) (int, error) {
	clear(buffer)
	return len(buffer), nil
}

// copyContent copies at most size bytes piece by piece and stops when ctx ends. It tells a
// failed read, which the source is to blame for, from a failed write, which ends the work.
func copyContent(ctx context.Context, to io.Writer, from io.Reader, size int64) (copied int64, readErr, err error) {
	const pieceBytes = 65536
	piece := make([]byte, pieceBytes)
	for copied < size {
		if err := ctx.Err(); err != nil {
			return copied, nil, err
		}
		count, readErr := from.Read(piece[:min(int64(len(piece)), size-copied)])
		if _, err := to.Write(piece[:count]); err != nil {
			return copied, nil, err
		}
		copied += int64(count)
		if errors.Is(readErr, io.EOF) {
			return copied, nil, nil
		}
		if readErr != nil {
			return copied, readErr, nil
		}
	}
	return copied, nil, nil
}
