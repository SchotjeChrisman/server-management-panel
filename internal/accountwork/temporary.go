package accountwork

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"syscall"

	"serverpanel/internal/rootapi"
)

// A file being written stands under a temporary name in the folder it goes to and takes its own
// name only when it is whole, so no half file ever stands under its final name.
const (
	temporaryPrefix          = ".panel-"
	temporarySuffix          = ".tmp"
	temporaryRandomBytes     = 8
	temporaryMode            = 0o600
	maxTemporaryNameAttempts = 10

	newFileMode   fs.FileMode = 0o644
	newFolderMode fs.FileMode = 0o755
)

// createTemporary makes a new, empty file of mode 0600 under a name nobody else has in the folder.
func createTemporary(home *os.Root, folder string) (file *os.File, name string, err error) {
	for range maxTemporaryNameAttempts {
		name = path.Join(folder, temporaryPrefix+randomHex()+temporarySuffix)
		file, err = home.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, temporaryMode)
		if !errors.Is(err, fs.ErrExist) {
			return file, name, err
		}
	}
	return nil, "", err
}

func randomHex() string {
	random := make([]byte, temporaryRandomBytes)
	rand.Read(random)
	return hex.EncodeToString(random)
}

// copyFile copies a regular file to a new name, which it never takes from a file that is there:
// the copy is written under a temporary name and linked to the new name, which fails on a name
// that exists. The temporary name is removed whether that worked or not. The copy keeps the
// permission bits of the file.
func copyFile(ctx context.Context, home *os.Root, source, target string) (err error) {
	from, err := openRegularFile(home, source)
	if err != nil {
		return err
	}
	defer from.Close()
	info, err := from.Stat()
	if err != nil {
		return err
	}
	to, temporary, err := createTemporary(home, path.Dir(target))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, home.Remove(temporary)) }()
	err = copyContent(ctx, to, from)
	err = errors.Join(err, to.Chmod(info.Mode().Perm()), to.Close())
	if err != nil {
		return err
	}
	return home.Link(temporary, target)
}

// openRegularFile opens a file for reading without waiting, so that a FIFO cannot hold the copy,
// and refuses anything that is no regular file.
func openRegularFile(home *os.Root, name string) (*os.File, error) {
	file, err := home.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, codeError(rootapi.CodeNotFile)
	}
	return file, nil
}

// copyContent copies piece by piece and stops when the root service stops the operation.
func copyContent(ctx context.Context, to io.Writer, from io.Reader) error {
	piece := make([]byte, rootapi.MaxPieceBytes)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		count, readErr := from.Read(piece)
		if _, err := to.Write(piece[:count]); err != nil {
			return err
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}
