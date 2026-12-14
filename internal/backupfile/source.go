package backupfile

import (
	"io/fs"
	"os"
	"syscall"
)

// Source is a home as the writer reads it. Its Open must not wait, so that a FIFO put in the
// place of a file cannot hold the writer; the writer then checks that it opened a regular file.
type Source interface {
	fs.ReadDirFS
	fs.ReadLinkFS
}

// HomeSource reads a home through its os.Root, so no name and no link leads out of it.
func HomeSource(home *os.Root) Source {
	return homeSource{home: home}
}

type homeSource struct {
	home *os.Root
}

func (source homeSource) Open(name string) (fs.File, error) {
	return source.home.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

func (source homeSource) ReadDir(name string) ([]fs.DirEntry, error) {
	return fs.ReadDir(source.home.FS(), name)
}

func (source homeSource) ReadLink(name string) (string, error) {
	return source.home.Readlink(name)
}

func (source homeSource) Lstat(name string) (fs.FileInfo, error) {
	return source.home.Lstat(name)
}
