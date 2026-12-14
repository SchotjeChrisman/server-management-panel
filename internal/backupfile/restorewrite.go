package backupfile

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
)

// Milestone 5's temporary name: a file or link being written stands under it in the folder it
// goes to and is renamed over its own name when it is whole.
const (
	temporaryPrefix          = ".panel-"
	temporarySuffix          = ".tmp"
	temporaryRandomBytes     = 8
	temporaryMode            = 0o600
	maxTemporaryNameAttempts = 10

	ownerBits      fs.FileMode = 0o700
	permissionBits             = 0o777
)

// leadsThroughFolders says whether every name on the way to an entry is a folder and no link,
// so that no entry is written anywhere but where its name says, not even inside the home.
func (restorer *restorer) leadsThroughFolders(names []string) bool {
	for depth := 1; depth < len(names); depth++ {
		folder := strings.Join(names[:depth], nameSeparator)
		if restorer.knownFolders[folder] {
			continue
		}
		info, err := restorer.home.Lstat(folder)
		if err != nil || !info.IsDir() {
			return false
		}
		restorer.knownFolders[folder] = true
	}
	return true
}

// writeFolder makes a folder that is missing with the backup's permission bits and always the
// owner's three. A folder that is there keeps its mode.
func (restorer *restorer) writeFolder(name string, header *tar.Header) {
	info, err := restorer.home.Lstat(name)
	switch {
	case err == nil && info.IsDir():
		restorer.knownFolders[name] = true
		return
	case err == nil:
		restorer.result.Clashes.add(name)
		return
	case !errors.Is(err, fs.ErrNotExist):
		restorer.result.Refused.add(name)
		return
	}
	mode := fs.FileMode(header.Mode)&permissionBits | ownerBits
	if err := errors.Join(restorer.home.Mkdir(name, ownerBits), restorer.home.Chmod(name, mode)); err != nil {
		restorer.result.Refused.add(name)
		return
	}
	restorer.knownFolders[name] = true
	restorer.result.Folders++
}

// writeFile writes a file under the temporary name, gives it the backup's permission bits and
// moment of change, and renames it over the name. A file that would go past the byte cap is not
// begun.
func (restorer *restorer) writeFile(ctx context.Context, archive *tar.Reader, name string, header *tar.Header) error {
	if !restorer.mayReplace(name) {
		return nil
	}
	if header.Size > restorer.bytesLeft {
		return errAtByteCap
	}
	var file *os.File
	temporary, err := underTemporaryName(path.Dir(name), func(temporary string) (err error) {
		file, err = restorer.home.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, temporaryMode)
		return err
	})
	if err != nil {
		restorer.result.Refused.add(name)
		return nil
	}
	copied, readErr, writeErr := copyContent(ctx, file, archive, header.Size)
	restorer.bytesLeft -= copied
	writeErr = errors.Join(writeErr, file.Close())
	switch {
	case ctx.Err() != nil:
		return errors.Join(ctx.Err(), restorer.home.Remove(temporary))
	case readErr != nil || copied < header.Size:
		return errors.Join(errBroken, readErr, restorer.home.Remove(temporary))
	}
	if writeErr == nil {
		writeErr = restorer.finishFile(temporary, name, header)
	}
	if writeErr != nil {
		restorer.home.Remove(temporary)
		restorer.result.Refused.add(name)
		return nil
	}
	restorer.result.Files++
	return nil
}

func (restorer *restorer) finishFile(temporary, name string, header *tar.Header) error {
	var unchangedAccess time.Time
	return errors.Join(
		restorer.home.Chmod(temporary, fs.FileMode(header.Mode)&permissionBits),
		restorer.home.Chtimes(temporary, unchangedAccess, header.ModTime),
		restorer.home.Rename(temporary, name),
	)
}

// writeLink writes a link's text as it is, under the temporary name, and renames it over the
// name. Its text may name a place outside the home, like any link the account can make by FTP.
func (restorer *restorer) writeLink(name string, header *tar.Header) {
	text := header.Linkname
	if text == "" || len(text) > MaxLinkTextBytes || strings.ContainsRune(text, 0) {
		restorer.result.Refused.add(name)
		return
	}
	if !restorer.mayReplace(name) {
		return
	}
	temporary, err := underTemporaryName(path.Dir(name), func(temporary string) error {
		return restorer.home.Symlink(text, temporary)
	})
	if err == nil {
		if err = restorer.home.Rename(temporary, name); err != nil {
			restorer.home.Remove(temporary)
		}
	}
	if err != nil {
		restorer.result.Refused.add(name)
		return
	}
	restorer.result.Links++
}

// mayReplace says whether a file or link may go to a name: when nothing or a file or link is
// there. A folder there is a clash; anything else that keeps the name from being looked at is
// refused.
func (restorer *restorer) mayReplace(name string) bool {
	info, err := restorer.home.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return true
	case err != nil:
		restorer.result.Refused.add(name)
		return false
	case info.IsDir():
		restorer.result.Clashes.add(name)
		return false
	}
	return true
}

// underTemporaryName makes something new under a temporary name nobody has in the folder.
func underTemporaryName(folder string, makeNew func(temporary string) error) (string, error) {
	var err error
	for range maxTemporaryNameAttempts {
		temporary := path.Join(folder, temporaryPrefix+randomHex()+temporarySuffix)
		if err = makeNew(temporary); !errors.Is(err, fs.ErrExist) {
			return temporary, err
		}
	}
	return "", err
}

func randomHex() string {
	random := make([]byte, temporaryRandomBytes)
	rand.Read(random)
	return hex.EncodeToString(random)
}
